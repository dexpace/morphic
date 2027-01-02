// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/panicguard"
)

// The capabilities of a target in each state of its life, with no successor.
var (
	hidden       = emitters.Capabilities{Lifecycle: emitters.LifecycleHidden}
	experimental = emitters.Capabilities{Lifecycle: emitters.LifecycleExperimental}
	stable       = emitters.Capabilities{Lifecycle: emitters.LifecycleStable}
	sunset       = emitters.Capabilities{Lifecycle: emitters.LifecycleSunset}
)

// stubFuncEmitter is a target of kind func, whose nil value cannot serve a
// method calling it. Its own methods never call it, so a registry admitting a
// nil one fails the row at once on its error rather than inside a call.
type stubFuncEmitter func()

// Target answers "go".
func (stubFuncEmitter) Target() emitters.TargetKey { return "go" }

// Capabilities answers a stable target.
func (stubFuncEmitter) Capabilities() emitters.Capabilities { return stable }

// Configure returns no generator, no findings and no error.
func (stubFuncEmitter) Configure([]byte) (emitters.Generator, []ir.Diagnostic, error) {
	return nil, nil, nil
}

// stubChanEmitter is a target of kind chan, whose nil value blocks a method
// receiving from it for ever. Its own methods never receive, so a registry
// admitting a nil one fails the row at once on its error rather than hanging.
type stubChanEmitter chan struct{}

// Target answers "go".
func (stubChanEmitter) Target() emitters.TargetKey { return "go" }

// Capabilities answers a stable target.
func (stubChanEmitter) Capabilities() emitters.Capabilities { return stable }

// Configure returns no generator, no findings and no error.
func (stubChanEmitter) Configure([]byte) (emitters.Generator, []ir.Diagnostic, error) {
	return nil, nil, nil
}

// stubSliceEmitter is a target of kind slice whose methods only read it, so
// its nil value serves them.
type stubSliceEmitter []emitters.TargetKey

// Target answers the first key the slice holds, or "go" where it holds none.
func (s stubSliceEmitter) Target() emitters.TargetKey {
	if len(s) > 0 {
		return s[0]
	}
	return "go"
}

// Capabilities answers a stable target.
func (stubSliceEmitter) Capabilities() emitters.Capabilities { return stable }

// Configure returns no generator, no findings and no error.
func (stubSliceEmitter) Configure([]byte) (emitters.Generator, []ir.Diagnostic, error) {
	return nil, nil, nil
}

// stubMapEmitter is a target of kind map whose methods only read it, so its
// nil value serves them.
type stubMapEmitter map[string]emitters.TargetKey

// Target answers the key the map holds under "target", or "go" where it holds
// none.
func (m stubMapEmitter) Target() emitters.TargetKey {
	if key, found := m["target"]; found {
		return key
	}
	return "go"
}

// Capabilities answers a stable target.
func (stubMapEmitter) Capabilities() emitters.Capabilities { return stable }

// Configure returns no generator, no findings and no error.
func (stubMapEmitter) Configure([]byte) (emitters.Generator, []ir.Diagnostic, error) {
	return nil, nil, nil
}

// registerRefusal is a target a registry refuses: what the error says, in
// fragments, and whether it is a breach of the contract or the caller's
// mistake. A breach wraps, beside ErrContract, the panic a method raised,
// with the value panicked, or the key rule's error for the key refused.
type registerRefusal struct {
	registry *emitters.Registry
	emitter  emitters.Emitter
	name     string
	panicked string
	refused  emitters.TargetKey
	words    []string
	breach   bool
}

