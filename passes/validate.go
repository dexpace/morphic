// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

import (
	"context"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

var _ Pass = Validator{}

// ValidateName is the stable name of the [Validator] pass.
const ValidateName = "validate"

// Validator is [Validate] as a [Pass]. It is an analysis, so Run hands back the
// document it was given, and it holds no state, so it is safe for
// concurrent use.
type Validator struct{}

// Name returns [ValidateName].
func (Validator) Name() string { return ValidateName }

// Run returns doc unchanged, with what [Validate] reports about it, or with
// nothing once ctx is done.
func (Validator) Run(ctx context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	diags, err := Validate(ctx, doc)
	if err != nil {
		return doc, nil
	}
	return doc, diags
}

// Validate checks a Document's referential integrity and the well-formedness
// rules the IR states, and returns the diagnostics it finds, most-structural
// first, or ctx's error alone once ctx is done. It is pure: it never mutates doc
// and holds no package-level state. An empty result means the document is
// consistent for every rule this pass enforces.
//
// Purity makes concurrent calls safe, including several over one document — but
// Validate takes no lock, so nothing may be mutating that document meanwhile.
// An engine run that compiles satisfies this by validating a document no other
// run can reach; RunDocument leaves it to its caller.
func Validate(ctx context.Context, doc *ir.Document) ([]ir.Diagnostic, error) {
	return validate(ctx, doc, ir.WalkDocumentContext)
}

// walkFunc is how validate walks the document: ir.WalkDocumentContext, unless a
// test is counting the walks or cutting one short.
type walkFunc func(ctx context.Context, root any, path string, visitors ...ir.Visitor) (bool, error)

// validate is Validate walking the document with walk.
func validate(ctx context.Context, doc *ir.Document, walk walkFunc) ([]ir.Diagnostic, error) {
	if doc == nil {
		return nil, nil
	}
	doc, refused := withoutEmptyKeys(doc)
	// One walk reads what the reference, PropertyID and parameter checks need,
	// and asks ctx as it goes. checkParams leaves to the dangling check exactly
	// what it reports.
	read, err := walkDocument(ctx, doc, walk)
	if err != nil {
		return nil, err
	}
	// One index for the run: a discriminator's routes and tag, and a part's
	// encoding key, are walked while that is cheap and answered from the document
	// indexed once after that (#850).
	facts := irfacts.New(doc)
	diags := append(make([]ir.Diagnostic, 0, 8), refused...)
	for _, family := range families(ctx, doc, read, facts) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		found, err := family()
		if err != nil {
			return nil, err
		}
		diags = append(diags, found...)
	}
	// The last family may have been cut short too.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return diags, nil
}

// withoutEmptyKeys returns doc, or, where a registry files a node under the
// empty key, an edit of it filing nothing there, with what the edit refused,
// which names a bug here. The empty key is no node's ID, so the entry is
// irverify's to report (ir/empty-<noun>-id), and read here an empty reference,
// which names nothing, would resolve to it.
func withoutEmptyKeys(doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	_, types := doc.Types[""]
	_, channels := doc.Channels[""]
	_, messages := doc.Messages[""]
	_, auth := doc.Auth[""]
	_, servers := doc.Servers[""]
	if !types && !channels && !messages && !auth && !servers {
		return doc, nil
	}
	edit := ir.NewEditor(doc)
	if types {
		edit.RemoveType("")
	}
	if channels {
		edit.RemoveChannel("")
	}
	if messages {
		edit.RemoveMessage("")
	}
	if auth {
		edit.RemoveAuthScheme("")
	}
	if servers {
		edit.RemoveServer("")
	}
	return edit.Finish()
}

