// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package load

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/dialect"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// objectKey identifies an object the table has judged: a mapping, read as a
// kind. A mapping a $ref reads as another kind is not the same object.
type objectKey struct {
	node *yaml.Node
	kind specrules.Kind
}

// judgment is what the table found in the source: its diagnostics, and the
// objects it read, so the validation of what a reference reaches skips them.
// checker is the table it judged against, built once a load, which judges
// what the references reach and gives each document's Schema Object rows.
// pending is each Schema Object it handed back unread, in a document that may
// name a dialect, which is judged under opts once the bindings say which
// dialect each is read in (judgeSchemas).
type judgment struct {
	checker specrules.Checker
	diags   []ir.Diagnostic
	seen    map[objectKey]bool
	// refused and accepted are what the check refused as the wrong type, and
	// accepted where another place may read it too (specrules.Options.OnValueValidated),
	// and referenced each mapping it read as a Reference Object, which maskInvalidNodes
	// reads.
	refused, accepted map[*yaml.Node]bool
	referenced        []*yaml.Node
	pending           []specrules.Pending
	version           string
	opts              specrules.Options
}

// declaredVersion returns the version the document at root writes under
// "openapi", or "" when it writes none as a scalar. It reads the tree as the
// document writes it rather than the model.
func declaredVersion(root *yaml.Node) string {
	for _, pair := range yamltree.Pairs(yamltree.DocumentRoot(root)) {
		if node := yamltree.Deref(pair.Val); pair.Key == "openapi" && node != nil && node.Kind == yaml.ScalarNode && node.Tag != "!!null" {
			return node.Value
		}
	}
	return ""
}

// declaredDialect returns the jsonSchemaDialect the OpenAPI document root
// declares, or "" for one declaring none, or no version, as a document no
// OpenAPI Object roots does not.
func declaredDialect(root *yaml.Node) string {
	if declaredVersion(root) == "" {
		return ""
	}
	for _, pair := range yamltree.Pairs(yamltree.DocumentRoot(root)) {
		if node := yamltree.Deref(pair.Val); pair.Key == "jsonSchemaDialect" && node != nil && node.Kind == yaml.ScalarNode && node.Tag != "!!null" {
			return node.Value
		}
	}
	return ""
}

// judgeSource holds the source to the table of the version it declares. root is
// the tree as the source writes it, an applied overlay's patch included, and
// tree places each finding at its node, naming where it was read when an alias
// or a merge key mounts that node there. within bounds what the check reads
// (see nodesAdmitted). A document that may name a dialect (namesDialect) has
// its Schema Objects handed back unread, since the dialect each is read in is
// known only once the bindings are read (judgeSchemas). It runs before
// readyForModel clears the anchors specrules.Options.OnValueValidated reads.
func judgeSource(ctx context.Context, root *yaml.Node, tree provenance.NodeLocator, within budget.Limit) judgment {
	rulesState := judgment{checker: specrules.NewChecker(), seen: map[objectKey]bool{}, version: declaredVersion(root),
		refused: map[*yaml.Node]bool{}, accepted: map[*yaml.Node]bool{}}
	rulesState.opts = specrules.Options{
		Budget: within,
		Locate: walkedFrom(root, tree.Node),
		OnObjectVisited: func(kind specrules.Kind, node *yaml.Node) {
			rulesState.seen[objectKey{node: yamltree.Deref(node), kind: kind}] = true
		},
		AnnotateReadPointer: true,
	}
	opts := rulesState.opts
	opts.OnValueValidated = rulesState.note
	opts.Referenced = func(_ specrules.Kind, node *yaml.Node) {
		rulesState.referenced = append(rulesState.referenced, node)
	}
	if namesDialect(ctx, root, rulesState.version) {
		opts.OnDeferredSchema = func(pending specrules.Pending) { rulesState.pending = append(rulesState.pending, pending) }
	}
	rulesState.diags = append(rulesState.checker.Check(ctx, root, rulesState.version, opts),
		specrules.CheckMappingSyntax(ctx, root, rulesState.version, formatOptions(opts))...)
	return rulesState
}

// note is specrules.Options.OnValueValidated for the source's checks: it records node as
// refused or accepted, for maskInvalidNodes.
func (j judgment) note(node *yaml.Node, refused bool) {
	if refused {
		j.refused[node] = true
		return
	}
	j.accepted[node] = true
}

// namesDialect reports whether a schema of the document at root, declaring
// version, may be read in another dialect than its minor's own: the document
// is 3.1 or 3.2 and writes jsonSchemaDialect, or a mapping of its tree writes
// the key `$schema`, in a schema or not, which is all a dialect root can name
// one by. It reads the tree, so it holds for a document whose model is not yet
// built, and a walk the tree's bound or ctx cuts short says it may.
func namesDialect(ctx context.Context, root *yaml.Node, version string) bool {
	if minor, ok := specrules.ParseMinor(version); !ok || minor == specrules.V30 {
		return false
	}
	if declaredDialect(root) != "" {
		return true
	}
	walk := yamltree.Walk{Nodes: maxTreeNodes, Visit: func(node *yaml.Node, _ int) yamltree.Step {
		if node.Kind == yaml.MappingNode && slices.ContainsFunc(yamltree.Pairs(node), func(pair yamltree.Pair) bool {
			return pair.Key == "$schema"
		}) {
			return yamltree.Stop
		}
		return yamltree.Descend
	}}.Run(ctx, root)
	return walk.Stopped || walk.Cut
}