// TestRegister_Refuses holds Register to each of its refusals: the caller's
// mistakes as plain errors, and a target's breach, wrapping ErrContract and
// naming the rule the target broke. A message names the key bare once
// Validate admits it, quoted after "register:" before then, and not at all
// where Target panicked. A refused target leaves the registry listing what it
// listed.
func TestRegister_Refuses(t *testing.T) {
	t.Parallel()
	tests := []registerRefusal{
		{name: "a nil emitter", registry: emitters.NewRegistry(), emitter: nil,
			words: []string{"emitters: register: nil emitter"}},
		{name: "a nil pointer emitter", registry: emitters.NewRegistry(), emitter: (*stubEmitter)(nil),
			words: []string{"emitters: register: nil emitter"}},
		{name: "a nil func emitter", registry: emitters.NewRegistry(), emitter: stubFuncEmitter(nil),
			words: []string{"emitters: register: nil emitter"}},
		{name: "a nil chan emitter", registry: emitters.NewRegistry(), emitter: stubChanEmitter(nil),
			words: []string{"emitters: register: nil emitter"}},
		{name: "a key registered twice", registry: registryOf(t, stubEmitter{target: "go", capabilities: stable}),
			emitter: stubEmitter{target: "go", capabilities: hidden},
			words:   []string{"emitters: register go: already registered"}},
		{name: "a nil registry", registry: nil, emitter: stubEmitter{target: "go", capabilities: stable},
			words: []string{"emitters: register: nil registry"}},

		{name: "a key breaking the key rule", registry: emitters.NewRegistry(), breach: true,
			emitter: stubEmitter{target: "Go", capabilities: stable},
			refused: "Go",
			words:   []string{`emitters: register: key "Go": segment "Go" holds "G"`}},
		{name: "a key naming a kernel package", registry: emitters.NewRegistry(), breach: true,
			emitter: stubEmitter{target: "plan", capabilities: stable},
			refused: "plan",
			words:   []string{`emitters: register: key "plan": first segment "plan" names the kernel package`}},
		{name: "a key breaking the key rule beside no lifecycle", registry: emitters.NewRegistry(), breach: true,
			emitter: stubEmitter{target: "Go", capabilities: emitters.Capabilities{}},
			refused: "Go",
			words:   []string{`emitters: register: key "Go": segment "Go" holds "G"`}},
		{name: "no lifecycle", registry: emitters.NewRegistry(), breach: true,
			emitter: stubEmitter{target: "go", capabilities: emitters.Capabilities{}},
			words:   []string{`emitters: register go: lifecycle "" is none of`}},
		{name: "a lifecycle outside the four", registry: emitters.NewRegistry(), breach: true,
			emitter: stubEmitter{target: "go", capabilities: emitters.Capabilities{Lifecycle: "retired"}},
			words:   []string{`emitters: register go: lifecycle "retired" is none of`}},
		{name: "a successor on a stable target", registry: emitters.NewRegistry(), breach: true,
			emitter: stubEmitter{target: "go", capabilities: withSuccessor(stable, "kotlin")},
			words:   []string{`emitters: register go: successor "kotlin" on a target that is stable, not sunset`}},
		{name: "a successor on an experimental target", registry: emitters.NewRegistry(), breach: true,
			emitter: stubEmitter{target: "go", capabilities: withSuccessor(experimental, "kotlin")},
			words:   []string{`emitters: register go: successor "kotlin" on a target that is experimental, not sunset`}},
		{name: "a successor on a hidden target", registry: emitters.NewRegistry(), breach: true,
			emitter: stubEmitter{target: "go", capabilities: withSuccessor(hidden, "kotlin")},
			words:   []string{`emitters: register go: successor "kotlin" on a target that is hidden, not sunset`}},
		{name: "a successor breaking the key rule", registry: emitters.NewRegistry(), breach: true,
			emitter: stubEmitter{target: "go", capabilities: withSuccessor(sunset, "Go")},
			refused: "Go",
			words:   []string{`emitters: register go: successor "Go": segment "Go" holds "G"`}},
		{name: "a successor naming the target itself", registry: emitters.NewRegistry(), breach: true,
			emitter: stubEmitter{target: "go", capabilities: withSuccessor(sunset, "go")},
			words:   []string{`emitters: register go: successor "go" is the target's own key`}},
		{name: "a panic in Target", registry: emitters.NewRegistry(), breach: true,
			emitter:  stubEmitter{target: "go", capabilities: stable, panicIn: "Target"},
			panicked: "stub panics in Target",
			words:    []string{"emitters: register: Target: ", "stub panics in Target"}},
		{name: "a panic in Capabilities", registry: emitters.NewRegistry(), breach: true,
			emitter:  stubEmitter{target: "go", capabilities: stable, panicIn: "Capabilities"},
			panicked: "stub panics in Capabilities",
			words:    []string{`emitters: register: key "go": Capabilities: `, "stub panics in Capabilities"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			listed := tc.registry.Targets()
			err := tc.registry.Register(tc.emitter)
			require.Error(t, err)
			if tc.breach {
				assert.ErrorIs(t, err, emitters.ErrContract)
			} else {
				assert.NotErrorIs(t, err, emitters.ErrContract)
			}
			for _, word := range tc.words {
				assert.Contains(t, err.Error(), word)
			}
			if tc.panicked != "" {
				var panicErr *panicguard.PanicError
				require.ErrorAs(t, err, &panicErr, "the breach does not wrap the panic")
				assert.Equal(t, tc.panicked, panicErr.Value())
			}
			if tc.refused != "" {
				keyErr := tc.refused.Validate()
				require.Error(t, keyErr)
				assert.Contains(t, wrappedMessages(t, err), keyErr.Error(), "the breach does not wrap the key rule's error")
			}
			assert.Equal(t, listed, tc.registry.Targets(), "a refused target is registered")
		})
	}
}

