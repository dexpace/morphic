# The gate, defined once.
#
# .github/workflows/gate.yml runs these targets, split across two jobs that run
# side by side, so `make gate` and CI are the same commands by construction
# rather than by two lists that agree until somebody edits one. Add a check here,
# then a step that calls it to one of the jobs.
#
#   make                      the whole gate, one check at a time
#   make test                 the Go test suite without the coverage gate
#   make coverage             the suite once, at exactly 100% coverage (the gate)
#   make race                 the suite under the race detector, as the nightly job runs it
#   make test-openapi-cases   every schema case through the case oracles, as the nightly job runs it
#   make test-crash-recovery  every interrupted write, as the nightly job runs it
#   make bench                benchmark timings (the gate only smoke-runs them)
#   make fuzz FUZZTIME=5m     a longer search than the gate's

GO ?= go

# The Go toolchain the gate runs on, read from go.mod so the pin has one
# definition and no copy — the same discipline GOLANGCI_LINT_VERSION gets below,
# and for a sharper reason: the gate is only "the commands CI runs" if it runs
# them on the toolchain CI uses. golangci-lint bundles a staticcheck that builds
# its own IR of every package it loads, the standard library included, so a
# stdlib newer than that release knows panics the linter before it reaches a
# line of this repo. Exported, because the scripts below and golangci-lint each
# invoke go themselves, and the linter reads the stdlib through `go list`.
#
# Moving this means moving GOLANGCI_LINT_VERSION with it, to a release whose
# staticcheck knows the new stdlib; moving golang.org/x/tools in go.mod to a
# release that reads the new toolchain's export data, which internal/archtest
# and internal/decls type-check packages through; rewriting the two rows of
# rawDivergences that pin an encoding/json escape (#431); rewriting pathfold's
# records on macOS where the release moves Unicode, which no CI runner can
# sweep and which takes about two minutes; and setting any count of
# internal/archtest's unimportedCallBaseline that the new SSA build moves,
# saying why (#1478). Bump them together or the gate fails on something other
# than the change under test.
GO_VERSION := $(shell sed -n 's/^go //p' go.mod)
ifeq ($(GO_VERSION),)
$(error no go directive found in go.mod; the toolchain pin has nothing to read)
endif

GOTOOLCHAIN ?= go$(GO_VERSION)
export GOTOOLCHAIN

# A GOTOOLCHAIN already set in the environment wins, as an override should. It is
# reported rather than refused, exactly as a local golangci-lint of the wrong
# version is: a developer running the gate on another toolchain should know the
# result is not CI's, and a toolchain setting is not a reason to decline to run
# the gate at all.
ifneq ($(GOTOOLCHAIN),go$(GO_VERSION))
$(warning warning: GOTOOLCHAIN is $(GOTOOLCHAIN), go.mod pins go$(GO_VERSION))
$(warning warning:   unset GOTOOLCHAIN to run the gate as CI runs it)
endif

# The gate's go commands run with -trimpath, added to whatever GOFLAGS the
# caller set. Without it the go command keys this module's packages by the
# absolute directory they were built in, so two checkouts of one commit share
# nothing in the build cache, and the heaviest packages here compile to tens of
# megabytes apiece. Exported for the same reason GOTOOLCHAIN is: the scripts and
# golangci-lint invoke go themselves. CI's make steps get it too, so a test that
# finds files through its own source path, which -trimpath erases, fails there.
#
# The compiler writes no DWARF either. Debug information cost a tenth of a cold
# `make coverage`'s compile CPU, and about a sixth of a package's whose
# declarations reach a type of the parser library's model, which compiles about
# 6,500 of the library's generic functions again (measured 2026-12-14). Nothing
# the gate runs reads it: stack traces, race reports and profiles read the
# runtime's own tables. A debugger needs a build of its own, without these flags.
GOFLAGS := $(strip $(GOFLAGS) -trimpath -gcflags=all=-dwarf=false)
export GOFLAGS

# The golangci-lint release CI installs. The workflow reads it back from
# `make print-lint-version`, so the pin has one definition and no copy: without
# it the action installs whatever it resolves as latest that day, and an
# upstream release reddens main with no change to this repo.
GOLANGCI_LINT_VERSION ?= v2.16.0

