// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/panicguard"
)

// emptyObject is the configuration of a target a project sets no option of.
const emptyObject = "{}"

// firstVersion is what a generator reports configuring at version 1 with no
// option set.
var firstVersion = emitters.Configuration{Version: 1, Canonical: "{}"}

// configuring returns a stable target keyed go whose Configure returns a
// generator reporting configuration, and diags as its findings.
func configuring(configuration emitters.Configuration, diags ...ir.Diagnostic) stubEmitter {
	return stubEmitter{
		target: "go", capabilities: stable,
		generator: stubGenerator{configuration: configuration}, diagnostics: diags,
	}
}

// finding returns an info finding coded code, naming no source and no node:
// what configuring may report, but for its code and what a row changes.
func finding(code string) ir.Diagnostic {
	return ir.Diagnostic{
		Severity: ir.SeverityInfo, Code: code, Message: "stub finding",
		Provenance: ir.Provenance{Source: ir.NoSource},
	}
}

// relatedEntry returns a related entry irverify admits against no sources:
// the place chosen, naming a node and no source.
func relatedEntry() ir.Related {
	return ir.Related{Role: ir.RelatedPrevailing, Provenance: ir.Provenance{Source: ir.NoSource, Node: "t"}}
}

// behind returns the finding of the upgrade report about setting: an info
// coded emitters/go/outdated-options-version, naming no source and no node.
func behind(setting string) ir.Diagnostic {
	diag := finding("emitters/go/outdated-options-version")
	diag.Message = setting + " defaults otherwise at the current version"
	return diag
}

// reporting returns a target configuring at version 1 that reports two
// findings: one of the upgrade report, then another with change applied. A
// check reading only a target's first finding admits it.
func reporting(change func(*ir.Diagnostic)) stubEmitter {
	diag := behind("package")
	change(&diag)
	return configuring(firstVersion, behind("naming"), diag)
}

// withRelated returns a change giving a finding one related entry, the one
// relatedEntry returns with change applied.
func withRelated(change func(*ir.Related)) func(*ir.Diagnostic) {
	return func(diag *ir.Diagnostic) {
		related := relatedEntry()
		change(&related)
		diag.Related = []ir.Related{related}
	}
}

// stubFuncGenerator is a generator of kind func, whose nil value cannot serve
// a method calling it. Its own methods never call it, so Configure admitting
// a nil one fails the row on its error rather than inside a call.
type stubFuncGenerator func()

// Configuration answers version 1 with no option set.
func (stubFuncGenerator) Configuration() emitters.Configuration { return firstVersion }

// Generate returns no artifact and no finding.
func (stubFuncGenerator) Generate(context.Context, emitters.Input) emitters.Output {
	return emitters.Output{}
}

// stubChanGenerator is a generator of kind chan, whose nil value blocks a
// method receiving from it for ever. Its own methods never receive, so
// Configure admitting a nil one fails the row on its error rather than
// hanging.
type stubChanGenerator chan struct{}

// Configuration answers version 1 with no option set.
func (stubChanGenerator) Configuration() emitters.Configuration { return firstVersion }

// Generate returns no artifact and no finding.
func (stubChanGenerator) Generate(context.Context, emitters.Input) emitters.Output {
	return emitters.Output{}
}

// stubPanicsWithAnError is a target whose Configure panics with panicked, an
// error value, where stubEmitter's panics with a string. Its key and
// capabilities are its stubEmitter's.
type stubPanicsWithAnError struct {
	panicked error
	stubEmitter
}

// Configure panics with the error set.
func (s stubPanicsWithAnError) Configure([]byte) (emitters.Generator, []ir.Diagnostic, error) {
	panic(s.panicked)
}

// stubFaultyError is a target's error carrying ErrUnknownTarget through its
// own Is, which panics in the method panicIn names, Is or Error.
type stubFaultyError struct {
	panicIn string
}

// Error panics, or answers words of the stub's.
func (e stubFaultyError) Error() string {
	if e.panicIn == "Error" {
		panic("stub panics in Error")
	}
	return "stub refuses the configuration"
}

// Is panics, or answers whether target is ErrUnknownTarget.
func (e stubFaultyError) Is(target error) bool {
	if e.panicIn == "Is" {
		panic("stub panics in Is")
	}
	return target == emitters.ErrUnknownTarget
}

