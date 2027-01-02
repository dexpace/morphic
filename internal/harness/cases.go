// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/panicguard"
)

// maxCases bounds a product: CaseCount refuses one of more cases, so an index
// fits an int and a run over every case ends.
const maxCases = 1 << 24

// shardAxes is how many leading axes a shard shares (CheckCases): a case and
// every neighbour an oracle compares it with differ past them alone.
const shardAxes = 2

// Cases is one format's product of schema cases.
type Cases interface {
	// Axes names each axis and its values. An index counts the last axis fastest.
	Axes() []Axis
	// Write returns the document at one value index per axis, and false where the
	// combination writes nothing: a keyword its version lacks, a value its target does not take.
	Write(at []int) (CaseDocument, bool)
}

// Axis is one dimension of a product: its name and its values, in order.
type Axis struct {
	Name   string
	Values []Value
}

// Value is one value of an axis. CoreProjection is empty for a value the gate
// runs, and otherwise names the core value of the same axis a finding at it is
// baselined under.
type Value struct{ Name, CoreProjection string }

// CaseDocument is what one case writes, and what the case oracles hold it to:
// the neighbours two compare it with, each named by its value index per axis,
// and its instances.
type CaseDocument struct {
	// Options are the compiler options the case needs.
	Options map[string]string
	// Equivalence is the partner case this one must equal up to decorators
	// (spelling).
	Equivalence *EquivalenceSpec
	// Reason says why not, required when Carried is false and Absent is set
	// (presence).
	Reason string
	// Sources are the root first, and the rest what its references name.
	Sources []compilers.Source
	// Absent is the case leaving the construct out (presence).
	Absent []int
	// Other is the case writing the construct's other value, nil for a
	// control (presence).
	Other []int
	// Instances are each default the document writes (instances).
	Instances []Instance
	// Carried is false for a construct the format never carries (presence).
	Carried bool
	// RelocateAbsent is true where the case at Absent is written in another
	// spelling than this one, whose coordinates Equivalence.Relocate maps this
	// case's into: the presence oracle then compares the documents relocated,
	// as the spelling oracle compares a spelling with its partner (presence).
	RelocateAbsent bool
	// Replaces is true where the construct replaces a member the case's target
	// writes, so the case at Absent still writes the keyword and is no case
	// without it: the construct is held to Other alone (presence).
	Replaces bool
}

// EquivalenceSpec describes the partner case a spelling must equal, and what
// reconciles the two.
type EquivalenceSpec struct {
	// To is the partner case.
	To []int
	// Rule is "docs/compilers/openapi.md#<key>", the rule making the spellings
	// an equivalence.
	Rule string
	// Relocate maps a string naming a place in this spelling to its name in
	// the partner's coordinates.
	Relocate func(string) string
	// ExpectedDiagnostics are the reports this spelling draws and its partner
	// does not.
	ExpectedDiagnostics []ExpectedDiagnostic
	// ReplacedDiagnostics are the reports the partner draws where this
	// spelling draws one of ExpectedDiagnostics in their place.
	ReplacedDiagnostics []ExpectedDiagnostic
	// Parts are, for a case writing two keywords in one unit, the cases writing
	// each alone, the rest alike: what this spelling finds is new only where it
	// differs at a place neither part differs at in the same run (Unexplained).
	Parts [][]int
}

// ExpectedDiagnostic is one diagnostic a spelling expects to draw or replace.
type ExpectedDiagnostic struct {
	Severity ir.Severity
	Code     string
	Pointer  jsontext.Pointer
}

// Instance is one default a document writes: the ID of the node carrying it,
// whether the test suite holds it valid, and its name there.
type Instance struct {
	Node  string
	Valid bool
	Name  string
}

// CaseCount returns how many cases cases' product holds, the product of its
// axes' lengths. It refuses a product of no axis or of more than maxCases
// cases, an axis with no value, two axes or two values of one axis of one name,
// a name the baseline or a case name cannot hold, and a CoreProjection naming
// no core value of its axis.
func CaseCount(cases Cases) (int, error) {
	_, n, err := product(cases)
	return n, err
}