// judgeSchemas returns rulesState with the findings about the Schema Objects
// the source's check handed back unread (judgeSource), each read with the rows
// of the dialect it is read in, which the bindings, once read, give (Dialects):
// those of a dialect root it is or is held by, else the source's. What it
// refuses and accepts is recorded for maskInvalidNodes as the first check's is. Its one
// caller asks it only where some Schema Object waits (loading.bindRefs).
func judgeSchemas(ctx context.Context, rulesState judgment, schemaDialectRows dialect.Table) judgment {
	opts := rulesState.opts
	opts.OnValueValidated = rulesState.note
	opts.DefaultSchemaRules = schemaDialectRows.RulesAt(reftable.DocumentPointer{Doc: reftable.Source})
	opts.SchemaRulesAtRoot = func(at jsontext.Pointer) (specrules.SchemaRules, bool) {
		return schemaDialectRows.RootAt(reftable.DocumentPointer{Doc: reftable.Source, Pointer: at})
	}
	rulesState.diags = append(rulesState.diags, rulesState.checker.CheckPending(ctx, rulesState.pending, rulesState.version, opts)...)
	rulesState.pending = nil
	return rulesState
}

// formatOptions returns opts for specrules.CheckMappingSyntax, which reads each node
// of a tree once: bounded by the size of a tree the load phase holds rather
// than by the work budget a check of its objects spends, so a tree the node
// budget admitted is read whole.
func formatOptions(opts specrules.Options) specrules.Options {
	opts.Budget, opts.OnObjectVisited = budget.AtMost(maxTreeNodes), nil
	return opts
}

// nodesAdmitted is how many nodes a document opts admits may hold with its
// aliases expanded: the node budget plus the alias budget, unbounded where
// either is. A check of the table reads no more objects than that, so a
// budget of it stops no check of an admitted document.
func nodesAdmitted(opts Options) budget.Limit {
	return opts.MaxSourceNodes.Add(opts.MaxAliasSurplus)
}

// walkedFrom returns the Locator for the pointers of the object written at
// node: each is walked from node to the node it names, which place places. A
// pointer that leads nowhere is placed at the last node it reached.
func walkedFrom(node *yaml.Node, place func(*yaml.Node) ir.Provenance) specrules.Locator {
	view := yamltree.New()
	root := yamltree.DocumentRoot(node)
	return func(pointer jsontext.Pointer) ir.Provenance {
		path, _ := view.DocumentPath(root, pointer)
		if len(path) == 0 {
			return place(nil)
		}
		return place(path[len(path)-1])
	}
}

// foreign marks the provenance a Locator gives a finding no document entry
// holds, until the finding is placed at the reference that reached it: it is
// no source index any list holds.
const foreign = -1

// reachedLocator returns the Locator for the object written at node, which a
// reference reaches. A finding about a node the source's tree holds is placed
// there, as the source's own are; any other is marked foreign, its position
// that of the node in the document it is in, which no entry lists.
func reachedLocator(tree provenance.NodeLocator, node *yaml.Node) specrules.Locator {
	elsewhere := provenance.NodeLocator{Doc: provenance.DocLocator{Source: foreign}}
	return walkedFrom(node, func(node *yaml.Node) ir.Provenance {
		if treeHolds(tree, node) {
			return tree.Node(node)
		}
		return elsewhere.Node(node)
	})
}

// holds reports whether diagnostic is placed in a document, rather than marked
// foreign.
func holds(diagnostic ir.Diagnostic) bool { return diagnostic.Provenance.Source != foreign }

// placeAt puts a finding about an object a reference reaches where it is
// reported: one placed in a document stays there; one marked foreign, in a
// document no entry lists, goes to the reference, site, its message naming
// where in the document place it lies, as no Provenance can (GitHub #74).
func placeAt(diagnostic ir.Diagnostic, site ir.Provenance, place string) ir.Diagnostic {
	if holds(diagnostic) {
		return diagnostic
	}
	at := diagnostic.Provenance.Position
	diagnostic.Provenance = site
	diagnostic.Message = fmt.Sprintf("%s, at %d:%d of %s", diagnostic.Message, at.Line, at.Column, place)
	return diagnostic
}

// identity is what tells a finding from another about the same node however
// many references reach it: the finding as placed in its document, whichever
// position read it (specrules.StripReadAtSuffix), or, for one marked foreign, the
// finding with the place it names, whichever reference it is placed at.
func identity(diagnostic ir.Diagnostic, place string) ir.Diagnostic {
	diagnostic = specrules.StripReadAtSuffix(diagnostic)
	if !holds(diagnostic) {
		diagnostic.Message += " of " + place
	}
	return diagnostic
}