// TestConfigure_BindsTheRegisteredTarget holds the ConfiguredTarget Configure
// returns to the key it was asked for and the configuration that target's
// generator reported, a hidden target's included, so two targets of one
// registry are never bound to each other's generator. Each target receives the
// configuration its caller passed, byte for byte.
func TestConfigure_BindsTheRegisteredTarget(t *testing.T) {
	t.Parallel()
	goConfiguration := emitters.Configuration{Version: 1, Canonical: `{"package":"pets"}`}
	mockConfiguration := emitters.Configuration{Version: 2, Canonical: `{"port":8080}`}
	var goReceived, mockReceived []byte
	registry := registryOf(t,
		stubEmitter{target: "go", capabilities: stable, received: &goReceived,
			generator: stubGenerator{configuration: goConfiguration}},
		stubEmitter{target: "mock/go", capabilities: hidden, received: &mockReceived,
			generator: stubGenerator{configuration: mockConfiguration}},
	)
	tests := []struct {
		received *[]byte
		name     string
		key      emitters.TargetKey
		raw      string
		want     emitters.Configuration
	}{
		{name: "a stable target", key: "go", raw: `{"package":"pets"}`, received: &goReceived, want: goConfiguration},
		{name: "a hidden target", key: "mock/go", raw: `{"port":8080}`, received: &mockReceived, want: mockConfiguration},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			configuredTarget, diags, err := registry.Configure(tc.key, []byte(tc.raw))
			require.NoError(t, err)
			assert.Empty(t, diags)
			assert.Equal(t, tc.raw, string(*tc.received), "the target received another configuration")
			key, configuration := emitters.ConfiguredTargetParts(configuredTarget)
			assert.Equal(t, tc.key, key)
			assert.Equal(t, tc.want, configuration)
		})
	}
}

// TestConfigure_HandsTheTargetItsOwnCopy holds the configuration a target
// receives apart from its caller's: a target keeping the bytes it received
// and writing into them changes nothing the caller holds.
func TestConfigure_HandsTheTargetItsOwnCopy(t *testing.T) {
	t.Parallel()
	var received []byte
	emitter := configuring(firstVersion)
	emitter.received = &received
	registry := registryOf(t, emitter)
	raw := []byte(`{"package":"pets"}`)

	_, _, err := registry.Configure("go", raw)
	require.NoError(t, err)
	require.Equal(t, `{"package":"pets"}`, string(received))
	received[0] = '['

	assert.Equal(t, `{"package":"pets"}`, string(raw), "the target wrote into the caller's configuration")
}

// TestConfigure_ReadsNoKeyOrCapabilitiesAgain holds Configure to the key and
// capabilities Register read: a target answering otherwise on a second read
// changes nothing it binds, because there is none.
func TestConfigure_ReadsNoKeyOrCapabilitiesAgain(t *testing.T) {
	t.Parallel()
	var targetCalls, capabilitiesCalls int
	emitter := configuring(firstVersion)
	emitter.targetCalls, emitter.capabilitiesCalls = &targetCalls, &capabilitiesCalls
	registry := registryOf(t, emitter)

	_, _, err := registry.Configure("go", []byte(emptyObject))
	require.NoError(t, err)

	assert.Equal(t, 1, targetCalls, "Target was read again")
	assert.Equal(t, 1, capabilitiesCalls, "Capabilities was read again")
}

// TestConfigure_RefusesTheCallersMistake holds Configure to a plain error,
// wrapping no ErrContract, a zero ConfiguredTarget and no findings for each
// mistake a caller can make: a nil registry, a key no target is registered
// under, which wraps ErrUnknownTarget, and raw that is not one valid JSON
// object, a name twice or invalid UTF-8 among them. The target panics in
// Configure, so a row reaching it fails as a breach: each mistake is refused
// before the target runs. Where a check reads what one before it refuses, a row
// says why it pins their order.
func TestConfigure_RefusesTheCallersMistake(t *testing.T) {
	t.Parallel()
	registry := registryOf(t, stubEmitter{target: "go", capabilities: stable, panicIn: "Configure"})
	const notAnObject = "emitters: configure go: configuration is not one valid JSON object"
	tests := []struct {
		registry *emitters.Registry
		name     string
		key      emitters.TargetKey
		words    string
		raw      []byte
		unknown  bool
	}{
		// Looking the key up reads the registry, so a nil one is refused first.
		{name: "a nil registry", registry: nil, key: "go", raw: []byte(emptyObject),
			words: "emitters: configure: nil registry"},
		{name: "an unknown key", registry: registry, key: "kotlin", raw: []byte(emptyObject), unknown: true,
			words: `emitters: configure "kotlin": target is not registered`},
		// The error refusing raw writes the key unquoted, which only a key
		// registered, and so one Validate admitted, makes safe, so an unknown
		// key is refused first.
		{name: "an unknown key beside raw that is not an object", registry: registry, key: "kotlin",
			raw: []byte("[1]"), unknown: true, words: `emitters: configure "kotlin": target is not registered`},
		{name: "no configuration", registry: registry, key: "go", raw: nil, words: notAnObject},
		{name: "an array", registry: registry, key: "go", raw: []byte("[1]"), words: notAnObject},
		{name: "a string", registry: registry, key: "go", raw: []byte(`"x"`), words: notAnObject},
		{name: "an object cut short", registry: registry, key: "go", raw: []byte("{"), words: notAnObject},
		{name: "two objects", registry: registry, key: "go", raw: []byte(`{"a":1}{}`), words: notAnObject},
		{name: "a name twice", registry: registry, key: "go", raw: []byte(`{"a":1,"a":2}`), words: notAnObject},
		{name: "a string that is not UTF-8", registry: registry, key: "go", raw: []byte("{\"a\":\"\xff\"}"),
			words: notAnObject},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			configuredTarget, diags, err := tc.registry.Configure(tc.key, tc.raw)
			require.Error(t, err)
			assert.NotErrorIs(t, err, emitters.ErrContract)
			if tc.unknown {
				assert.ErrorIs(t, err, emitters.ErrUnknownTarget)
			} else {
				assert.NotErrorIs(t, err, emitters.ErrUnknownTarget)
			}
			assert.Equal(t, tc.words, err.Error())
			assert.Zero(t, configuredTarget)
			assert.Nil(t, diags)
		})
	}
}

