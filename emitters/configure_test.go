// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/barrier"
	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/ir"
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
	return ir.Related{Role: ir.RelatedChosen, Provenance: ir.Provenance{Source: ir.NoSource, Node: "t"}}
}

// behind returns the finding of the upgrade report about setting: an info
// coded emitters/go/options-behind, naming no source and no node.
func behind(setting string) ir.Diagnostic {
	diag := finding("emitters/go/options-behind")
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
func (stubFuncGenerator) Generate(context.Context, emitters.EmitterInput) emitters.EmitterOutput {
	return emitters.EmitterOutput{}
}

// stubChanGenerator is a generator of kind chan, whose nil value blocks a
// method receiving from it for ever. Its own methods never receive, so
// Configure admitting a nil one fails the row on its error rather than
// hanging.
type stubChanGenerator chan struct{}

// Configuration answers version 1 with no option set.
func (stubChanGenerator) Configuration() emitters.Configuration { return firstVersion }

// Generate returns no artifact and no finding.
func (stubChanGenerator) Generate(context.Context, emitters.EmitterInput) emitters.EmitterOutput {
	return emitters.EmitterOutput{}
}

// TestConfigure_BindsTheRegisteredTarget holds the Bound Configure returns to
// the key it was asked for and the configuration that target's generator
// reported, a hidden target's included, so two targets of one registry are
// never bound to each other's generator. Each target receives the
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
			bound, diags, err := registry.Configure(tc.key, []byte(tc.raw))
			require.NoError(t, err)
			assert.Empty(t, diags)
			assert.Equal(t, tc.raw, string(*tc.received), "the target received another configuration")
			key, configuration := emitters.BoundParts(bound)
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
// wrapping no ErrContract, a zero Bound and no findings for each mistake a
// caller can make: a nil registry, a key no target is registered under, which
// wraps ErrUnknownTarget, and raw that is not one valid JSON object, a name
// twice or invalid UTF-8 among them. The target panics in Configure, so a row
// reaching it fails as a breach: each mistake is refused before the target
// runs.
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
		{name: "a nil registry", registry: nil, key: "go", raw: []byte(emptyObject),
			words: "emitters: configure: nil registry"},
		{name: "an unknown key", registry: registry, key: "kotlin", raw: []byte(emptyObject), unknown: true,
			words: `emitters: configure "kotlin": target is not registered`},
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
			bound, diags, err := tc.registry.Configure(tc.key, tc.raw)
			require.Error(t, err)
			assert.NotErrorIs(t, err, emitters.ErrContract)
			if tc.unknown {
				assert.ErrorIs(t, err, emitters.ErrUnknownTarget)
			} else {
				assert.NotErrorIs(t, err, emitters.ErrUnknownTarget)
			}
			assert.Equal(t, tc.words, err.Error())
			assert.Zero(t, bound)
			assert.Nil(t, diags)
		})
	}
}

// TestConfigure_WrapsTheTargetsError holds a configuration the target refuses
// to the target's own error, wrapped with the key so a caller need not add
// it, reachable through errors.Is and no breach. A refusal returning no
// generator, as a target refusing does, is no nil-generator breach, since the
// error is read first; a generator and findings returned beside the error are
// dropped.
func TestConfigure_WrapsTheTargetsError(t *testing.T) {
	t.Parallel()
	refusal := errors.New("stub refuses the configuration")
	tests := []struct {
		emitter stubEmitter
		name    string
	}{
		{name: "no generator and no findings", emitter: stubEmitter{target: "go", capabilities: stable, err: refusal}},
		{name: "a generator and a finding", emitter: stubEmitter{
			target: "go", capabilities: stable, err: refusal,
			generator: stubGenerator{configuration: firstVersion}, diagnostics: []ir.Diagnostic{finding("emitters/go/x")},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			registry := registryOf(t, tc.emitter)

			bound, diags, err := registry.Configure("go", []byte(emptyObject))

			require.ErrorIs(t, err, refusal)
			assert.Equal(t, "emitters: configure go: stub refuses the configuration", err.Error())
			assert.NotErrorIs(t, err, emitters.ErrContract)
			assert.Zero(t, bound)
			assert.Nil(t, diags)
		})
	}
}

