// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/internal/testspec"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/passes"
)

// lowering is an idempotent transform: it lowercases the document's name, so
// its first run changes the document and its second changes nothing.
type lowering struct{}

func (lowering) Name() string { return "lowering" }

func (lowering) Run(_ context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	own := *doc
	own.Name = strings.ToLower(own.Name)
	return &own, nil
}

// marking is a transform that is not idempotent: it appends a mark to the
// document's name on every run.
type marking struct{}

func (marking) Name() string { return "marking" }

func (marking) Run(_ context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	own := *doc
	own.Name += "!"
	return &own, nil
}

// stamping is a transform that breaks its contract on every run: it appends a
// mark to the service of the document it is handed, which every copy of that
// document shares, and returns that document.
type stamping struct{}

func (stamping) Name() string { return "stamping" }

func (stamping) Run(_ context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	doc.Services[0].Version += "!"
	return doc, nil
}

// faulting is a transform that marks the document it returns, and does what
// first says on its first run, and rerun says over a document it marked. A
// nil fault behaves.
type faulting struct {
	first, rerun func(own *ir.Document) *ir.Document
}

func (faulting) Name() string { return "faulting" }

func (f faulting) Run(_ context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	own := *doc
	fault := f.first
	if own.Version == "seen" {
		fault = f.rerun
	}
	own.Version = "seen"
	if fault == nil {
		return &own, nil
	}
	return fault(&own), nil
}

// noting is an idempotent transform that reports only over its own output, as
// a filter whose pattern matched on the first run and matches nothing on the
// second would.
type noting struct{}

func (noting) Name() string { return "noting" }

func (noting) Run(_ context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	if doc.Version == "seen" {
		return doc, []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityWarning, "stub/nothing-left", "matched nothing",
			ir.Provenance{Source: ir.NoSource})}
	}
	own := *doc
	own.Version = "seen"
	return &own, nil
}

// tallying is a transform whose document turns on the findings it is handed:
// it stamps how many there are, and reports one. Over the document a run of it
// returned, which carries that finding, it stamps another count.
type tallying struct{}

func (tallying) Name() string { return "tallying" }

func (tallying) Run(_ context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	own := *doc
	own.Version = strconv.Itoa(len(doc.Diagnostics))
	return &own, []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityWarning, "stub/tallied", "tallied",
		ir.Provenance{Source: ir.NoSource})}
}

// flagging is an idempotent transform that flags the document it is handed,
// as a pass marking what a later one acts on would.
type flagging struct{}

func (flagging) Name() string { return "flagging" }

func (flagging) Run(_ context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	own := *doc
	own.Version = "flagged"
	return &own, nil
}

// dropping is an idempotent transform acting on what flagging returns: it
// renames a flagged document, as a filter dropping what another pass flagged
// would, and leaves any other as it is. Over a flagged document it does what
// fault says, when set.
type dropping struct {
	fault func(own *ir.Document) *ir.Document
}

func (dropping) Name() string { return "dropping" }

func (d dropping) Run(_ context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	if doc.Version != "flagged" {
		return doc, nil
	}
	own := *doc
	own.Name = "dropped"
	if d.fault != nil {
		return d.fault(&own), nil
	}
	return &own, nil
}

// counting is a pass that is not a function of its input: it numbers the
// documents it returns, so two runs over one spec differ.
type counting struct{ n *atomic.Int32 }

func (counting) Name() string { return "counting" }

func (c counting) Run(_ context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	own := *doc
	own.Version = strconv.Itoa(int(c.n.Add(1)))
	return &own, nil
}

// unencodable returns doc's copy with an Unmodeled entry the encoder refuses.
func unencodable(own *ir.Document) *ir.Document {
	own.Unmodeled = ir.Unmodeled{"openapi:x": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue("{invalid")}}
	return own
}