// families returns validate's rule families over doc and what its walk read,
// in the order they report. Validate asks its context between families and
// inside discriminator, enum-member and value-admission walks, so cancellation
// stops promptly.
//
// A family allocates only for a diagnostic, bar what wireShapeCache keeps per
// type read and a list or an object the value admission reader judges (#2598).
// It sorts and keys collections in a list and a map kept for the run, so a
// sound scalar costs only a step those or a log grow by. Its index, facts,
// allocates per index built, not per type (GitHub #1150).
func families(ctx context.Context, doc *ir.Document, read walked, facts *irfacts.Index) []func() ([]ir.Diagnostic, error) {
	// Sorted once for the run, and written by no family.
	live := liveTypeIDs(doc)
	chains := newAliasChains(doc)
	admission := newValueAdmission(doc.Types.Lookup, chains.index, read.patterns)
	wireShapes := &wireShapeCache{chains: chains}
	// A family that ranges a map sorts its keys first. A new family takes a row of
	// twoFindings in validate_determinism_test.go, which holds it to one order.
	return []func() ([]ir.Diagnostic, error){
		func() ([]ir.Diagnostic, error) { return checkNilTypes(doc), nil },
		func() ([]ir.Diagnostic, error) { return checkDanglingRefs(read.refs, read.truncated), nil },
		func() ([]ir.Diagnostic, error) { return checkEmptyRefs(read.empty), nil },
		func() ([]ir.Diagnostic, error) { return checkGroupWalkTruncated(facts, read.truncated), nil },
		func() ([]ir.Diagnostic, error) { return checkResponseIndices(doc), nil },
		func() ([]ir.Diagnostic, error) { return checkEncodingKeys(doc, facts, chains), nil },
		func() ([]ir.Diagnostic, error) { return checkCatchAllEncodingKeys(doc, chains), nil },
		func() ([]ir.Diagnostic, error) { return checkPayloadRequired(doc), nil },
		func() ([]ir.Diagnostic, error) {
			return checkPropertyIDRefs(read.properties, read.refs, read.truncated), nil
		},
		func() ([]ir.Diagnostic, error) { return checkDiscriminators(ctx, doc, live, facts, chains, admission) },
		func() ([]ir.Diagnostic, error) { return checkRepeatedVariants(doc, live), nil },
		func() ([]ir.Diagnostic, error) { return checkDuplicateWireNames(doc, live), nil },
		func() ([]ir.Diagnostic, error) { return checkAmbiguousAliases(doc, live), nil },
		func() ([]ir.Diagnostic, error) { return checkDuplicateMemberIDs(doc, live), nil },
		func() ([]ir.Diagnostic, error) { return checkParams(doc, read.refs), nil },
		func() ([]ir.Diagnostic, error) { return checkIdempotency(doc), nil },
		func() ([]ir.Diagnostic, error) { return checkMessageBindings(doc), nil },
		func() ([]ir.Diagnostic, error) { return checkOneWay(doc), nil },
		func() ([]ir.Diagnostic, error) { return checkDefaultResponses(doc), nil },
		func() ([]ir.Diagnostic, error) { return checkArgsOutsideGraphQL(doc, live), nil },
		func() ([]ir.Diagnostic, error) { return checkBounds(doc, chains, live), nil },
		func() ([]ir.Diagnostic, error) { return checkMembersOutsideBounds(ctx, doc, chains, admission, live) },
		func() ([]ir.Diagnostic, error) { return checkValues(ctx, doc, chains, admission, wireShapes, live) },
		func() ([]ir.Diagnostic, error) { return checkCompositionCyclesAndInfiniteTypes(doc, chains, live), nil },
	}
}

// walked is what one walk of a document reads for the checks that need it: the
// references that may dangle with the identities they resolve against, its
// PropIDs, the references it holds empty, its declared regex patterns, and
// whether the walk was cut short.
type walked struct {
	refs       *ir.IDReferences
	properties *propertyIDSites
	empty      *ir.EmptyReferences
	patterns   []string
	truncated  bool
}

// walkDocument reads doc in one walk, taken with walk under ctx, and returns
// ctx's error alone if the walk stopped at it.
func walkDocument(ctx context.Context, doc *ir.Document, walk walkFunc) (walked, error) {
	refs := ir.NewIDReferences(doc)
	state := walked{refs: refs, properties: &propertyIDSites{refs: refs}, empty: &ir.EmptyReferences{}}
	truncated, err := walk(ctx, doc, ir.DocumentPath, state.refs, state.properties, state.empty)
	if err != nil {
		return walked{}, err
	}
	state.patterns = state.properties.patterns
	state.truncated = truncated
	return state, nil
}