// TestConfigure_WrapsTheTargetsError holds a configuration the target refuses
// to the target's own error, wrapped with the key so a caller need not add
// it, reachable through errors.Is, as is an error it wraps, and no breach. A
// refusal returning no generator, as a target refusing does, is no
// nil-generator breach, and one returning a finding and a configuration that
// each break the contract is no breach either, since the error is read first;
// what is returned beside it is dropped.
func TestConfigure_WrapsTheTargetsError(t *testing.T) {
	t.Parallel()
	refusal := errors.New("stub refuses the configuration")
	nilsAtBound := make([]error, emitters.MaxErrorsWrapped)
	nilsAtBound[len(nilsAtBound)-1] = refusal
	tests := []struct {
		emitter stubEmitter
		name    string
	}{
		{name: "no generator and no findings", emitter: stubEmitter{target: "go", capabilities: stable, err: refusal}},
		{name: "a finding and a configuration each breaking the contract", emitter: stubEmitter{
			target: "go", capabilities: stable, err: refusal,
			generator:   stubGenerator{configuration: emitters.Configuration{Version: 0, Canonical: "{}"}},
			diagnostics: []ir.Diagnostic{finding("openapi/x")},
		}},
		{name: "an error wrapping another", emitter: stubEmitter{
			target: "go", capabilities: stable, err: fmt.Errorf("stub reads no package: %w", refusal),
		}},
		{name: "an error wrapping as many as a target's may", emitter: stubEmitter{
			target: "go", capabilities: stable, err: wrappedTimes(refusal, emitters.MaxErrorsWrapped),
		}},
		{name: "an error listing as many as a target's may", emitter: stubEmitter{
			target: "go", capabilities: stable, err: wrappedList(refusal, emitters.MaxErrorsWrapped),
		}},
		{name: "an error listing nil entries up to the bound", emitter: stubEmitter{
			target: "go", capabilities: stable, err: &stubListError{wrapped: nilsAtBound},
		}},
		{name: "an error listing two lists, together as many as a target's may", emitter: stubEmitter{
			target: "go", capabilities: stable, err: wrappedLists(refusal, emitters.MaxErrorsWrapped),
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			registry := registryOf(t, tc.emitter)

			configuredTarget, diags, err := registry.Configure("go", []byte(emptyObject))

			require.ErrorIs(t, err, tc.emitter.err)
			assert.ErrorIs(t, err, refusal)
			assert.Equal(t, "emitters: configure go: "+tc.emitter.err.Error(), err.Error())
			assert.NotErrorIs(t, err, emitters.ErrContract)
			assert.Zero(t, configuredTarget)
			assert.Nil(t, diags)
		})
	}
}

// wrappedTimes returns err wrapped count times over.
func wrappedTimes(err error, count int) error {
	for range count {
		err = stubWrapError{wrapped: err}
	}
	return err
}

// wrappedLists returns an error listing two lists of one length, which wraps
// count errors in all: the two lists and what each holds, err the last. count
// is even.
func wrappedLists(err error, count int) error {
	half := (count - 2) / 2
	return &stubListError{wrapped: []error{wrappedList(errors.New("stub leaf"), half), wrappedList(err, half)}}
}

// wrappedList returns an error whose Unwrap holds count non-nil errors ending in err.
func wrappedList(err error, count int) error {
	leaf := errors.New("stub leaf")
	children := make([]error, count)
	for index := range count - 1 {
		children[index] = leaf
	}
	children[count-1] = err
	return &stubListError{wrapped: children}
}

// stubWrapError wraps one error and reads as it does.
type stubWrapError struct{ wrapped error }

func (e stubWrapError) Error() string { return "stub wraps an error" }
func (e stubWrapError) Unwrap() error { return e.wrapped }

// unwrapsAtBound is the most Unwrap calls a count of what an error wraps makes
// before it refuses: the error's own, then one for each error up to the bound.
const unwrapsAtBound = emitters.MaxErrorsWrapped + 1