// product returns cases' axes and how many cases they make, reading them once.
func product(cases Cases) ([]Axis, int, error) {
	if cases == nil {
		return nil, 0, errors.New("harness: no cases")
	}
	axes := cases.Axes()
	n, err := countCases(axes)
	return axes, n, err
}

// countCases is CaseCount over axes.
func countCases(axes []Axis) (int, error) {
	if len(axes) == 0 {
		return 0, errors.New("harness: a product of no axis")
	}
	n := 1
	seen := make(map[string]bool, len(axes))
	for _, a := range axes {
		if seen[a.Name] {
			return 0, fmt.Errorf("harness: two axes named %q", a.Name)
		}
		seen[a.Name] = true
		if err := checkAxis(a); err != nil {
			return 0, err
		}
		if len(a.Values) > maxCases/n {
			return 0, fmt.Errorf("harness: axis %q takes the product past %d cases", a.Name, maxCases)
		}
		n *= len(a.Values)
	}
	return n, nil
}

// checkAxis refuses an axis CaseCount refuses for itself.
func checkAxis(a Axis) error {
	if err := checkName("an axis", a.Name); err != nil {
		return err
	}
	if len(a.Values) == 0 {
		return fmt.Errorf("harness: axis %q has no value", a.Name)
	}
	core := make(map[string]bool, len(a.Values))
	for _, value := range a.Values {
		if err := checkName("a value of axis "+a.Name, value.Name); err != nil {
			return err
		}
		if _, dup := core[value.Name]; dup {
			return fmt.Errorf("harness: axis %q has two values named %q", a.Name, value.Name)
		}
		core[value.Name] = value.CoreProjection == ""
	}
	for _, value := range a.Values {
		if value.CoreProjection != "" && !core[value.CoreProjection] {
			return fmt.Errorf("harness: value %q of axis %q has core projection %q, no core value of it", value.Name, a.Name, value.CoreProjection)
		}
	}
	return nil
}

// checkName refuses a name a case name cannot hold: empty, or holding the "/"
// that joins a case's value names, or a tab or a line break, which a baseline
// line cannot hold. what says whose name it is.
func checkName(what, name string) error {
	if name == "" {
		return fmt.Errorf("harness: %s has no name", what)
	}
	if strings.ContainsAny(name, "/\t\n\r") {
		return fmt.Errorf("harness: %s is named %q, holding a slash, a tab or a line break", what, name)
	}
	return nil
}

// coordinates returns the value index per axis of the case at index i, the
// last axis counting fastest.
func coordinates(axes []Axis, i int) []int {
	at := make([]int, len(axes))
	for k := len(axes) - 1; k >= 0; k-- {
		at[k] = i % len(axes[k].Values)
		i /= len(axes[k].Values)
	}
	return at
}

// indexOf returns the index of the case at, coordinates' inverse.
func indexOf(axes []Axis, at []int) int {
	i := 0
	for k, a := range axes {
		i = i*len(a.Values) + at[k]
	}
	return i
}

// inProduct reports whether at names a case of axes: one index per axis, each
// within its axis.
func inProduct(axes []Axis, at []int) bool {
	if len(at) != len(axes) {
		return false
	}
	for k, a := range axes {
		if at[k] < 0 || at[k] >= len(a.Values) {
			return false
		}
	}
	return true
}

// caseName returns the name of the case at: its value names joined by "/".
func caseName(axes []Axis, at []int) string {
	names := make([]string, len(axes))
	for k, a := range axes {
		names[k] = a.Values[at[k]].Name
	}
	return strings.Join(names, "/")
}