// TestCheck_IdempotenceOutcome pins what the oracle asks of a sweep's passes:
// the default passes, an idempotent transform, one reporting only over its own
// output and transforms in an order that settles are OK; a transform that
// changes its own output is non-idempotent, named, with what its second run
// changed, and so is one whose document turns on the findings a run of it
// wrote, and one acting on what a later transform returns, though each of the
// two is idempotent alone.
func TestCheck_IdempotenceOutcome(t *testing.T) {
	for _, tc := range []struct {
		name   string
		passes []passes.Pass
		want   Outcome
		detail []string
	}{
		{"the default passes", engine.Passes(), OutcomeOK, nil},
		{"an idempotent transform", []passes.Pass{lowering{}}, OutcomeOK, nil},
		{"an idempotent transform reporting only over its own output", []passes.Pass{noting{}}, OutcomeOK, nil},
		{"transforms in an order that settles", []passes.Pass{flagging{}, dropping{}}, OutcomeOK, nil},
		{"a transform changing its own output", []passes.Pass{lowering{}, marking{}}, OutcomeNonIdempotent,
			[]string{`pass "marking" changes its own output`, `"name": "tiny!"`, `"name": "tiny!!"`}},
		{"a transform turning on the findings it is handed", []passes.Pass{tallying{}}, OutcomeNonIdempotent,
			[]string{`pass "tallying" changes its own output`, `"version": "0"`, `"version": "1"`}},
		{"a transform acting on what a later one returns", []passes.Pass{dropping{}, flagging{}}, OutcomeNonIdempotent,
			[]string{`pass "dropping" changes the run's result (-run +rerun)`, `"name": "Tiny"`, `"name": "dropped"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withPasses(t, tc.passes...)

			result := Check(context.Background(), "spec.yaml", []byte(testspec.OpenAPI31Ping))

			assert.Equal(t, tc.want, result.Outcome, result.Detail)
			for _, want := range tc.detail {
				assert.Contains(t, result.Detail, want)
			}
		})
	}
}

// TestCheck_APassWritingIntoItsInputIsAContractError pins that the sweep's
// verified run refuses a pass that writes into the document it is handed, on
// its first run, before any oracle compares what it returned.
func TestCheck_APassWritingIntoItsInputIsAContractError(t *testing.T) {
	withPasses(t, stamping{})

	result := Check(context.Background(), "spec.yaml", []byte(testspec.OpenAPI31Ping))

	assert.Equal(t, OutcomeError, result.Outcome, result.Detail)
	assert.Contains(t, result.Detail, `run pass "stamping": changed the document it was handed`)
}

// TestCheck_ANondeterministicPassIsNotReadAsNonIdempotent pins the oracle's
// place after determinism: a pass that numbers its outputs also changes its
// own output, and is reported as what it is first.
func TestCheck_ANondeterministicPassIsNotReadAsNonIdempotent(t *testing.T) {
	withPasses(t, counting{n: new(atomic.Int32)})

	result := Check(context.Background(), "spec.yaml", []byte(testspec.OpenAPI31Ping))

	assert.Equal(t, OutcomeNondeterministic, result.Outcome, result.Detail)
}

// TestIdempotent_Faults pins each way the oracle stops short of a comparison,
// naming the pass and the run that failed: a pass the engine refuses to
// build, and one the verified run refuses on its first run or over its own
// output, for returning no document, one that does not encode, or writing
// into the one it is handed. Each stops before the run's result is read, so
// none is handed one.
func TestIdempotent_Faults(t *testing.T) {
	noDocument := func(*ir.Document) *ir.Document { return nil }
	stampsItsInput := func(own *ir.Document) *ir.Document {
		own.Services[0].Version += "!" // the copy shares the input's services
		return own
	}
	for _, tc := range []struct {
		name   string
		passes []passes.Pass
		want   string
	}{
		{"a nil pass", []passes.Pass{nil}, "harness: engine: pass 0 is nil"},
		{"no document on the first run", []passes.Pass{faulting{first: noDocument}},
			`pass "faulting": engine: run pass "faulting": returned no document`},
		{"no document over its own output", []passes.Pass{faulting{rerun: noDocument}},
			`pass "faulting" over its own output: engine: run pass "faulting": returned no document`},
		{"an output that does not encode", []passes.Pass{faulting{first: unencodable}},
			`pass "faulting": engine: verify pass "faulting": the document breaks 2 invariants: ir/invalid-raw-value at "document.Unmodeled[openapi:x]"; engine/json-marshal-failed at "document"`},
		{"a rerun output that does not encode", []passes.Pass{faulting{rerun: unencodable}},
			`pass "faulting" over its own output: engine: verify pass "faulting": the document breaks 2 invariants: ir/invalid-raw-value at "document.Unmodeled[openapi:x]"; engine/json-marshal-failed at "document"`},
		{"a rerun writing into the document it is handed", []passes.Pass{faulting{rerun: stampsItsInput}},
			`pass "faulting" over its own output: engine: run pass "faulting": changed the document it was handed`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withPasses(t, tc.passes...)

			detail, ok := idempotent(context.Background(), "spec.yaml", []byte(testspec.OpenAPI31Ping), nil)

			assert.False(t, ok)
			assert.Contains(t, detail, tc.want)
		})
	}
}

// TestCheck_APassOverTheRunsResultThatFails pins the oracle's runs over what
// the run of every pass returned: a pass the verified run refuses there,
// though it kept its contract over its own output, is named with that run.
func TestCheck_APassOverTheRunsResultThatFails(t *testing.T) {
	withPasses(t, dropping{fault: func(*ir.Document) *ir.Document { return nil }}, flagging{})

	result := Check(context.Background(), "spec.yaml", []byte(testspec.OpenAPI31Ping))

	assert.Equal(t, OutcomeNonIdempotent, result.Outcome, result.Detail)
	assert.Contains(t, result.Detail, `pass "dropping" over the run's result: engine: run pass "dropping": returned no document`)
}

// TestCheck_APassesPanicIsAPanicOutcome pins the first oracle for a pass,
// whose panic the engine recovers into an error: on its first run, and over
// its own output or over the run's result, runs only the idempotence oracle
// makes, each is still the panic outcome and not a finding of the oracle that
// ran it.
func TestCheck_APassesPanicIsAPanicOutcome(t *testing.T) {
	explode := func(*ir.Document) *ir.Document { panic("pass exploded") }
	for _, tc := range []struct {
		name   string
		passes []passes.Pass
	}{
		{"on its first run", []passes.Pass{faulting{first: explode}}},
		{"over its own output", []passes.Pass{faulting{rerun: explode}}},
		{"over the run's result", []passes.Pass{dropping{fault: explode}, flagging{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withPasses(t, tc.passes...)

			result := Check(context.Background(), "spec.yaml", []byte(testspec.OpenAPI31Ping))

			assert.Equal(t, OutcomePanic, result.Outcome, result.Detail)
			assert.Contains(t, result.Detail, "pass exploded")
		})
	}
}

// TestIdempotent_AnEncodingThatFails pins the oracle's own encoding of the
// documents it compares, which a verified run has encoded already, so only the
// seam can fail it: a run's document, named by its pass and run, and the run's
// result, here the one document named "result".
func TestIdempotent_AnEncodingThatFails(t *testing.T) {
	result := &ir.Document{IRVersion: ir.IRVersion, Name: "result", Types: ir.TypeRegistry{}}
	for _, tc := range []struct {
		name, failing, want string
	}{
		{"a run's document", "tiny", `pass "lowering": encode its output: encode boom`},
		{"the run's result", "result", "encode the run's result: encode boom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orig := reserializeJSON
			t.Cleanup(func() { reserializeJSON = orig })
			reserializeJSON = func(v any, opts ...json.Options) ([]byte, error) {
				if doc, ok := v.(*ir.Document); ok && doc.Name == tc.failing {
					return nil, errors.New("encode boom")
				}
				return json.Marshal(v, opts...)
			}
			withPasses(t, lowering{})

			detail, ok := idempotent(context.Background(), "spec.yaml", []byte(testspec.OpenAPI31Ping), result)

			assert.False(t, ok)
			assert.Equal(t, tc.want, detail)
		})
	}
}

// TestIdempotent_ACompileWithoutThePassesThatFails pins the oracle's own
// compile, which runs no pass: a fault or no document there is reported, not
// taken for a pass's.
func TestIdempotent_ACompileWithoutThePassesThatFails(t *testing.T) {
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		err  error
		want string
	}{
		{"a fault", nil, errors.New("boom"), "compile without the passes: boom"},
		{"no document", nil, nil, "compile without the passes produced no document"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			swapCompile(t, func(context.Context, string, []byte, []passes.Pass) (*ir.Document, []ir.Diagnostic, error) {
				return tc.doc, nil, tc.err
			})

			detail, ok := idempotent(context.Background(), "spec.yaml", nil, nil)

			assert.False(t, ok)
			assert.Equal(t, tc.want, detail)
		})
	}
}

// TestIdempotent_PassesSeeWhatTheOnesBeforeThemReturned pins the oracle's
// threading: each pass is run over what the run of the one before it
// returned, findings and all, so a pass that is idempotent only over its
// predecessor's output is held to that. The run's result, read last, carries
// both too.
func TestIdempotent_PassesSeeWhatTheOnesBeforeThemReturned(t *testing.T) {
	var seen []string
	withPasses(t, lowering{}, reporting{}, recording{seen: &seen})
	result, _, err := compile(context.Background(), "spec.yaml", []byte(testspec.OpenAPI31Ping), defaultPasses())
	require.NoError(t, err)
	seen = nil

	detail, ok := idempotent(context.Background(), "spec.yaml", []byte(testspec.OpenAPI31Ping), result)

	require.True(t, ok, detail)
	assert.Equal(t, []string{"tiny with 1 finding", "tiny with 1 finding", "tiny with 1 finding"}, seen,
		"both runs see the name lowering wrote and the finding reporting's run wrote, as the run's result does")
}

// recording records the name of each document it is handed, and how many
// findings that document carries.
type recording struct{ seen *[]string }

func (recording) Name() string { return "recording" }

func (r recording) Run(_ context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	*r.seen = append(*r.seen, fmt.Sprintf("%s with %d finding", doc.Name, len(doc.Diagnostics)))
	return doc, nil
}