// TestConfigure_RefusesABreach holds Configure to a breach, wrapping
// ErrContract and naming the key and the rule broken, with a zero Bound and
// no findings, for each way a target can break the contract while
// configuring: a panic, which the breach wraps; no generator; a finding
// outside its namespaces, failing irverify against no sources, saying nothing
// was written or outside the upgrade report; and a configuration below
// version 1 or not in the one canonical form. Each is at most
// maxBreachLength bytes, rows of the widest quotes included.
func TestConfigure_RefusesABreach(t *testing.T) {
	t.Parallel()
	longName := strings.Repeat("a", 1000)
	unprintableName := strings.Repeat(unprintable, 100)
	tests := []struct {
		emitter  stubEmitter
		name     string
		panicked string
		words    []string
	}{
		{name: "a panic in Configure", emitter: stubEmitter{target: "go", capabilities: stable, panicIn: "Configure"},
			panicked: "stub panics in Configure", words: []string{"Configure: ", "stub panics in Configure"}},
		{name: "a panic in Configuration",
			emitter:  stubEmitter{target: "go", capabilities: stable, generator: stubGenerator{panicIn: "Configuration"}},
			panicked: "stub panics in Configuration", words: []string{"Configuration: ", "stub panics in Configuration"}},
		{name: "a nil generator", emitter: stubEmitter{target: "go", capabilities: stable},
			words: []string{"Configure returned a nil generator and no error"}},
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
			words: []string{`diagnostic 1: code "openapi/x" is in neither emitters/go/ nor emitters/naming/`}},
		{name: "a code naming two segments",
			emitter: reporting(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/a/b" }),
			words:   []string{`diagnostic 1: code "emitters/go/a/b": segment "a/b" holds "/"`}},
		{name: "a code of the plan's namespace",
			emitter: reporting(func(diag *ir.Diagnostic) { diag.Code = "emitters/plan/x" }),
			words:   []string{`diagnostic 1: code "emitters/plan/x" is in neither emitters/go/ nor emitters/naming/`}},
		{name: "a severity the IR does not declare",
			emitter: reporting(func(diag *ir.Diagnostic) { diag.Severity = "fatal" }),
			words:   []string{"finding breaks ir/unknown-severity at findings[1].Severity"}},
		{name: "the zero provenance, naming source 0",
			emitter: reporting(func(diag *ir.Diagnostic) { diag.Provenance = ir.Provenance{} }),
			words:   []string{"finding breaks ir/provenance-source-out-of-range at findings[1].Provenance"}},
		{name: "a related entry at source 0",
			emitter: reporting(withRelated(func(related *ir.Related) { related.Provenance.Source = 0 })),
			words:   []string{"finding breaks ir/provenance-source-out-of-range at findings[1].Related[0].Provenance"}},
		{name: "a related entry with no role",
			emitter: reporting(withRelated(func(related *ir.Related) { related.Role = "" })),
			words:   []string{"finding breaks ir/unknown-related-role at findings[1].Related[0].Role"}},
		{name: "a message that is not UTF-8",
			emitter: reporting(func(diag *ir.Diagnostic) { diag.Message = "\xff" }),
			words:   []string{"finding breaks ir/invalid-utf8 at findings[1].Message"}},
		{name: "a code of a hundred unprintable runes",
			emitter: reporting(func(diag *ir.Diagnostic) { diag.Code = "emitters/go/" + unprintableName }),
			words:   []string{`diagnostic 1: code "emitters/go/\U0010fffd`, `segment "\U0010fffd`, `holds "\U0010fffd"`}},
		{name: "no-artifacts at warning",
			emitter: reporting(func(diag *ir.Diagnostic) {
				diag.Code, diag.Severity = "emitters/go/no-artifacts", ir.SeverityWarning
			}),
			words: []string{"diagnostic 1 is coded emitters/go/no-artifacts, but configuring writes nothing"}},
		{name: "a warning", emitter: reporting(func(diag *ir.Diagnostic) { diag.Severity = ir.SeverityWarning }),
			words: []string{"diagnostic 1 is warning, where the upgrade report is info"}},
		{name: "an error", emitter: reporting(func(diag *ir.Diagnostic) { diag.Severity = ir.SeverityError }),
			words: []string{"diagnostic 1 is error, where the upgrade report is info"}},
		{name: "an info relayed from naming", emitter: reporting(func(diag *ir.Diagnostic) { diag.Code = "emitters/naming/y" }),
			words: []string{`diagnostic 1 is coded "emitters/naming/y", outside emitters/go/, where the upgrade report is the target's own`}},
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

			bound, diags, err := registry.Configure("go", []byte(emptyObject))

			require.ErrorIs(t, err, emitters.ErrContract)
			assert.Contains(t, err.Error(), "emitters: configure go: ")
			assert.LessOrEqual(t, len(err.Error()), maxBreachLength, "the breach quotes the target's text unbounded")
			for _, word := range tc.words {
				assert.Contains(t, err.Error(), word)
			}
			if tc.panicked != "" {
				var panicErr *barrier.PanicError
				require.ErrorAs(t, err, &panicErr, "the breach does not wrap the panic")
				assert.Equal(t, tc.panicked, panicErr.Value())
			}
			assert.Zero(t, bound)
			assert.Nil(t, diags)
		})
	}
}

// targetAnswers is what a stub target answers while configuring, broken one
// duty at a time.
type targetAnswers struct {
	generator   stubGenerator
	findings    []ir.Diagnostic
	noGenerator bool
}