// project returns at with each value replaced by the core value its
// CoreProjection names, the case a finding at at is baselined under.
func project(axes []Axis, at []int) []int {
	core := slices.Clone(at)
	for k, a := range axes {
		coreProjection := a.Values[at[k]].CoreProjection
		if coreProjection == "" {
			continue
		}
		core[k] = slices.IndexFunc(a.Values, func(value Value) bool { return value.Name == coreProjection })
	}
	return core
}

// Core returns the pick admitting the cases the gate runs: those each of whose
// values has an empty CoreProjection. Of cases CaseCount refuses it admits
// nothing.
func Core(cases Cases) func(at []int) bool {
	axes, _, err := product(cases)
	if err != nil {
		return func([]int) bool { return false }
	}
	return func(at []int) bool {
		if !inProduct(axes, at) {
			return false
		}
		for k, a := range axes {
			if a.Values[at[k]].CoreProjection != "" {
				return false
			}
		}
		return true
	}
}

// Each returns every case of cases, its index and its value index per axis, in
// index order, reading cases' axes once: a walk of the product calls Axes once,
// where a Coordinates per index would rebuild them each time.
func Each(cases Cases) (iter.Seq2[int, []int], error) {
	axes, n, err := product(cases)
	if err != nil {
		return nil, err
	}
	return func(yield func(int, []int) bool) {
		for i := range n {
			if !yield(i, coordinates(axes, i)) {
				return
			}
		}
	}, nil
}

// Coordinates returns the value index per axis of cases' case at index i. It
// reads cases' axes, so a walk of every case takes Each.
func Coordinates(cases Cases, i int) ([]int, error) {
	axes, n, err := product(cases)
	if err != nil {
		return nil, err
	}
	if i < 0 || i >= n {
		return nil, fmt.Errorf("harness: case %d is outside the %d cases", i, n)
	}
	return coordinates(axes, i), nil
}

// CheckCase writes cases' case at and applies every case oracle to it, as
// CheckCases does, and returns false, with the case's name alone, where the
// case writes nothing. A caller mistake (nil ctx, cases CaseCount refuses, at
// outside the product) is OutcomeError with a harness-prefixed Detail.
func CheckCase(ctx context.Context, cases Cases, at []int) (Result, bool) {
	axes, _, err := product(cases)
	if err != nil {
		return faulted("", err.Error()), true
	}
	if !inProduct(axes, at) {
		return faulted("", fmt.Sprintf("harness: case %v is outside the product", at)), true
	}
	if ctx == nil {
		return faulted(caseName(axes, at), "harness: nil context"), true
	}
	return newShard(cases, axes, at).check(ctx, at)
}

// faulted is the Result of a case a fault ended, which detail says: every case
// oracle is skipped as not reached.
func faulted(name, detail string) Result {
	res := buildResult(name, CaseOracles(), nil, notReached)
	res.Outcome, res.Detail = OutcomeError, detail
	return res
}

// CheckCases applies every case oracle to each of cases' cases, in index order,
// whose value indices pick admits and which Write writes: a Result each, its
// Spec the case's name. A document an oracle compiles is kept for the shard of
// cases sharing the case's first two values, so a neighbour compiled once
// serves every case comparing with it, and memory holds one shard's.
func CheckCases(ctx context.Context, cases Cases, pick func(at []int) bool) ([]Result, error) {
	if ctx == nil {
		return nil, errors.New("harness: nil context")
	}
	if pick == nil {
		return nil, errors.New("harness: no pick")
	}
	axes, n, err := product(cases)
	if err != nil {
		return nil, err
	}
	var results []Result
	var caseShard *shard
	for i := range n {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("harness: case %d: %w", i, err)
		}
		at := coordinates(axes, i)
		if !pick(slices.Clone(at)) {
			continue
		}
		if caseShard == nil || !caseShard.holds(at) {
			caseShard = newShard(cases, axes, at)
		}
		if result, ok := caseShard.check(ctx, at); ok {
			results = append(results, result)
		}
	}
	return results, nil
}