// unwrapCounter counts the Unwrap calls made of a stub error whose chain never
// ends, and panics on one past most, so a walk that lost its bound ends in a
// failed test rather than in a hang or the end of the machine's memory. A zero
// most sets no limit.
type unwrapCounter struct{ calls, most int }

// count adds one call.
func (c *unwrapCounter) count() {
	c.calls++
	if c.most > 0 && c.calls > c.most {
		panic(fmt.Sprintf("stub unwrapped more than %d times", c.most))
	}
}

// stubListError wraps one slice of errors and counts each Unwrap call.
type stubListError struct {
	wrapped []error
	unwraps unwrapCounter
}

func (*stubListError) Error() string { return "stub lists errors" }
func (e *stubListError) Unwrap() []error {
	e.unwraps.count()
	return e.wrapped
}

// listingItself returns an error whose tree never ends: its Unwrap holds itself
// width times. It panics on an Unwrap past most.
func listingItself(width, most int) *stubListError {
	listing := &stubListError{wrapped: make([]error, width), unwraps: unwrapCounter{most: most}}
	for index := range listing.wrapped {
		listing.wrapped[index] = listing
	}
	return listing
}

// stubLoopError is an error whose chain never ends: its Unwrap returns itself.
type stubLoopError struct{ unwraps unwrapCounter }

func (*stubLoopError) Error() string { return "stub loops" }
func (e *stubLoopError) Unwrap() error {
	e.unwraps.count()
	return e
}

// TestConfigure_RefusesATargetErrorWhoseChainNeverEnds holds a target's own
// error that wraps itself, alone or in a list, or more errors than a target's
// may wrap, in one list or between two, to a breach quoting it and not wrapping
// it, found within the unwraps the bound allows: errors.Is over either would
// hang the run, past its context, or overflow the stack, which ends the process.
func TestConfigure_RefusesATargetErrorWhoseChainNeverEnds(t *testing.T) {
	t.Parallel()
	require.Equal(t, 1024, emitters.MaxErrorsWrapped, "docs/emitters/contract/emitter.md#the-checked-calls states the bound")
	past := wrappedTimes(errors.New("stub refuses"), emitters.MaxErrorsWrapped+1)
	pastList := wrappedList(errors.New("stub refuses"), emitters.MaxErrorsWrapped+1)
	pastNils := &stubListError{wrapped: make([]error, emitters.MaxErrorsWrapped+1)}
	pastLists := wrappedLists(errors.New("stub refuses"), emitters.MaxErrorsWrapped+2)
	for _, tc := range []struct {
		refusal error
		name    string
		text    string
	}{
		{name: "an error unwrapping to itself", refusal: &stubLoopError{unwraps: unwrapCounter{most: unwrapsAtBound}}, text: "stub loops"},
		{name: "an error holding itself", refusal: listingItself(2, unwrapsAtBound), text: "stub lists errors"},
		{name: "one error past the bound", refusal: past, text: "stub wraps an error"},
		{name: "one listed error past the bound", refusal: pastList, text: "stub lists errors"},
		{name: "one nil entry past the bound", refusal: pastNils, text: "stub lists errors"},
		{name: "two lists past the bound together", refusal: pastLists, text: "stub lists errors"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			registry := registryOf(t, stubEmitter{target: "go", capabilities: stable, err: tc.refusal})

			configuredTarget, diagnostics, err := registry.Configure("go", []byte(emptyObject))

			require.ErrorIs(t, err, emitters.ErrContract)
			assert.EqualError(t, err, fmt.Sprintf(
				"emitters: configure go: Configure returned an error wrapping more than %d errors: %q: emitter broke its contract",
				emitters.MaxErrorsWrapped, tc.text))
			assert.NotErrorIs(t, err, emitters.ErrUnknownTarget, "and the breach's own chain ends")
			assert.Zero(t, configuredTarget)
			assert.Nil(t, diagnostics)
		})
	}
}

// TestConfigure_RefusesAWideSelfReferencingErrorWithoutGrowingItsStack holds a
// target error whose Unwrap returns 16,384 references to itself to a breach on
// the first Unwrap without pushing those entries onto the pending stack. It
// does not run in parallel, since allocation totals are process-wide.
func TestConfigure_RefusesAWideSelfReferencingErrorWithoutGrowingItsStack(t *testing.T) {
	costtest.UseOneProcessor(t)
	const width = 16_384
	wide := listingItself(width, 1)
	registry := registryOf(t, stubEmitter{target: "go", capabilities: stable, err: wide})
	raw := []byte(emptyObject)

	var (
		configuredTarget emitters.ConfiguredTarget
		diagnostics      []ir.Diagnostic
		err              error
	)
	bytesAllocated := costtest.FewestBytesAllocated(func() {
		wide.unwraps.calls = 0
		configuredTarget, diagnostics, err = registry.Configure("go", raw)
	})

	require.ErrorIs(t, err, emitters.ErrContract)
	assert.EqualError(t, err, fmt.Sprintf(
		"emitters: configure go: Configure returned an error wrapping more than %d errors: %q: emitter broke its contract",
		emitters.MaxErrorsWrapped, wide.Error()))
	assert.NotErrorIs(t, err, emitters.ErrUnknownTarget, "and the breach's own chain ends")
	assert.Equal(t, 1, wide.unwraps.calls, "wide error should be refused on its first Unwrap")
	assert.Zero(t, configuredTarget)
	assert.Nil(t, diagnostics)
	// Pushing wide.wrapped even once would allocate width*16 bytes (256 KiB);
	// refusing before pushing stays in the low kilobytes.
	assert.Less(t, bytesAllocated, uint64(width), "wide self-referencing error grew the pending stack")
}