// emitter returns a stable target keyed go answering as answers say.
func (answers targetAnswers) emitter() stubEmitter {
	target := stubEmitter{target: "go", capabilities: stable, diagnostics: answers.findings}
	if !answers.noGenerator {
		target.generator = answers.generator
	}
	return target
}

// orderedBreach is one duty Configure holds a target to: how a target breaks
// it, and words its breach alone holds.
type orderedBreach struct {
	breaks func(*targetAnswers)
	name   string
	words  string
}

// breachesInOrder returns the duties Configure holds a configured target to,
// in the order docs/emitters/contract/emitter.md#the-checked-calls lists
// them: the generator, the findings by each of their checks, then the
// configuration.
func breachesInOrder() []orderedBreach {
	report := func(diag ir.Diagnostic) func(*targetAnswers) {
		return func(answers *targetAnswers) { answers.findings = append(answers.findings, diag) }
	}
	notUTF8, warning, noArtifacts := behind("a"), behind("b"), finding("emitters/go/no-artifacts")
	notUTF8.Message, warning.Severity = "\xff", ir.SeverityWarning
	return []orderedBreach{
		{name: "a nil generator", words: "Configure returned a nil generator",
			breaks: func(answers *targetAnswers) { answers.noGenerator = true }},
		{name: "a finding irverify refuses", words: "finding breaks ir/invalid-utf8", breaks: report(notUTF8)},
		{name: "a code outside the target's namespaces", words: "is in neither", breaks: report(finding("openapi/x"))},
		{name: "a no-artifacts finding", words: "configuring writes nothing", breaks: report(noArtifacts)},
		{name: "a finding outside the upgrade report", words: "the upgrade report is info", breaks: report(warning)},
		{name: "a panic in Configuration", words: "Configuration: panic",
			breaks: func(answers *targetAnswers) { answers.generator.panicIn = "Configuration" }},
		{name: "version 0", words: "configuration version 0 is below 1",
			breaks: func(answers *targetAnswers) { answers.generator.configuration.Version = 0 }},
		{name: "a canonical array", words: `canonical configuration "[1]" is not a JSON object`,
			breaks: func(answers *targetAnswers) { answers.generator.configuration.Canonical = "[1]" }},
	}
}

// TestConfigure_ReportsTheFirstBreachInOrder breaks each duty of
// breachesInOrder alone, then each two adjacent ones together, and holds the
// breach reported to the earlier, so which a target hears of follows the
// documented order and not how the checks happen to be written. A duty alone
// draws its own words, so a pair reporting the earlier's is no accident of a
// later duty tripping an earlier check.
func TestConfigure_ReportsTheFirstBreachInOrder(t *testing.T) {
	t.Parallel()
	breaches := breachesInOrder()
	type ordered struct {
		name, words, later string
		breaks             []func(*targetAnswers)
	}
	var tests []ordered
	for index, breach := range breaches {
		tests = append(tests, ordered{name: breach.name, words: breach.words, breaks: []func(*targetAnswers){breach.breaks}})
		if index+1 < len(breaches) {
			later := breaches[index+1]
			tests = append(tests, ordered{
				name: breach.name + " before " + later.name, words: breach.words, later: later.words,
				breaks: []func(*targetAnswers){breach.breaks, later.breaks},
			})
		}
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			answers := targetAnswers{generator: stubGenerator{configuration: firstVersion}, findings: []ir.Diagnostic{behind("package")}}
			for _, breaks := range tc.breaks {
				breaks(&answers)
			}

			_, _, err := registryOf(t, answers.emitter()).Configure("go", []byte(emptyObject))

			require.ErrorIs(t, err, emitters.ErrContract)
			assert.Contains(t, err.Error(), tc.words)
			if tc.later != "" {
				assert.NotContains(t, err.Error(), tc.later, "the later breach was reported")
			}
		})
	}
}

// TestConfigure_AdmitsWhatTheContractAllows configures a target reporting the
// upgrade report, info findings under its own code naming no source and no
// node, with configurations already in the canonical form, an integer past
// float64's precision among them, since a configuration's integers are kept
// as written. Each is bound, and the findings returned as the target said
// them, in the order said. No row carries a related entry: irverify refuses
// one naming neither a source nor a node (ir/empty-related), and configuring
// admits neither.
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
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			registry := registryOf(t, configuring(tc.configuration, tc.diagnostics...))

			bound, diags, err := registry.Configure("go", []byte(emptyObject))

			require.NoError(t, err)
			assert.Empty(t, cmp.Diff(tc.diagnostics, diags))
			key, configuration := emitters.BoundParts(bound)
			assert.Equal(t, emitters.TargetKey("go"), key)
			assert.Equal(t, tc.configuration, configuration)
		})
	}
}

// TestConfigure_ReturnsCopies holds the findings Configure returns apart from
// the target's: a target changing what it returned once Configure has
// returned changes nothing the caller holds, and each finding comes back in
// the order said. No finding Configure admits carries a related entry, so
// Bound.Generate's tests hold the copy of one.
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