# Per-target fuzz budget, bounded on purpose. The gate's job is to keep every
# target executable and to search a little on every change; a campaign is what
# `make fuzz FUZZTIME=5m` is for.
FUZZTIME ?= 5s

.DEFAULT_GOAL := gate

# The gate runs one check at a time even under `make -j`. Prerequisites of a
# single target are otherwise eligible to run concurrently, which would let
# `fuzz` write a reproducer into testdata/ while `coverage` is running
# `go test ./...` over the same tree. CI runs them on two machines instead.
.NOTPARALLEL:

.PHONY: gate fmt vet lint lint-selftest check-lint-version build test coverage race \
	test-openapi-cases test-crash-recovery fuzz bench bench-smoke print-lint-version print-go-version

gate: fmt vet lint lint-selftest build coverage fuzz bench-smoke

fmt:
	@unformatted="$$(gofmt -l $$(git ls-files '*.go'))"; \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt: not formatted:" >&2; \
		echo "$$unformatted" >&2; \
		exit 1; \
	fi

# go vet's own analyzers, once more over the tests held behind the pending tag
# so they keep compiling, then the repository's: internal/lintrules, through
# cmd/morphic-vet. scripts/vet-rules.sh says how.
vet:
	$(GO) vet ./...
	$(GO) vet -tags pending ./compilers/openapi/e2e/
	./scripts/vet-rules.sh

lint: check-lint-version
	golangci-lint run --allow-serial-runners

# The rules in .golangci.yml that a clean tree cannot prove, held to the findings
# planted for them; scripts/lint-planted.sh says how. In CI it runs after the
# lint action, which leaves its golangci-lint on PATH for the steps after it.
lint-selftest: check-lint-version
	./scripts/lint-planted.sh

# CI builds the pinned release with go.mod's toolchain, through
# golangci-lint-action; here the binary is whatever is on PATH. Another release,
# or the pinned one built with another toolchain, which can skip a rule that
# reads types without a word, is reported rather than fatal (#1524): a developer
# should know their finding set is not CI's, but a tool's build is not a reason
# to refuse to run the gate at all.
check-lint-version:
	@have="$$(golangci-lint version --short 2>/dev/null || true)"; \
	built="$$(golangci-lint version 2>/dev/null | sed -n 's/.* built with \(.*\) from .*/\1/p')"; \
	found="$${have:+$$have built with $${built:-an unnamed toolchain}}"; \
	want="$(GOLANGCI_LINT_VERSION)"; \
	if [ "$$have" != "$${want#v}" ] || [ "$$built" != "go$(GO_VERSION)" ]; then \
		echo "warning: local golangci-lint is $${found:-absent}, CI builds $$want with go$(GO_VERSION)" >&2; \
		echo "warning:   GOTOOLCHAIN=go$(GO_VERSION) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$$want" >&2; \
	fi

build:
	$(GO) build ./...

# Convenience target for local iteration without the coverage gate. `make coverage`
# (invoked by `make gate`) is the gate enforcing 100.0% statement coverage.
test:
	$(GO) test ./...

# The suite runs once, and cmd/morphic-covergate judges its profile statement by
# statement; its doc says why go test's percentage is not enough. The race
# detector has a run of its own, `make race`.
#
# -timeout is explicit so that a test that never returns, as one would if the
# third-party resolver hung on a document the compiler no longer refuses, ends
# in a stack dump naming the stuck goroutine. It bounds a hang, not the suite:
# on 2026-11-18, on the branch of #1996, the slowest package,
# compilers/openapi/e2e, took 195s on the gate's runner; slower runners that day
# took it to 287s, and once past 300s. 600s is three times its normal time, and
# a package past 300s on a normal run means the limit is tight again.
#
# The profile path is minted per run: go test truncates it at the start and
# appends each package as it finishes, so two runs sharing one would each judge
# blocks partly the other's. COVER_FILE names a profile to keep instead. A failed
# mktemp ends the recipe at once: recipe lines run without -e, so otherwise the
# whole suite would run before anything noticed.
#
# build is a prerequisite because a test that type-checks a package through
# go/packages from its imports' export data, as internal/decls does, runs go
# list -export, which compiles the package and its imports, as build does. When
# the build cache lacks them, each such test binary compiles them itself,
# several binaries at once and beside the tests that bound a child process by
# the clock (#1010).
#
# -vet=off because `make vet` runs go vet over the same packages and their tests
# with every analyzer go test would run and more, and CI runs it in the other
# job. go test's own vet would repeat it, the standard library's packages
# included when the build cache is cold.
#
# -covermode=set because covergate asks only whether each statement ran. The
# atomic mode, which -race requires of coverage, has go test add sync/atomic to
# the imports of each package ./... matches, instrumented or not. That changes
# its cache key, so no test binary could use build's compile of it: a cold run
# compiled 75 packages again that several test binaries share (measured
# 2026-12-14). Under set, each is a cache hit.
coverage: build
	@profile="$${COVER_FILE:-}"; \
	if [ -z "$$profile" ]; then \
		profile="$$(mktemp "$${TMPDIR:-/tmp}/morphic-cover.XXXXXX")" || exit 1; \
		trap 'rm -f "$$profile"' EXIT; \
	fi; \
	$(GO) test ./... -vet=off -timeout 600s -covermode=set -coverprofile="$$profile" && \
	$(GO) run ./cmd/morphic-covergate "$$profile"