// maxWrapDepth bounds the chain wrappedMessages follows beneath each error a
// breach wraps: a breach wraps its detail, and the detail at most a key rule's
// error.
const maxWrapDepth = 4

// wrappedMessages returns the message of each error err wraps beside
// ErrContract, and of each error those wrap in turn, failing the test where
// err wraps no list of errors.
func wrappedMessages(t *testing.T, err error) []string {
	t.Helper()
	var joined interface{ Unwrap() []error }
	require.ErrorAs(t, err, &joined, "the breach wraps no list of errors")
	var messages []string
	for _, wrapped := range joined.Unwrap() {
		for depth := 0; wrapped != nil && !errors.Is(wrapped, emitters.ErrContract); depth++ {
			require.Less(t, depth, maxWrapDepth, "the breach wraps a chain deeper than a detail and its cause")
			messages = append(messages, wrapped.Error())
			wrapped = errors.Unwrap(wrapped)
		}
	}
	return messages
}

// TestRefusals_QuoteABoundedPrefixOfWhatTheyRefuse refuses a key, a successor
// and a lifecycle of a thousand runes, through Validate and through Register,
// and holds each quote of it to its first 64 runes, so a target's string
// cannot size the message. A key Validate has admitted is named bare, as
// "emitters: register <key>:" says it, so no row bounds that.
func TestRefusals_QuoteABoundedPrefixOfWhatTheyRefuse(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 1000)
	bounded := `"` + strings.Repeat("a", 64) + `"`
	register := func(emitter emitters.Emitter) func() error {
		return func() error { return emitters.NewRegistry().Register(emitter) }
	}
	tests := []struct {
		refuse func() error
		name   string
		quoted string
	}{
		{name: "Validate, a segment holding a refused character", quoted: bounded,
			refuse: emitters.TargetKey(long + "G").Validate},
		{name: "Validate, a segment beginning with a dash", quoted: `"-` + strings.Repeat("a", 63) + `"`,
			refuse: emitters.TargetKey("-" + long).Validate},
		{name: "Register, a key the key rule refuses", quoted: bounded,
			refuse: register(stubEmitter{target: emitters.TargetKey(long + "G"), capabilities: stable})},
		{name: "Register, a panic in Capabilities", quoted: bounded,
			refuse: register(stubEmitter{target: emitters.TargetKey(long), capabilities: stable, panicIn: "Capabilities"})},
		{name: "Register, a lifecycle outside the four", quoted: bounded,
			refuse: register(stubEmitter{target: "go", capabilities: emitters.Capabilities{Lifecycle: emitters.Lifecycle(long)}})},
		{name: "Register, a successor on a stable target", quoted: bounded,
			refuse: register(stubEmitter{target: "go", capabilities: withSuccessor(stable, emitters.TargetKey(long))})},
		{name: "Register, a successor the key rule refuses", quoted: bounded,
			refuse: register(stubEmitter{target: "go", capabilities: withSuccessor(sunset, emitters.TargetKey(long+"G"))})},
		{name: "Register, a successor naming the target itself", quoted: bounded,
			refuse: register(stubEmitter{target: emitters.TargetKey(long), capabilities: withSuccessor(sunset, emitters.TargetKey(long))})},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.refuse()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.quoted, "the quote does not stop at 64 runes")
			assert.NotContains(t, err.Error(), `"`+strings.Repeat("a", 65), "a quote runs past 64 runes")
		})
	}
}

// withSuccessor returns capabilities naming successor as the target replacing
// it.
func withSuccessor(capabilities emitters.Capabilities, successor emitters.TargetKey) emitters.Capabilities {
	capabilities.Successor = successor
	return capabilities
}

// TestRegister_AdmitsWhatIsNotANilTarget registers a target of each kind
// whose nil value Register refuses, holding a value, and a nil slice and a
// nil map whose methods only read them: a nil value of a kind that serves its
// methods is no caller's mistake.
func TestRegister_AdmitsWhatIsNotANilTarget(t *testing.T) {
	t.Parallel()
	tests := []struct {
		emitter emitters.Emitter
		name    string
	}{
		{name: "a pointer", emitter: &stubEmitter{target: "go", capabilities: stable}},
		{name: "a func", emitter: stubFuncEmitter(func() {})},
		{name: "a chan", emitter: make(stubChanEmitter)},
		{name: "a nil slice", emitter: stubSliceEmitter(nil)},
		{name: "a nil map", emitter: stubMapEmitter(nil)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			registry := emitters.NewRegistry()
			require.NoError(t, registry.Register(tc.emitter))
			assert.Equal(t, []emitters.TargetKey{"go"}, registry.Targets())
		})
	}
}