// TestConfigure_RefusesATargetErrorCarryingARegistrySentinel holds a target's
// own error carrying ErrUnknownTarget or ErrContract, which only the registry
// assigns, to a breach naming the sentinel, ErrContract where it carries both,
// and quoting the error's text, bounded, with a zero ConfiguredTarget and no
// findings. The breach wraps neither the target's error nor ErrUnknownTarget,
// so errors.Is reads it as no unknown key, in whatever order a caller tests.
func TestConfigure_RefusesATargetErrorCarryingARegistrySentinel(t *testing.T) {
	t.Parallel()
	const carrying = "emitters: configure go: Configure returned an error carrying "
	tests := []struct {
		refusal error
		name    string
		words   string
	}{
		{name: "an error wrapping ErrUnknownTarget",
			refusal: fmt.Errorf("stub refuses: %w", emitters.ErrUnknownTarget),
			words: carrying + `ErrUnknownTarget, which only the registry assigns: ` +
				`"stub refuses: target is not registered": emitter broke its contract`},
		{name: "an error wrapping ErrContract",
			refusal: fmt.Errorf("stub refuses: %w", emitters.ErrContract),
			words: carrying + `ErrContract, which only the registry assigns: ` +
				`"stub refuses: emitter broke its contract": emitter broke its contract`},
		// An error carrying both names ErrContract, the one tested first.
		{name: "an error wrapping ErrUnknownTarget and ErrContract",
			refusal: fmt.Errorf("stub refuses: %w", errors.Join(emitters.ErrUnknownTarget, emitters.ErrContract)),
			words: carrying + `ErrContract, which only the registry assigns: ` +
				`"stub refuses: target is not registered\nemitter broke its contrac": emitter broke its contract`},
		{name: "an error of ten thousand runes wrapping ErrUnknownTarget",
			refusal: fmt.Errorf("%s: %w", strings.Repeat("a", 10_000), emitters.ErrUnknownTarget),
			words: carrying + `ErrUnknownTarget, which only the registry assigns: ` +
				`"` + strings.Repeat("a", 64) + `": emitter broke its contract`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			registry := registryOf(t, stubEmitter{target: "go", capabilities: stable, err: tc.refusal})

			configuredTarget, diags, err := registry.Configure("go", []byte(emptyObject))

			require.ErrorIs(t, err, emitters.ErrContract)
			assert.Equal(t, tc.words, err.Error())
			assert.NotErrorIs(t, err, tc.refusal, "the breach wraps the target's error")
			assert.NotErrorIs(t, err, emitters.ErrUnknownTarget, "the breach reads as an unknown key")
			assert.Zero(t, configuredTarget)
			assert.Nil(t, diags)
		})
	}
}