# The suite under the race detector, with no coverage: -race allows only
# -covermode=atomic, whose counters can hide a race from the detector (#1271).
# The nightly job runs it and the gate does not, as it is the suite's largest
# cost. The planted race runs first, with the same flags, and must be reported:
# a run that lost -race, or gained coverage, would otherwise pass. Under -race
# on ubuntu-latest nightly runs, compilers/openapi/e2e and
# internal/harness/openapicases exceeded 600s (#1985), so the per-package race
# timeout is doubled to 1200s (20m) before a test is read as hung. build is a
# prerequisite for the reason coverage gives.
RACE_FLAGS := -race -timeout 1200s
RACE_PLANT := ./internal/leakcheck/testdata/race
race: build
	@if $(GO) test -count=1 $(RACE_FLAGS) $(RACE_PLANT) 2>&1 | grep -q 'WARNING: DATA RACE'; then \
		echo "race: the detector reports the race planted in $(RACE_PLANT)"; \
	else \
		echo "race: the race planted in $(RACE_PLANT) went unreported" >&2; \
		exit 1; \
	fi
	$(GO) test ./... $(RACE_FLAGS)

# Every case of each schema-case product, second keywords among them, where the
# gate's coverage run checks the core ones alone (go test
# ./internal/harness/openapicases). It fails on a finding no record explains, or
# a line of testdata/full naming none, one test log line each; -full -update
# rewrites testdata/full.
test-openapi-cases:
	$(GO) test ./internal/harness/openapicases -run 'TestFull_' -full -count=1 -timeout 40m

# Every sequence of interrupted writes over the model's scenarios: each run cut
# two runs deep on the modelled volumes, and one deep on the disk, where the
# gate's coverage run sweeps the modelled volumes one run deep alone; and more of
# the random histories of runs, cuts, an owner's saves and power losses than the
# gate draws. It fails unless both sweeps and the histories ran and passed, so a
# disk sweep that skips, as it does without -full, fails it too. tee writes the
# output to stderr as it comes, so a run stopped short has said how far it got,
# and hands it on to be judged.
test-crash-recovery:
	@out="$$({ $(GO) test ./engine/filesync -run 'TestInterrupted_' -full -count=1 -timeout 15m -v 2>&1 || \
		echo "interrupted: go test failed"; } | tee -a /dev/stderr)"; \
	if printf '%s\n' "$$out" | grep -q '^interrupted: '; then exit 1; fi; \
	for held in TestInterrupted_EveryCutPointRecovers TestInterrupted_EveryCutPointRecoversOnTheDisk TestInterrupted_EveryRandomHistoryRecovers; do \
		if ! printf '%s\n' "$$out" | grep -q "^--- PASS: $$held "; then \
			echo "interrupted: $$held did not run and pass" >&2; \
			exit 1; \
		fi; \
	done

fuzz:
	./scripts/fuzz.sh $(FUZZTIME)

bench:
	./scripts/bench.sh

# One iteration of every benchmark: enough to prove they still build, still find
# their fixtures and still complete, too few to mean anything as a timing.
bench-smoke:
	./scripts/bench.sh 1x

print-lint-version:
	@echo $(GOLANGCI_LINT_VERSION)

print-go-version:
	@echo $(GO_VERSION)