// TestRegister_ReadsTheTargetOnce holds the registry to what it read when the
// target registered: listing it and answering its capabilities read neither
// method again, so a target answering otherwise later changes nothing.
func TestRegister_ReadsTheTargetOnce(t *testing.T) {
	t.Parallel()
	var targetCalls, capabilitiesCalls int
	registry := registryOf(t, stubEmitter{
		target: "go", capabilities: stable, targetCalls: &targetCalls, capabilitiesCalls: &capabilitiesCalls,
	})

	assert.Equal(t, []emitters.TargetKey{"go"}, registry.Targets())
	capabilities, found := registry.Capabilities("go")
	assert.True(t, found)
	assert.Equal(t, stable, capabilities)

	assert.Equal(t, 1, targetCalls, "Target was read again")
	assert.Equal(t, 1, capabilitiesCalls, "Capabilities was read again")
}

// TestTargets_AreSortedAndLeaveOutAHiddenOne registers targets in descending
// order, in every state of life, and holds the listing to the keys sorted by
// bytes, the hidden one left out. Registered so, a listing that skipped the
// sort failed each of 200 runs on Go 1.27. "mock-go" sorts before "mock/go" by
// bytes, as "-" is 0x2D and "/" 0x2F, but after it segment by segment, as
// "mock" sorts before "mock-go".
func TestTargets_AreSortedAndLeaveOutAHiddenOne(t *testing.T) {
	t.Parallel()
	registry := registryOf(t,
		stubEmitter{target: "zz", capabilities: hidden},
		stubEmitter{target: "mock/go", capabilities: experimental},
		stubEmitter{target: "mock-go", capabilities: stable},
		stubEmitter{target: "kotlin-jvm", capabilities: withSuccessor(sunset, "kotlin")},
		stubEmitter{target: "go", capabilities: stable},
	)
	assert.Equal(t, []emitters.TargetKey{"go", "kotlin-jvm", "mock-go", "mock/go"}, registry.Targets())
}

// TestTargets_ANilOrEmptyRegistryListsNone holds a registry with nothing to
// list to an empty list that is not nil, so a caller encoding it writes [].
func TestTargets_ANilOrEmptyRegistryListsNone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		registry *emitters.Registry
		name     string
	}{
		{name: "a nil registry", registry: nil},
		{name: "the zero registry", registry: &emitters.Registry{}},
		{name: "a new registry", registry: emitters.NewRegistry()},
		{name: "a registry holding a hidden target alone", registry: registryOf(t, stubEmitter{target: "go", capabilities: hidden})},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			targets := tc.registry.Targets()
			assert.NotNil(t, targets)
			assert.Empty(t, targets)
		})
	}
}

// TestCapabilities_AnswersWhatRegisterRead holds Capabilities to the
// capabilities each target registered with, a hidden one's and a sunset one's
// with and without a successor among them, and to the zero value and false
// for a key no target is registered under, in a nil registry too.
func TestCapabilities_AnswersWhatRegisterRead(t *testing.T) {
	t.Parallel()
	replaced := withSuccessor(sunset, "kotlin")
	registry := registryOf(t,
		stubEmitter{target: "go", capabilities: hidden},
		stubEmitter{target: "kotlin-jvm", capabilities: replaced},
		stubEmitter{target: "java", capabilities: sunset},
	)
	tests := []struct {
		registry *emitters.Registry
		name     string
		key      emitters.TargetKey
		want     emitters.Capabilities
		found    bool
	}{
		{name: "a hidden target", registry: registry, key: "go", want: hidden, found: true},
		{name: "a sunset target naming a successor", registry: registry, key: "kotlin-jvm", want: replaced, found: true},
		{name: "a sunset target naming none", registry: registry, key: "java", want: sunset, found: true},
		{name: "an unknown key", registry: registry, key: "kotlin", want: emitters.Capabilities{}, found: false},
		{name: "a nil registry", registry: nil, key: "go", want: emitters.Capabilities{}, found: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			capabilities, found := tc.registry.Capabilities(tc.key)
			assert.Equal(t, tc.want, capabilities)
			assert.Equal(t, tc.found, found)
		})
	}
}