// TestConfigure_RefusesABreach holds Configure to a breach, wrapping
// ErrContract and naming the key and the rule broken, with a zero
// ConfiguredTarget and no findings, for each way a target breaks the contract
// while configuring: a panic, which the breach wraps; no generator; a finding
// outside its namespaces, failing irverify against no sources, saying nothing
// was written or outside the upgrade report; and a configuration below version
// 1 or not in the one canonical form. Each is at most maxBreachLength bytes,
// the widest quotes included. A thousand-byte severity draws irverify's breach:
// the upgrade report's check, quoting it whole, reads only what irverify
// admitted.
func TestConfigure_RefusesABreach(t *testing.T) {
	t.Parallel()
	longName := strings.Repeat("a", 1000)
	unprintableName := strings.Repeat(unprintable, 100)
	tests := []struct {
		emitter  emitters.Emitter
		panicked any
		name     string
		words    []string
		// oneOf holds, for a row breaking two duties, the words of each, of
		// which the breach holds one: which is named is no part of the
		// contract.
		oneOf []string
	}{
		{name: "a panic in Configure", emitter: stubEmitter{target: "go", capabilities: stable, panicIn: "Configure"},
			panicked: "stub panics in Configure", words: []string{"Configure: ", "stub panics in Configure"}},
		{name: "a panic in Configuration",
			emitter:  stubEmitter{target: "go", capabilities: stable, generator: stubGenerator{panicIn: "Configuration"}},
			panicked: "stub panics in Configuration", words: []string{"Configuration: ", "stub panics in Configuration"}},
		// errors.Is reads this breach as a caller's mistake too, so a caller
		// tests ErrContract first.
		{name: "a panic in Configure with ErrUnknownTarget",
			emitter: stubPanicsWithAnError{
				panicked: emitters.ErrUnknownTarget, stubEmitter: stubEmitter{target: "go", capabilities: stable},
			},
			panicked: emitters.ErrUnknownTarget, words: []string{"Configure: ", "target is not registered"}},
		// errors.Is(err, ErrContract), which a caller tests first, answers
		// before it reaches what the target panicked with, whose Is panics.
		{name: "a panic in Configure with an error whose Is panics",
			emitter: stubPanicsWithAnError{
				panicked: stubFaultyError{panicIn: "Is"}, stubEmitter: stubEmitter{target: "go", capabilities: stable},
			},
			panicked: stubFaultyError{panicIn: "Is"}, words: []string{"Configure: ", "stub refuses the configuration"}},
		// Reading the target's own error runs its methods, Is to find a
		// sentinel and Error to quote it, behind the barrier.
		{name: "an error whose Is panics",
			emitter:  stubEmitter{target: "go", capabilities: stable, err: stubFaultyError{panicIn: "Is"}},
			panicked: "stub panics in Is", words: []string{"Configure's error: ", "stub panics in Is"}},
		{name: "an error carrying ErrUnknownTarget whose Error panics",
			emitter:  stubEmitter{target: "go", capabilities: stable, err: stubFaultyError{panicIn: "Error"}},
			panicked: "stub panics in Error", words: []string{"Configure's error: ", "stub panics in Error"}},
		{name: "a nil generator", emitter: stubEmitter{target: "go", capabilities: stable},
			words: []string{"Configure returned a nil generator and no error"}},
		// Reading the configuration calls the generator, so a nil one is
		// refused first: after, a nil pointer would read as a panic of the
		// target's.
		{name: "a nil pointer generator",
			emitter: stubEmitter{target: "go", capabilities: stable, generator: (*stubGenerator)(nil)},
			words:   []string{"Configure returned a nil generator and no error"}},
		{name: "a nil func generator",
			emitter: stubEmitter{target: "go", capabilities: stable, generator: stubFuncGenerator(nil)},
			words:   []string{"Configure returned a nil generator and no error"}},
		{name: "a nil chan generator",
			emitter: stubEmitter{target: "go", capabilities: stable, generator: stubChanGenerator(nil)},
			words:   []string{"Configure returned a nil generator and no error"}},
		{name: "a code of another format", emitter: reporting(func(diag *ir.Diagnostic) { diag.Code = "openapi/x" }),
			oneOf: []string{
				`diagnostic 1: code "openapi/x" is in neither emitters/go/ nor emitters/ident/`,
				`diagnostic 1 is coded "openapi/x", outside emitters/go/, where the upgrade report is the target's own`,
			}},
		{name: "a code naming two segments",
			emitter: reporting(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/a/b" }),
			words:   []string{`diagnostic 1: code "emitters/go/a/b": segment "a/b" holds "/"`}},
		{name: "a code of the plan's namespace",
			emitter: reporting(func(diag *ir.Diagnostic) { diag.Code = "emitters/plan/x" }),
			oneOf: []string{
				`diagnostic 1: code "emitters/plan/x" is in neither emitters/go/ nor emitters/ident/`,
				`diagnostic 1 is coded "emitters/plan/x", outside emitters/go/, where the upgrade report is the target's own`,
			}},
		{name: "a severity of a thousand bytes the IR does not declare",
			emitter: reporting(func(diag *ir.Diagnostic) { diag.Severity = ir.Severity(longName) }),
			words:   []string{"finding breaks ir/unknown-severity at diagnostics[1].Severity"}},
		{name: "the zero provenance, naming source 0",
			emitter: reporting(func(diag *ir.Diagnostic) { diag.Provenance = ir.Provenance{} }),
			words:   []string{"finding breaks ir/provenance-source-out-of-range at diagnostics[1].Provenance"}},
		{name: "a related entry at source 0",
			emitter: reporting(withRelated(func(related *ir.Related) { related.Provenance = ir.Provenance{Source: 0} })),
			words:   []string{"finding breaks ir/provenance-source-out-of-range at diagnostics[1].Related[0].Provenance"}},
		{name: "a related entry with no role",
			emitter: reporting(withRelated(func(related *ir.Related) { related.Role = "" })),
			oneOf: []string{
				"finding breaks ir/unknown-related-role at diagnostics[1].Related[0].Role",
				`diagnostic 1 names node "t", but configuring reads no document`,
			}},
		{name: "a message that is not UTF-8",
			emitter: reporting(func(diag *ir.Diagnostic) { diag.Message = "\xff" }),
			words:   []string{"finding breaks ir/invalid-utf8 at diagnostics[1].Message"}},
		{name: "a code of a hundred unprintable runes",
			emitter: reporting(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/" + unprintableName }),
			words:   []string{`diagnostic 1: code "emitters/go/\U0010fffd`, `segment "\U0010fffd`, `holds "\U0010fffd"`}},
		{name: "no-artifacts", emitter: reporting(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/no-artifacts" }),
			words: []string{"diagnostic 1 is coded emitters/go/no-artifacts, but configuring writes nothing"}},
		{name: "a warning", emitter: reporting(func(diag *ir.Diagnostic) { diag.Severity = ir.SeverityWarning }),
			words: []string{"diagnostic 1 is warning, where the upgrade report is info"}},
		{name: "an error", emitter: reporting(func(diag *ir.Diagnostic) { diag.Severity = ir.SeverityError }),
			words: []string{"diagnostic 1 is error, where the upgrade report is info"}},
		{name: "an info relayed from the ident package", emitter: reporting(func(diag *ir.Diagnostic) { diag.Code = "emitters/ident/y" }),
			words: []string{`diagnostic 1 is coded "emitters/ident/y", outside emitters/go/, where the upgrade report is the target's own`}},
		{name: "a finding naming a node", emitter: reporting(func(diag *ir.Diagnostic) { diag.Provenance.Node = "t" }),
			words: []string{`diagnostic 1 names node "t", but configuring reads no document`}},
		{name: "a related entry naming a node", emitter: reporting(withRelated(func(*ir.Related) {})),
			words: []string{`diagnostic 1 names node "t", but configuring reads no document`}},
		{name: "version 0", emitter: configuring(emitters.Configuration{Version: 0, Canonical: "{}"}),
			words: []string{"configuration version 0 is below 1"}},
		{name: "an empty canonical configuration", emitter: configuring(emitters.Configuration{Version: 1, Canonical: ""}),
			words: []string{`canonical configuration "" is not a JSON object`}},
		{name: "a canonical array", emitter: configuring(emitters.Configuration{Version: 1, Canonical: "[1]"}),
			words: []string{`canonical configuration "[1]" is not a JSON object`}},
		{name: "a canonical string", emitter: configuring(emitters.Configuration{Version: 1, Canonical: `"x"`}),
			words: []string{`canonical configuration "\"x\"" is not a JSON object`}},
		{name: "an object holding a space", emitter: configuring(emitters.Configuration{Version: 1, Canonical: "{ }"}),
			words: []string{`canonical configuration "{ }" differs from its canonical form "{}"`}},
		{name: "members out of order", emitter: configuring(emitters.Configuration{Version: 1, Canonical: `{"b":1,"a":2}`}),
			words: []string{`canonical configuration "{\"b\":1,\"a\":2}" differs from its canonical form "{\"a\":2,\"b\":1}"`}},
		{name: "a member named twice", emitter: configuring(emitters.Configuration{Version: 1, Canonical: `{"a":1,"a":2}`}),
			words: []string{`canonical configuration "{\"a\":1,\"a\":2}" does not canonicalize: `, `duplicate object member name \"a\"`}},
		{name: "a long member named twice",
			emitter: configuring(emitters.Configuration{Version: 1, Canonical: `{"` + longName + `":1,"` + longName + `":2}`}),
			words:   []string{"does not canonicalize: ", `duplicate object member name \"aaaa`}},
		{name: "a member of a hundred unprintable runes named twice",
			emitter: configuring(emitters.Configuration{
				Version: 1, Canonical: `{"` + unprintableName + `":1,"` + unprintableName + `":2}`,
			}),
			words: []string{`canonical configuration "{\"\U0010fffd`, "does not canonicalize: "}},
		{name: "a fraction of zero", emitter: configuring(emitters.Configuration{Version: 1, Canonical: `{"a":1.0}`}),
			words: []string{`canonical configuration "{\"a\":1.0}" differs from its canonical form "{\"a\":1}"`}},
		{name: "an escaped solidus", emitter: configuring(emitters.Configuration{Version: 1, Canonical: `{"a":"\/"}`}),
			words: []string{`canonical configuration "{\"a\":\"\\/\"}" differs from its canonical form "{\"a\":\"/\"}"`}},
		{name: "a negative zero", emitter: configuring(emitters.Configuration{Version: 1, Canonical: `{"a":-0}`}),
			words: []string{`canonical configuration "{\"a\":-0}" differs from its canonical form "{\"a\":0}"`}},
		{name: "a string that is not UTF-8",
			emitter: configuring(emitters.Configuration{Version: 1, Canonical: "{\"a\":\"\xff\"}"}),
			words:   []string{`canonical configuration "{\"a\":\"\xff\"}" does not canonicalize: `, "invalid UTF-8"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			registry := registryOf(t, tc.emitter)

			configuredTarget, diags, err := registry.Configure("go", []byte(emptyObject))

			require.ErrorIs(t, err, emitters.ErrContract)
			assert.Contains(t, err.Error(), "emitters: configure go: ")
			assert.LessOrEqual(t, len(err.Error()), maxBreachLength, "the breach quotes the target's text unbounded")
			for _, word := range tc.words {
				assert.Contains(t, err.Error(), word)
			}
			assertHoldsOneOf(t, err, tc.oneOf)
			if tc.panicked != nil {
				var panicErr *panicguard.PanicError
				require.ErrorAs(t, err, &panicErr, "the breach does not wrap the panic")
				assert.Equal(t, tc.panicked, panicErr.Value())
			}
			if panicked, isError := tc.panicked.(error); isError {
				assert.ErrorIs(t, err, panicked, "the breach does not reach what the target panicked with")
			}
			assert.Zero(t, configuredTarget)
			assert.Nil(t, diags)
		})
	}
}

// hiddenOptions is embedded in unreadableOptions through a pointer.
type hiddenOptions struct{ Level int }

// unreadableOptions is a target's options in a layout json/v2 panics decoding.
type unreadableOptions struct {
	*hiddenOptions `json:"hidden"`
}

// stubUnreadableOptions is a stubEmitter decoding its options as
// unreadableOptions, through the reading every target's Configure calls.
type stubUnreadableOptions struct{ stubEmitter }

// Configure panics as json/v2 does.
func (s stubUnreadableOptions) Configure(raw []byte) (emitters.Generator, []ir.Diagnostic, error) {
	schema := options.Schema[unreadableOptions]{Versions: []options.Version[unreadableOptions]{{}}}
	_, _, report, err := options.Decode(schema, raw, "emitters/go/outdated-options-version")
	return s.generator, report, err
}

// TestConfigure_RefusesOptionsJSONPanicsOn holds options of a type json/v2
// panics on to being the target's breach, not an error in the project's
// configuration.
func TestConfigure_RefusesOptionsJSONPanicsOn(t *testing.T) {
	t.Parallel()
	registry := registryOf(t, stubUnreadableOptions{stubEmitter{
		target: "go", capabilities: stable, generator: stubGenerator{configuration: firstVersion},
	}})
	configuredTarget, _, err := registry.Configure("go", []byte(`{"version":1}`))
	require.ErrorIs(t, err, emitters.ErrContract)
	var panicErr *panicguard.PanicError
	require.ErrorAs(t, err, &panicErr)
	assert.Zero(t, configuredTarget)
}

// TestConfigure_AdmitsWhatTheContractAllows configures a target reporting the
// upgrade report, info findings under its own code naming no source and no
// node, with configurations already in the canonical form, an integer past
// float64's precision among them, since a configuration's integers are kept
// as written. Each is bound, and the findings returned as the target said
// them, in the order said, an info whose code begins with the one saying
// nothing was written among them, since that code is matched whole. No row
// carries a related entry: irverify refuses one naming neither a source nor a
// node (ir/empty-related), and configuring admits neither.
func TestConfigure_AdmitsWhatTheContractAllows(t *testing.T) {
	t.Parallel()
	report := []ir.Diagnostic{behind("package"), behind("naming")}
	tests := []struct {
		name          string
		configuration emitters.Configuration
		diagnostics   []ir.Diagnostic
	}{
		{name: "the empty object", configuration: emitters.Configuration{Version: 1, Canonical: "{}"}, diagnostics: report},
		{name: "an integer past float64's precision", diagnostics: report,
			configuration: emitters.Configuration{Version: 1, Canonical: `{"a":9007199254740993}`}},
		{name: "an info whose code begins with no-artifacts", configuration: firstVersion,
			diagnostics: []ir.Diagnostic{behind("package"), finding("emitters/go/no-artifacts-x")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			registry := registryOf(t, configuring(tc.configuration, tc.diagnostics...))

			configuredTarget, diags, err := registry.Configure("go", []byte(emptyObject))

			require.NoError(t, err)
			assert.Empty(t, cmp.Diff(tc.diagnostics, diags))
			key, configuration := emitters.ConfiguredTargetParts(configuredTarget)
			assert.Equal(t, emitters.TargetKey("go"), key)
			assert.Equal(t, tc.configuration, configuration)
		})
	}
}

// TestConfigure_ReturnsCopies holds the findings Configure returns apart from
// the target's: a target changing what it returned once Configure has
// returned changes nothing the caller holds, and each finding comes back in
// the order said. No finding Configure admits carries a related entry, so
// ConfiguredTarget.Generate's tests hold the copy of one.
func TestConfigure_ReturnsCopies(t *testing.T) {
	t.Parallel()
	said := []ir.Diagnostic{behind("package"), behind("naming")}
	want := []ir.Diagnostic{behind("package"), behind("naming")}
	registry := registryOf(t, configuring(firstVersion, said...))

	_, diags, err := registry.Configure("go", []byte(emptyObject))
	require.NoError(t, err)
	for index := range said {
		said[index].Message = "changed once Configure returned"
	}

	assert.Empty(t, cmp.Diff(want, diags))
}