// caseChecks holds the case oracles CheckCase applies, in CaseOracles' order,
// each answering for the case at, which writes doc, and compiling through
// caseShard what it compares. A case oracle with no entry is skipped as idle.
var caseChecks = []func(ctx context.Context, caseShard *shard, at []int, doc CaseDocument) OracleResult{
	spelled,
	present,
	admitted,
}

// shard is the run of cases sharing their first shardAxes values, and what
// each compiled to in it, by index.
type shard struct {
	cases Cases
	axes  []Axis
	key   []int
	kept  map[int]compilation
}

// compilation is what a case's document compiled to.
type compilation struct {
	doc   *ir.Document
	diags []ir.Diagnostic
	err   error
}

// uncompiled reports whether c is a refusal and not what its case says: the
// compile drew an error diagnostic, or returned no document.
func (c compilation) uncompiled() bool {
	_, hasErr := ir.FirstError(c.diags)
	return hasErr || c.doc == nil
}

// newShard returns the empty shard holding the case at.
func newShard(cases Cases, axes []Axis, at []int) *shard {
	return &shard{cases: cases, axes: axes, key: slices.Clone(at[:min(shardAxes, len(at))]), kept: map[int]compilation{}}
}

// holds reports whether the case at belongs to s.
func (s *shard) holds(at []int) bool { return slices.Equal(s.key, at[:len(s.key)]) }

// compile returns what the case at compiles to, compiling it on the first call
// for that case, and false where the case writes nothing. A case outside the
// product compiles to an error.
func (s *shard) compile(ctx context.Context, at []int) (compilation, bool) {
	if !inProduct(s.axes, at) {
		return compilation{err: fmt.Errorf("harness: case %v is outside the product", at)}, true
	}
	i := indexOf(s.axes, at)
	if got, ok := s.kept[i]; ok {
		return got, true
	}
	doc, ok := s.cases.Write(slices.Clone(at))
	if !ok {
		return compilation{}, false
	}
	var got compilation
	got.doc, got.diags, got.err = compileSources(ctx, doc.Sources, doc.Options, defaultPasses())
	s.kept[i] = got
	return got, true
}

// check writes the case at and runs every case oracle on it, behind
// panicguard.Catch as Check is, and returns false, with the case's name alone,
// where the case writes nothing. A panic is OutcomePanic, and the oracles not
// yet run are skipped as not reached.
func (s *shard) check(ctx context.Context, at []int) (Result, bool) {
	name := caseName(s.axes, at)
	written := true
	var oracleResults []OracleResult
	var parts []string
	err := panicguard.Catch(func() {
		var doc CaseDocument
		if doc, written = s.cases.Write(slices.Clone(at)); !written {
			return
		}
		parts = s.partNames(at, doc.Equivalence)
		for _, runCheck := range caseChecks {
			oracleResults = append(oracleResults, runCheck(ctx, s, at, doc))
		}
	})
	if !written {
		return Result{Spec: name}, false
	}

	missing := idle
	if err != nil {
		missing = notReached
	}
	res := buildResult(name, CaseOracles(), oracleResults, missing)
	if err != nil {
		res.Outcome, res.Detail = OutcomePanic, panicDetail(err)
	}
	res.CoreProjection = caseName(s.axes, project(s.axes, at))
	res.Parts = parts
	return res, true
}

// partNames returns the names of the parts eq names (EquivalenceSpec.Parts),
// none for no partner. A part outside the product, or the case at itself, is
// the product's mistake, and a panic.
func (s *shard) partNames(at []int, eq *EquivalenceSpec) []string {
	if eq == nil {
		return nil
	}
	names := make([]string, 0, len(eq.Parts))
	for _, part := range eq.Parts {
		if !inProduct(s.axes, part) || slices.Equal(part, at) {
			panic(fmt.Sprintf("harness: case %v names the part %v, outside the product or itself", at, part))
		}
		names = append(names, caseName(s.axes, part))
	}
	return names
}
