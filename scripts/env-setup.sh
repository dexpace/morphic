#!/usr/bin/env bash
#
# env-setup.sh prepares a fresh cloud environment for morphic. It ensures the
# Go toolchain pinned in go.mod (both go and gofmt), the golangci-lint release
# pinned in the Makefile built with that toolchain, python3.14 for the skill
# scripts under .claude/skills, and the module's Go dependencies are installed
# and on PATH in non-interactive shells.
#
# Safe to run repeatedly: each step is idempotent and skips rebuilding tools
# whose version and build toolchain already match.
#
# Usage: env-setup.sh
set -euo pipefail

if [[ $# -ne 0 ]]; then
	echo "usage: env-setup.sh" >&2
	exit 2
fi

cd "$(git -C "$(dirname "${BASH_SOURCE[0]}")" rev-parse --show-toplevel)"

home_dir="${HOME:?HOME must be set}"
local_bin="${home_dir}/.local/bin"
mkdir -p "$local_bin"

# Non-interactive bash shells launched with BASH_ENV=~/.bashrc stop early on
# the default Ubuntu interactive guard before reaching PATH exports below it.
bashrc="${home_dir}/.bashrc"
if [[ -f "$bashrc" ]]; then
	if grep -q 'case \$- in' "$bashrc"; then
		tmp_bashrc="$(mktemp)"
		trap 'rm -f "$tmp_bashrc"' EXIT
		sed '/case \$- in/,/esac/d' "$bashrc" >"$tmp_bashrc"
		cat "$tmp_bashrc" >"$bashrc"
		rm -f "$tmp_bashrc"
		trap - EXIT
	fi
else
	: >"$bashrc"
fi

path_line='case ":$PATH:" in ":$HOME/.local/bin:"*) ;; *) export PATH="$HOME/.local/bin:$PATH" ;; esac'
if ! grep -qxF "$path_line" "$bashrc"; then
	printf '\n%s\n' "$path_line" >>"$bashrc"
fi
case ":$PATH:" in
":$local_bin:"*) ;;
*) export PATH="$local_bin:$PATH" ;;
esac

if ! command -v go >/dev/null 2>&1; then
	echo "env-setup: go is not on PATH" >&2
	exit 1
fi
go_version="$(env -u GOTOOLCHAIN make -s print-go-version)"
if [[ -z "$go_version" ]]; then
	echo "env-setup: could not read Go version from Makefile" >&2
	exit 1
fi
go_root="$(env -u GOROOT GOTOOLCHAIN="go${go_version}" go env GOROOT)"
if [[ ! -x "${go_root}/bin/go" || ! -x "${go_root}/bin/gofmt" ]]; then
	echo "env-setup: go${go_version} binaries not found under ${go_root}/bin" >&2
	exit 1
fi
if [[ "${go_root}/bin" != "$local_bin" ]]; then
	ln -sfn "${go_root}/bin/go" "${local_bin}/go"
	ln -sfn "${go_root}/bin/gofmt" "${local_bin}/gofmt"
fi
hash -r
actual_go="$(env -u GOROOT go env GOVERSION)"
if [[ "$actual_go" != "go${go_version}" ]]; then
	echo "env-setup: expected go${go_version} on PATH, got ${actual_go}" >&2
	exit 1
fi

# Build golangci-lint with the pinned Go toolchain, matching CI's goinstall
# step so type-checked rules decode this toolchain's export data.
lint_version="$(env -u GOTOOLCHAIN make -s print-lint-version)"
if [[ -z "$lint_version" ]]; then
	echo "env-setup: could not read golangci-lint version from Makefile" >&2
	exit 1
fi
go_bin="$(GOTOOLCHAIN="go${go_version}" go env GOBIN)"
if [[ -z "$go_bin" ]]; then
	gopath="$(GOTOOLCHAIN="go${go_version}" go env GOPATH)"
	go_bin="${gopath%%:*}/bin"
fi
golangci_bin="${go_bin}/golangci-lint"
have=""
built=""
if [[ -x "$golangci_bin" ]]; then
	have="$("$golangci_bin" version --short 2>/dev/null || true)"
	built="$("$golangci_bin" version 2>/dev/null | sed -n 's/.* built with \(.*\) from .*/\1/p' || true)"
fi
if [[ "$have" != "${lint_version#v}" || "$built" != "go${go_version}" ]]; then
	GOTOOLCHAIN="go${go_version}" go install \
		"github.com/golangci/golangci-lint/v2/cmd/golangci-lint@${lint_version}"
fi
if [[ ! -x "$golangci_bin" ]]; then
	echo "env-setup: golangci-lint not found at ${golangci_bin} after install" >&2
	exit 1
fi
if [[ "$go_bin" != "$local_bin" ]]; then
	ln -sfn "$golangci_bin" "${local_bin}/golangci-lint"
	hash -r
fi
have="$(golangci-lint version --short 2>/dev/null || true)"
built="$(golangci-lint version 2>/dev/null | sed -n 's/.* built with \(.*\) from .*/\1/p' || true)"
if [[ "$have" != "${lint_version#v}" || "$built" != "go${go_version}" ]]; then
	echo "env-setup: expected golangci-lint ${lint_version} built with go${go_version}, got ${have:-unknown} built with ${built:-unknown}" >&2
	exit 1
fi

if ! command -v python3.14 >/dev/null 2>&1; then
	if ! command -v uv >/dev/null 2>&1; then
		echo "env-setup: python3.14 is not on PATH and uv is unavailable to install it" >&2
		exit 1
	fi
	uv python install 3.14
	py314="$(uv python find --managed-python 3.14)"
	if [[ ! -x "$py314" ]]; then
		echo "env-setup: uv installed Python 3.14 but binary is missing at ${py314}" >&2
		exit 1
	fi
	if [[ "$py314" != "${local_bin}/python3.14" ]]; then
		ln -sfn "$py314" "${local_bin}/python3.14"
	fi
	hash -r
fi

GOTOOLCHAIN="go${go_version}" go mod download

go version
golangci-lint version
python3.14 --version
