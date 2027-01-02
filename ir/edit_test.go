// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// editedDoc returns a document of three types: a model whose one property is a
// list of the scalar, the list, and the scalar. Each call builds new nodes.
func editedDoc() *ir.Document {
	return &ir.Document{
		IRVersion: ir.IRVersion,
		Name:      "edited",
		Types: ir.TypeRegistry{
			"type/model": &ir.Model{
				ID: "type/model", Docs: ir.Docs{Summary: " A model. "},
				Properties: []ir.Property{{ID: "type/model/p/tags", Type: ir.TypeRef{Target: "type/list"}}},
			},
			"type/list": &ir.List{
				ID: "type/list", Tags: []string{"kept"},
				ElementType: ir.TypeRef{Target: "type/scalar"},
			},
			"type/scalar": &ir.Scalar{
				ID:          "type/scalar",
				Constraints: &ir.Constraints{Pattern: "^a$"},
			},
		},
	}
}

// refusals returns the messages of diags, each required to be an EditRefused
// error locating no source.
func refusals(t *testing.T, diags []ir.Diagnostic) []string {
	t.Helper()
	messages := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		require.Equal(t, ir.EditRefused, diagnostic.Code, diagnostic.Message)
		require.Equal(t, ir.SeverityError, diagnostic.Severity, diagnostic.Message)
		require.Equal(t, ir.NoSource, diagnostic.Provenance.Source, diagnostic.Message)
		messages = append(messages, diagnostic.Message)
	}
	return messages
}

// TestEditor_WritesTheEditedRegistryAndNotTheDocument pins each write: what the
// edit's document holds after it, and that the edited document still holds
// what it held, node for node and byte for byte.
func TestEditor_WritesTheEditedRegistryAndNotTheDocument(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		write func(*ir.Editor)
		want  func(t *testing.T, types ir.TypeRegistry)
	}{
		{"remove", func(editor *ir.Editor) { editor.RemoveType("type/scalar") },
			func(t *testing.T, types ir.TypeRegistry) {
				t.Helper()
				assert.Equal(t, []ir.TypeID{"type/list", "type/model"}, slices.Sorted(maps.Keys(types)))
			}},
		{"replace with another kind", func(editor *ir.Editor) {
			editor.ReplaceType(&ir.Primitive{ID: "type/scalar", PrimitiveKind: ir.PrimitiveString})
		}, func(t *testing.T, types ir.TypeRegistry) {
			t.Helper()
			assert.Equal(t, ir.KindPrimitive, types["type/scalar"].Kind())
		}},
		{"update", func(editor *ir.Editor) {
			editor.UpdateType("type/model", func(typeDef ir.TypeDef) {
				model, _ := typeDef.(*ir.Model)
				model.Docs.Summary = strings.TrimSpace(model.Docs.Summary)
				model.Properties[0].Type.Target = "type/scalar"
			})
		}, func(t *testing.T, types ir.TypeRegistry) {
			t.Helper()
			model, ok := types["type/model"].(*ir.Model)
			require.True(t, ok)
			assert.Equal(t, "A model.", model.Docs.Summary)
			assert.Equal(t, ir.TypeID("type/scalar"), model.Properties[0].Type.Target)
		}},
		{"update twice", func(editor *ir.Editor) {
			for _, tag := range []string{"first", "second"} {
				editor.UpdateType("type/list", func(typeDef ir.TypeDef) { typeDef.Common().Tags = append(typeDef.Common().Tags, tag) })
			}
		}, func(t *testing.T, types ir.TypeRegistry) {
			t.Helper()
			assert.Equal(t, []string{"kept", "first", "second"}, types["type/list"].Common().Tags)
		}},
		{"update reading the edit", func(editor *ir.Editor) {
			editor.RemoveType("type/scalar")
			editor.UpdateType("type/model", func(typeDef ir.TypeDef) {
				_, held := editor.Type("type/scalar")
				typeDef.Common().Docs.Summary = fmt.Sprint("scalar held: ", held)
			})
		}, func(t *testing.T, types ir.TypeRegistry) {
			t.Helper()
			assert.Equal(t, "scalar held: false", types["type/model"].Common().Docs.Summary)
		}},
		{"update a replaced node", func(editor *ir.Editor) {
			editor.ReplaceType(&ir.List{ID: "type/list", ElementType: ir.TypeRef{Target: "type/model"}})
			editor.UpdateType("type/list", func(typeDef ir.TypeDef) { typeDef.Common().Access = "internal" })
		}, func(t *testing.T, types ir.TypeRegistry) {
			t.Helper()
			list, ok := types["type/list"].(*ir.List)
			require.True(t, ok)
			assert.Equal(t, ir.TypeID("type/model"), list.ElementType.Target)
			assert.Equal(t, "internal", list.Access)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc := editedDoc()
			before, nodes := irtest.MarshalJSON(t, doc), maps.Clone(doc.Types)

			editor := ir.NewEditor(doc)
			tt.write(editor)
			out, diags := editor.Finish()

			assert.Empty(t, diags)
			tt.want(t, out.Types)
			assert.Equal(t, before, irtest.MarshalJSON(t, doc), "the edited document changed")
			require.Len(t, doc.Types, len(nodes), "the edited document holds other types")
			for id, typeDef := range nodes {
				assert.Same(t, typeDef, doc.Types[id], "the edited document holds another node at %s", id)
			}
			for id, typeDef := range out.Types {
				assert.Equal(t, id, typeDef.Common().ID, "a node sits at a key its ID does not name")
			}
		})
	}
}

// containers returns the address of each container of doc an edit copies at
// its first write into it, keyed by field.
func containers(doc *ir.Document) map[string]uintptr {
	out := map[string]uintptr{}
	for _, field := range keyedFields {
		out[field] = reflect.ValueOf(doc).Elem().FieldByName(field).Pointer()
	}
	return out
}

// TestEditor_FinishReadsNoTypeUnlessTheEditWroteOne pins that Finish holds the
// types an edit took to their keys only when it took one: an edit of the rest of
// a document pays nothing for how many types it holds. It is not run in
// parallel: AllocsPerRun measures the process.
func TestEditor_FinishReadsNoTypeUnlessTheEditWroteOne(t *testing.T) {
	allocs := func(types int) float64 {
		doc := &ir.Document{Types: ir.TypeRegistry{}}
		for i := range types {
			id := ir.TypeID(fmt.Sprint("type/", i))
			doc.Types[id] = &ir.Any{ID: id}
		}
		return testing.AllocsPerRun(10, func() { _, _ = ir.NewEditor(doc).Finish() })
	}
	assert.Equal(t, allocs(1), allocs(1024))
}

// TestEditor_FinishSharesWhatTheEditLeft pins Finish's document: a new one,
// sharing with the document edited every container the edit wrote nothing
// into, and only those, and every node it did not write.
func TestEditor_FinishSharesWhatTheEditLeft(t *testing.T) {
	t.Parallel()
	doc := filledDoc(t)

	untouched, _ := ir.NewEditor(doc).Finish()
	editor := ir.NewEditor(doc)
	editor.RemoveType("type/a")
	editor.RemoveOperation("o/a1")
	editor.UpdateDocument(func(document *ir.Document) { document.Name = "renamed" })
	edited, diags := editor.Finish()
	require.Empty(t, diags)

	require.NotSame(t, doc, untouched)
	assert.Equal(t, containers(doc), containers(untouched), "an edit that writes nothing copies nothing")
	written := containers(edited)
	for field, addr := range containers(doc) {
		assert.Equal(t, field != "Types" && field != "Services", addr == written[field], "%s shared", field)
	}
	assert.Same(t, &doc.Services[1].Groups[0], &edited.Services[1].Groups[0], "a node the edit does not write is shared")
	assert.Equal(t, "renamed", edited.Name)
	assert.NotEqual(t, "renamed", doc.Name)
}

// TestEditor_TypeReadsTheEdit pins that Type answers with what the edit holds:
// a written node, no node once removed, and the edited document's otherwise.
func TestEditor_TypeReadsTheEdit(t *testing.T) {
	t.Parallel()
	doc := editedDoc()
	replacement := &ir.Any{ID: "type/list"}

	editor := ir.NewEditor(doc)
	editor.ReplaceType(replacement)
	editor.RemoveType("type/scalar")
	listed, listHeld := editor.Type("type/list")
	_, scalarHeld := editor.Type("type/scalar")
	model, modelHeld := editor.Type("type/model")
	_, absentHeld := editor.Type("type/absent")

	assert.True(t, listHeld)
	assert.Same(t, replacement, listed)
	assert.False(t, scalarHeld)
	assert.True(t, modelHeld)
	assert.Same(t, doc.Types["type/model"], model)
	assert.False(t, absentHeld)
}

// TestEditor_RefusesWritesOnlyABugMakes pins each write refused for what it
// asks alone: the one message Finish reports, and that the refused write leaves
// the edit's document as a control edit making only the writes before it
// leaves its own. The tests after it pin the refusals that need more context.
func TestEditor_RefusesWritesOnlyABugMakes(t *testing.T) {
	t.Parallel()
	removeScalar := func(editor *ir.Editor, _ *ir.Document) { editor.RemoveType("type/scalar") }
	tests := []struct {
		name    string
		before  func(editor *ir.Editor, doc *ir.Document)
		refused func(editor *ir.Editor, doc *ir.Document)
		want    string
	}{
		{"replace with nil", nil, func(editor *ir.Editor, _ *ir.Document) { editor.ReplaceType(nil) },
			"replace rejected: nil type definition"},
		{"replace with a typed nil", nil, func(editor *ir.Editor, _ *ir.Document) { editor.ReplaceType((*ir.Model)(nil)) },
			"replace rejected: nil type definition"},
		{"replace an absent type", nil, func(editor *ir.Editor, _ *ir.Document) {
			editor.ReplaceType(&ir.Any{ID: "type/new"})
		}, `replace rejected: no type "type/new" to replace; an edit adds no type`},
		{"replace a removed type", removeScalar, func(editor *ir.Editor, _ *ir.Document) {
			editor.ReplaceType(&ir.Any{ID: "type/scalar"})
		}, `replace rejected: no type "type/scalar" to replace; an edit adds no type`},
		{"replace with the document's own node", nil, func(editor *ir.Editor, doc *ir.Document) {
			editor.ReplaceType(doc.Types["type/scalar"])
		}, `replace rejected: "type/scalar" is the edited document's own node, which an edit never changes`},
		{"replace with the document's own node after an update", func(editor *ir.Editor, _ *ir.Document) {
			editor.UpdateType("type/scalar", func(typeDef ir.TypeDef) { typeDef.Common().Access = "internal" })
		}, func(editor *ir.Editor, doc *ir.Document) {
			editor.ReplaceType(doc.Types["type/scalar"])
		}, `replace rejected: "type/scalar" is the edited document's own node`},
		{"remove an absent type", nil, func(editor *ir.Editor, _ *ir.Document) { editor.RemoveType("type/new") },
			`remove rejected: no type "type/new" to remove; an edit adds no type`},
		{"remove twice", removeScalar, removeScalar,
			`remove rejected: no type "type/scalar" to remove`},
		{"update an absent type", nil, func(editor *ir.Editor, _ *ir.Document) {
			editor.UpdateType("type/new", func(ir.TypeDef) {})
		}, `update rejected: no type "type/new" to update; an edit adds no type`},
		{"update a removed type", removeScalar, func(editor *ir.Editor, _ *ir.Document) {
			editor.UpdateType("type/scalar", func(ir.TypeDef) {})
		}, `update rejected: no type "type/scalar" to update`},
		{"update with no change", nil, func(editor *ir.Editor, _ *ir.Document) { editor.UpdateType("type/model", nil) },
			`update rejected: no change for "type/model"`},
		{"update moving the type", nil, func(editor *ir.Editor, _ *ir.Document) {
			editor.UpdateType("type/model", func(typeDef ir.TypeDef) {
				typeDef.Common().ID = "type/moved"
				typeDef.Common().Docs.Summary = "moved"
			})
		}, `update rejected: the change moved "type/model" to "type/moved"; a node keeps its ID`},
		{"update emptying the ID", nil, func(editor *ir.Editor, _ *ir.Document) {
			editor.UpdateType("type/model", func(typeDef ir.TypeDef) { *typeDef.Common() = ir.TypeCommon{} })
		}, `update rejected: the change moved "type/model" to ""`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc, control := editedDoc(), editedDoc()
			editor, controlEditor := ir.NewEditor(doc), ir.NewEditor(control)
			if tt.before != nil {
				tt.before(editor, doc)
				tt.before(controlEditor, control)
			}
			tt.refused(editor, doc)

			out, diags := editor.Finish()
			want, ctrl := controlEditor.Finish()

			require.Empty(t, ctrl, "a write before the refused one was refused as well, so the case tests the wrong write")
			got := refusals(t, diags)
			require.Len(t, got, 1, "one refused write, one refusal: %v", got)
			assert.Contains(t, got[0], "internal: edit: "+tt.want)
			assert.Equal(t, irtest.MarshalJSON(t, want), irtest.MarshalJSON(t, out), "the refused write changed the edit")
			assert.Equal(t, irtest.MarshalJSON(t, editedDoc()), irtest.MarshalJSON(t, doc), "the edited document changed")
		})
	}
}

// TestEditor_UpdateRefusesAChangeWritingOrEndingTheEdit pins that such a
// change is refused whole: the call it made, then the update. The edit goes on
// as a control without that update does, writes and updates alike, and a
// refusal made before the change reaches the Finish that ends the edit.
func TestEditor_UpdateRefusesAChangeWritingOrEndingTheEdit(t *testing.T) {
	t.Parallel()
	const inside = "called from inside an UpdateType change"
	tests := []struct {
		name string
		call func(editor *ir.Editor)
		want string
	}{
		{"a remove", func(editor *ir.Editor) { editor.RemoveType("type/scalar") },
			`remove rejected: ` + inside + ` ("type/scalar"); a change alters its node alone`},
		{"a replace", func(editor *ir.Editor) { editor.ReplaceType(&ir.Any{ID: "type/list"}) },
			`replace rejected: ` + inside + ` ("type/list")`},
		{"a replace refused for itself", func(editor *ir.Editor) { editor.ReplaceType(nil) },
			`replace rejected: nil type definition`},
		{"an update", func(editor *ir.Editor) {
			editor.UpdateType("type/list", func(typeDef ir.TypeDef) { typeDef.Common().Access = "internal" })
		}, `update rejected: ` + inside + ` ("type/list")`},
		{"finish", func(editor *ir.Editor) { editor.Finish() },
			`finish rejected: ` + inside + `; a change alters its node alone`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc := editedDoc()
			editor, controlEditor := ir.NewEditor(doc), ir.NewEditor(editedDoc())
			editor.RemoveType("type/absent")
			editor.UpdateType("type/model", func(typeDef ir.TypeDef) {
				typeDef.Common().Docs.Summary = "changed"
				tt.call(editor)
			})
			for _, ed := range []*ir.Editor{editor, controlEditor} {
				ed.RemoveType("type/scalar")
				ed.UpdateType("type/list", func(typeDef ir.TypeDef) { typeDef.Common().Tags = append(typeDef.Common().Tags, "after") })
			}

			out, diags := editor.Finish()
			want, ctrl := controlEditor.Finish()

			require.Empty(t, ctrl)
			got := refusals(t, diags)
			require.Len(t, got, 3, "the refusal before the change, the call and the update: %v", got)
			assert.Contains(t, got[0], `remove rejected: no type "type/absent"`)
			assert.Contains(t, got[1], "internal: edit: "+tt.want)
			assert.Equal(t, `internal: edit: update rejected: the change of "type/model" wrote to the edit `+
				`or ended it; a change alters its node alone`, got[2])
			assert.Equal(t, irtest.MarshalJSON(t, want), irtest.MarshalJSON(t, out), "the change or a call it made changed the edit")
			assert.Equal(t, irtest.MarshalJSON(t, editedDoc()), irtest.MarshalJSON(t, doc), "the edited document changed")
		})
	}
}

// editCall is one call an edit takes, with the node it names spelled as its
// refusals spell it.
type editCall struct {
	verb, at string
	call     func(*ir.Editor)
}

// writes returns a call of every write an edit takes, each at a node
// filledDoc holds and updates do not touch, and Finish.
func writes() []editCall {
	return []editCall{
		{"remove", `"type/a"`, func(editor *ir.Editor) { editor.RemoveType("type/a") }},
		{"update", `"type/a"`, func(editor *ir.Editor) { editor.UpdateType("type/a", func(ir.TypeDef) {}) }},
		{"replace", `"type/a"`, func(editor *ir.Editor) { editor.ReplaceType(&ir.Any{ID: "type/a"}) }},
		{"remove", `"service/b"`, func(editor *ir.Editor) { editor.RemoveService("service/b") }},
		{"update", `"service/b"`, func(editor *ir.Editor) { editor.UpdateService("service/b", func(*ir.Service) {}) }},
		{"remove", `"operation-group/b"`, func(editor *ir.Editor) { editor.RemoveGroup("operation-group/b") }},
		{"update", `"operation-group/b"`, func(editor *ir.Editor) { editor.UpdateGroup("operation-group/b", func(*ir.OperationGroup) {}) }},
		{"remove", `"o/b"`, func(editor *ir.Editor) { editor.RemoveOperation("o/b") }},
		{"update", `"o/b"`, func(editor *ir.Editor) { editor.UpdateOperation("o/b", func(*ir.Operation) {}) }},
		{"remove", `"v/b"`, func(editor *ir.Editor) { editor.RemoveServer("v/b") }},
		{"update", `"v/b"`, func(editor *ir.Editor) { editor.UpdateServer("v/b", func(*ir.Server) {}) }},
		{"remove", `"c/b"`, func(editor *ir.Editor) { editor.RemoveChannel("c/b") }},
		{"update", `"c/b"`, func(editor *ir.Editor) { editor.UpdateChannel("c/b", func(*ir.Channel) {}) }},
		{"remove", `"m/b"`, func(editor *ir.Editor) { editor.RemoveMessage("m/b") }},
		{"update", `"m/b"`, func(editor *ir.Editor) { editor.UpdateMessage("m/b", func(*ir.Message) {}) }},
		{"remove", `"a/b"`, func(editor *ir.Editor) { editor.RemoveAuthScheme("a/b") }},
		{"update", `"a/b"`, func(editor *ir.Editor) { editor.UpdateAuthScheme("a/b", func(*ir.AuthScheme) {}) }},
		{"update", "the document", func(editor *ir.Editor) { editor.UpdateDocument(func(*ir.Document) {}) }},
		{"finish", "", func(editor *ir.Editor) { editor.Finish() }},
	}
}

// updates returns an update of each kind of node, at a node filledDoc holds
// that the calls of writes do not name, running inner from its change.
func updates(inner func()) []editCall {
	return []editCall{
		{"UpdateType", `"type/a"`, func(editor *ir.Editor) { editor.UpdateType("type/a", func(ir.TypeDef) { inner() }) }},
		{"UpdateService", `"service/a"`, func(editor *ir.Editor) { editor.UpdateService("service/a", func(*ir.Service) { inner() }) }},
		{"UpdateGroup", `"operation-group/a"`, func(editor *ir.Editor) { editor.UpdateGroup("operation-group/a", func(*ir.OperationGroup) { inner() }) }},
		{"UpdateOperation", `"o/a1"`, func(editor *ir.Editor) { editor.UpdateOperation("o/a1", func(*ir.Operation) { inner() }) }},
		{"UpdateServer", `"v/a"`, func(editor *ir.Editor) { editor.UpdateServer("v/a", func(*ir.Server) { inner() }) }},
		{"UpdateChannel", `"c/a"`, func(editor *ir.Editor) { editor.UpdateChannel("c/a", func(*ir.Channel) { inner() }) }},
		{"UpdateMessage", `"m/a"`, func(editor *ir.Editor) { editor.UpdateMessage("m/a", func(*ir.Message) { inner() }) }},
		{"UpdateAuthScheme", `"a/a"`, func(editor *ir.Editor) { editor.UpdateAuthScheme("a/a", func(*ir.AuthScheme) { inner() }) }},
		{"UpdateDocument", "the document", func(editor *ir.Editor) { editor.UpdateDocument(func(*ir.Document) { inner() }) }},
	}
}

// TestEditor_EveryUpdateRefusesAChangeWritingOrEndingTheEdit pins, for an
// update of every kind of node and a call of every write and of Finish from
// its change, that the call is refused naming the update, the update is
// refused with it, and the edit ends as one making neither does.
func TestEditor_EveryUpdateRefusesAChangeWritingOrEndingTheEdit(t *testing.T) {
	t.Parallel()
	for i := range updates(nil) {
		for j, inner := range writes() {
			var editor *ir.Editor
			outer := updates(func() { inner.call(editor) })[i]
			t.Run(outer.verb+"/"+inner.verb+" "+inner.at, func(t *testing.T) {
				t.Parallel()
				doc := filledDoc(t)
				editor = ir.NewEditor(doc)
				outer.call(editor)
				out, diags := editor.Finish()

				want := inner.verb + " rejected: called from inside an " + outer.verb + " change (" + inner.at + ")"
				if j == len(writes())-1 {
					want = "finish rejected: called from inside an " + outer.verb + " change"
				}
				assert.Equal(t, []string{
					"internal: edit: " + want + "; a change alters its node alone",
					"internal: edit: update rejected: the change of " + outer.at + " wrote to the edit or ended it; " +
						"a change alters its node alone",
				}, refusals(t, diags))
				assert.Equal(t, irtest.MarshalJSON(t, doc), irtest.MarshalJSON(t, out), "the change or a call it made changed the edit")
			})
		}
	}
}

// TestEditor_RefusesEveryWriteAfterFinish pins that Finish ends the edit for
// every write: each is refused, and the document Finish returned is unchanged.
func TestEditor_RefusesEveryWriteAfterFinish(t *testing.T) {
	t.Parallel()
	editor := ir.NewEditor(filledDoc(t))
	out, diags := editor.Finish()
	require.Empty(t, diags)
	before := irtest.MarshalJSON(t, out)
	calls := writes()
	calls = calls[:len(calls)-1]
	want := make([]string, 0, len(calls))
	for _, editCall := range calls {
		editCall.call(editor)
		want = append(want, "internal: edit: "+editCall.verb+" rejected: the edit is finished ("+editCall.at+")")
	}

	again, diags := editor.Finish()

	assert.Equal(t, want, refusals(t, diags))
	assert.Same(t, out, again)
	assert.Equal(t, before, irtest.MarshalJSON(t, again), "a write after Finish changed its document")
}

// TestEditor_FinishInsideAChangeEndsNothing pins what Finish returns from
// inside an UpdateType change, which a pass could return as its own result:
// every refusal not yet reported, its own among them, beside the edit's
// document, with the edit still open. The Finish that ends the edit reports
// them again.
func TestEditor_FinishInsideAChangeEndsNothing(t *testing.T) {
	t.Parallel()
	editor := ir.NewEditor(editedDoc())
	editor.RemoveType("type/absent")
	var (
		inner      *ir.Document
		innerDiags []ir.Diagnostic
	)
	editor.UpdateType("type/model", func(ir.TypeDef) { inner, innerDiags = editor.Finish() })
	editor.RemoveType("type/scalar")

	out, diags := editor.Finish()

	const (
		absent = `internal: edit: remove rejected: no type "type/absent" to remove; an edit adds no type`
		finish = `internal: edit: finish rejected: called from inside an UpdateType change; ` +
			`a change alters its node alone`
		update = `internal: edit: update rejected: the change of "type/model" wrote to the edit or ended it; ` +
			`a change alters its node alone`
	)
	assert.Equal(t, []string{absent, finish}, refusals(t, innerDiags))
	assert.Same(t, out, inner)
	assert.Equal(t, []string{absent, finish, update}, refusals(t, diags))
	assert.NotContains(t, out.Types, ir.TypeID("type/scalar"), "the edit refused a write after the change")
}

// TestEditor_UpdateLeavesTheEditUsableAfterAPanickingChange pins that a
// change panicking out of UpdateType applies nothing, and leaves an edit that,
// for a caller recovering the panic, takes writes and ends with no refusal.
func TestEditor_UpdateLeavesTheEditUsableAfterAPanickingChange(t *testing.T) {
	t.Parallel()
	doc := editedDoc()
	editor := ir.NewEditor(doc)
	assert.PanicsWithValue(t, "change failed", func() {
		editor.UpdateType("type/model", func(typeDef ir.TypeDef) {
			typeDef.Common().Docs.Summary = "changed"
			panic("change failed")
		})
	})
	editor.RemoveType("type/scalar")

	out, diags := editor.Finish()

	assert.Empty(t, diags)
	assert.NotContains(t, out.Types, ir.TypeID("type/scalar"), "a write after the panic was refused")
	assert.Same(t, doc.Types["type/model"], out.Types["type/model"], "the panicking change was applied")
}

// TestEditor_NilEntryIsReplacedNotUpdated pins the edit of a registry entry
// holding nil, untyped or typed, which irverify reports: an update has nothing
// to copy and is refused, while a replacement or a removal takes the entry as
// any other.
func TestEditor_NilEntryIsReplacedNotUpdated(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Types: ir.TypeRegistry{"type/a": nil, "type/b": (*ir.Model)(nil)}}
	replacement := &ir.Any{ID: "type/a"}

	editor := ir.NewEditor(doc)
	editor.UpdateType("type/a", func(ir.TypeDef) {})
	editor.UpdateType("type/b", func(ir.TypeDef) {})
	editor.ReplaceType(replacement)
	editor.RemoveType("type/b")
	out, diags := editor.Finish()

	assert.Equal(t, []string{
		`internal: edit: update rejected: "type/a" holds a nil type definition, which has nothing to change`,
		`internal: edit: update rejected: "type/b" holds a nil type definition, which has nothing to change`,
	}, refusals(t, diags))
	assert.Equal(t, ir.TypeRegistry{"type/a": replacement}, out.Types)
	assert.Len(t, doc.Types, 2)
}

// TestEditor_UpdateRefusesANodeAtAnotherIDsKey pins the update of an entry
// whose node names another ID, which irverify reports: it is refused as what it
// is, not as a change that moved the node, and Finish reports nothing for the
// entry the edit never took.
func TestEditor_UpdateRefusesANodeAtAnotherIDsKey(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Types: ir.TypeRegistry{"type/a": &ir.Any{ID: "type/b"}, "type/c": &ir.Any{ID: "type/c"}}}

	editor := ir.NewEditor(doc)
	editor.UpdateType("type/a", func(ir.TypeDef) {})
	editor.RemoveType("type/c")
	_, diags := editor.Finish()

	assert.Equal(t, []string{`internal: edit: update rejected: ` +
		`"type/a" holds the node of "type/b", which belongs at its own ID`}, refusals(t, diags))
}

// TestEditor_FinishRefusesANodeMovedAfterTheEditTookIt pins that a node the
// edit took and its caller changed afterwards, off the key its ID named, is
// reported when the edit ends, and the edited document's node put back at that
// key: one value replaced at two IDs, and a node an update's change kept.
func TestEditor_FinishRefusesANodeMovedAfterTheEditTookIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		write func(editor *ir.Editor)
		moved ir.TypeID
		want  string
	}{
		{"one value replaced at two IDs", func(editor *ir.Editor) {
			anyType := &ir.Any{ID: "type/list"}
			editor.ReplaceType(anyType)
			anyType.ID = "type/scalar"
			editor.ReplaceType(anyType)
		}, "type/list", `finish: "type/list" holds a node moved to "type/scalar" after the edit took it, ` +
			`so the edited document's node stays; a type keeps its ID`},
		{"an updated node kept", func(editor *ir.Editor) {
			var kept ir.TypeDef
			editor.UpdateType("type/model", func(typeDef ir.TypeDef) { kept = typeDef })
			kept.Common().ID = "type/moved"
		}, "type/model", `finish: "type/model" holds a node moved to "type/moved" after the edit took it, ` +
			`so the edited document's node stays`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc := editedDoc()
			editor := ir.NewEditor(doc)
			tt.write(editor)

			out, diags := editor.Finish()
			_, again := editor.Finish()

			got := refusals(t, diags)
			require.Len(t, got, 1, "one moved node, one refusal: %v", got)
			assert.Contains(t, got[0], "internal: edit: "+tt.want)
			assert.Empty(t, again, "a moved node is reported once")
			assert.Same(t, doc.Types[tt.moved], out.Types[tt.moved], "the moved node stayed in the edit's document")
			for id, typeDef := range out.Types {
				assert.Equal(t, id, typeDef.Common().ID, "a node sits at a key its ID does not name")
			}
			assert.Equal(t, irtest.MarshalJSON(t, editedDoc()), irtest.MarshalJSON(t, doc), "the edited document changed")
		})
	}
}

// TestEditor_UpdateKeepsEmptyApartFromAbsent pins that the copy keeps an empty
// slice or map empty and an absent one absent, which an omitzero field tells
// apart, and shares neither empty one with the node, so appending to the
// copy's slice or setting a key in its map writes nothing the node can see.
func TestEditor_UpdateKeepsEmptyApartFromAbsent(t *testing.T) {
	t.Parallel()
	node := &ir.Model{ID: "type/m", Tags: make([]string, 0, 4), WireNameByFormat: map[string]string{}}

	cp, ok := updatedCopy(t, node).(*ir.Model)

	require.True(t, ok)
	assert.NotNil(t, cp.Tags)
	assert.Empty(t, cp.Tags)
	assert.NotNil(t, cp.WireNameByFormat)
	assert.Empty(t, cp.WireNameByFormat)
	assert.Nil(t, cp.Namespace)
	assert.Nil(t, cp.Properties)
	cp.Tags = append(cp.Tags, "appended")
	cp.WireNameByFormat["json"] = "written"
	require.Equal(t, []string{"appended"}, cp.Tags)
	assert.Empty(t, node.Tags[:1][0], "the copy appended into the node's array")
	assert.Empty(t, node.WireNameByFormat, "the copy wrote into the node's map")
}

// TestEditor_FinishReportsEachRefusalOnce pins that Finish ends the edit: a
// later call returns the same document, with only the refusals made since, and
// every write after the first call is refused, the document unchanged.
func TestEditor_FinishReportsEachRefusalOnce(t *testing.T) {
	t.Parallel()
	editor := ir.NewEditor(editedDoc())
	editor.RemoveType("type/absent")
	first, firstDiags := editor.Finish()
	before := irtest.MarshalJSON(t, first)

	editor.RemoveType("type/scalar")
	editor.ReplaceType(&ir.Any{ID: "type/list"})
	editor.UpdateType("type/model", func(typeDef ir.TypeDef) { typeDef.Common().Access = "internal" })
	second, secondDiags := editor.Finish()
	third, thirdDiags := editor.Finish()

	assert.Equal(t, []string{`internal: edit: remove rejected: ` +
		`no type "type/absent" to remove; an edit adds no type`}, refusals(t, firstDiags))
	assert.Equal(t, []string{
		`internal: edit: remove rejected: the edit is finished ("type/scalar")`,
		`internal: edit: replace rejected: the edit is finished ("type/list")`,
		`internal: edit: update rejected: the edit is finished ("type/model")`,
	}, refusals(t, secondDiags))
	assert.Empty(t, thirdDiags)
	assert.Same(t, first, second)
	assert.Same(t, first, third)
	assert.Equal(t, before, irtest.MarshalJSON(t, first), "a write after Finish changed its document")
}

// TestNewEditor_NilDocumentIsRefused pins that an edit of no document still
// ends in one, an empty one, beside the refusal saying why, and holds no node
// of any kind.
func TestNewEditor_NilDocumentIsRefused(t *testing.T) {
	t.Parallel()
	editor := ir.NewEditor(nil)
	editor.RemoveType("type/x")
	editor.RemoveOperation("o/x")
	editor.UpdateChannel("c/x", func(*ir.Channel) {})
	_, typeHeld := editor.Type("type/x")
	_, svcHeld := editor.Service("service/x")
	_, groupHeld := editor.Group("operation-group/x")
	_, operationHeld := editor.Operation("o/x")
	_, serverHeld := editor.Server("v/x")
	_, chHeld := editor.Channel("c/x")
	_, messageHeld := editor.Message("m/x")
	_, authHeld := editor.AuthScheme("a/x")

	out, diags := editor.Finish()

	require.NotNil(t, out)
	assert.Empty(t, cmp.Diff(&ir.Document{}, out))
	assert.Equal(t, []string{
		"internal: edit: edit rejected: no document to edit",
		`internal: edit: remove rejected: no type "type/x" to remove; an edit adds no type`,
		`internal: edit: remove rejected: no operation "o/x" to remove; an edit adds no operation`,
		`internal: edit: update rejected: no channel "c/x" to update; an edit adds no channel`,
	}, refusals(t, diags))
	assert.False(t, typeHeld || svcHeld || groupHeld || operationHeld || serverHeld || chHeld || messageHeld || authHeld)
}

// references returns the address of every pointer, non-empty slice and map v
// reaches, each with the path it was first reached at.
func references(v any) map[uintptr]string {
	refs := map[uintptr]string{}
	ir.WalkDocument(v, "node", ir.VisitFunc(func(rv reflect.Value, at ir.WalkPath) bool {
		path := at.String()
		switch rv.Kind() {
		case reflect.Pointer, reflect.Map:
			if !rv.IsNil() {
				refs[rv.Pointer()] = path
			}
		case reflect.Slice:
			if rv.Len() > 0 {
				refs[rv.Pointer()] = path
			}
		default:
		}
		return true
	}))
	return refs
}

// updatedCopy returns the node an edit holds at td's own ID after an update
// that changes nothing, which is the copy UpdateType made of td.
func updatedCopy(t *testing.T, typeDef ir.TypeDef) ir.TypeDef {
	t.Helper()
	id := typeDef.Common().ID
	editor := ir.NewEditor(&ir.Document{Types: ir.TypeRegistry{id: typeDef}})
	editor.UpdateType(id, func(ir.TypeDef) {})
	out, diags := editor.Finish()
	require.Empty(t, diags)
	return out.Types[id]
}

// TestEditor_UpdateCopiesEveryKindWhole holds UpdateType's copy, for a node of
// every kind with every field filled and byte payloads set, to equalling the
// node and sharing no reference with it, so no change to it reaches the node.
func TestEditor_UpdateCopiesEveryKindWhole(t *testing.T) {
	t.Parallel()
	for _, typeKind := range allKinds {
		t.Run(string(typeKind), func(t *testing.T) {
			t.Parallel()
			typeDef := newFilled(t, typeKind)
			typeCommon := typeDef.Common()
			typeCommon.Examples = append(typeCommon.Examples, ir.Example{Value: &ir.Value{Kind: ir.ValueBytes, Bytes: []byte("raw")}})
			typeCommon.Unmodeled = ir.Unmodeled{"x-raw": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`{"a":1}`)}}

			cp := updatedCopy(t, typeDef)

			assert.Empty(t, cmp.Diff(typeDef, cp), "the copy differs from the node (-want +got)")
			original := references(typeDef)
			require.NotEmpty(t, original)
			for addr, path := range references(cp) {
				if at, shared := original[addr]; shared {
					t.Errorf("the copy's %s is the node's %s", path, at)
				}
			}
		})
	}
}

// TestEditor_CopiesEveryIRTypeWhole holds every type a node an update copies
// reaches, a TypeDef of any kind or a Document's own fields, to what the copy
// can copy: no kind it would share (an interface, an array, a channel, a
// function), and no unexported field, which reflection cannot set and the copy
// would leave shared. A Document's Types are left out of its copy, holding the
// one interface the IR declares, which the edit copies node by node.
func TestEditor_CopiesEveryIRTypeWhole(t *testing.T) {
	t.Parallel()
	queue := make([]reflect.Type, 0, len(allKinds)+1)
	for _, typeKind := range allKinds {
		typeDef, ok := ir.NewTypeDef(typeKind)
		require.True(t, ok)
		queue = append(queue, reflect.TypeOf(typeDef))
	}
	queue = append(queue, reflect.TypeFor[ir.Document]())
	seen := map[reflect.Type]bool{}
	for len(queue) > 0 {
		typ := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if seen[typ] {
			continue
		}
		seen[typ] = true
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice:
			queue = append(queue, typ.Elem())
		case reflect.Map:
			queue = append(queue, typ.Key(), typ.Elem())
			assert.Contains(t, []reflect.Kind{reflect.String, reflect.Int}, typ.Key().Kind(),
				"%s: the copy keeps a map key as it is", typ)
		case reflect.Struct:
			for f := range typ.Fields() {
				assert.True(t, f.IsExported(), "%s.%s is unexported", typ, f.Name)
				if typ != reflect.TypeFor[ir.Document]() || f.Name != "Types" {
					queue = append(queue, f.Type)
				}
			}
		case reflect.Interface, reflect.Array, reflect.Chan, reflect.Func, reflect.UnsafePointer:
			t.Errorf("%s is a %s, which the copy would share", typ, typ.Kind())
		default: // a scalar is its own copy
		}
	}
	for _, node := range []reflect.Type{reflect.TypeFor[ir.Service](), reflect.TypeFor[ir.OperationGroup](),
		reflect.TypeFor[ir.Operation](), reflect.TypeFor[ir.Server](), reflect.TypeFor[ir.Channel](),
		reflect.TypeFor[ir.Message](), reflect.TypeFor[ir.AuthScheme]()} {
		assert.True(t, seen[node], "the walk must reach %s", node)
	}
	assert.Greater(t, len(seen), len(allKinds), "the walk must reach past the kinds themselves")
}

// TestEditor_UpdateCopiesEveryNodeWhole holds the copy an update of every kind
// of node but a type hands its change, every field filled, to equalling the
// node with the fields the edit keys apart left out, and sharing no reference
// with it.
func TestEditor_UpdateCopiesEveryNodeWhole(t *testing.T) {
	t.Parallel()
	raw := ir.Unmodeled{"x-raw": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`{"a":1}`)}}
	tests := []struct {
		name   string
		update func(editor *ir.Editor, handed func(node any))
		node   func(doc *ir.Document) any
	}{
		{"service", func(editor *ir.Editor, h func(any)) {
			editor.UpdateService("service/a", func(service *ir.Service) { h(*service) })
		},
			func(doc *ir.Document) any { service := doc.Services[0]; service.Groups = nil; return service }},
		{"group", func(editor *ir.Editor, h func(any)) {
			editor.UpdateGroup("operation-group/a", func(operationGroup *ir.OperationGroup) { h(*operationGroup) })
		}, func(doc *ir.Document) any {
			operationGroup := doc.Services[0].Groups[0]
			operationGroup.Groups, operationGroup.Operations = nil, nil
			return operationGroup
		}},
		{"operation", func(editor *ir.Editor, h func(any)) {
			editor.UpdateOperation("o/a", func(operation *ir.Operation) { h(*operation) })
		}, func(doc *ir.Document) any { return doc.Services[0].Groups[0].Operations[0] }},
		{"server", func(editor *ir.Editor, h func(any)) {
			editor.UpdateServer("v/a", func(server *ir.Server) { h(*server) })
		},
			func(doc *ir.Document) any { return doc.Servers["v/a"] }},
		{"channel", func(editor *ir.Editor, h func(any)) {
			editor.UpdateChannel("c/a", func(channel *ir.Channel) { h(*channel) })
		},
			func(doc *ir.Document) any { return doc.Channels["c/a"] }},
		{"message", func(editor *ir.Editor, h func(any)) {
			editor.UpdateMessage("m/a", func(message *ir.Message) { h(*message) })
		},
			func(doc *ir.Document) any { return doc.Messages["m/a"] }},
		{"auth scheme", func(editor *ir.Editor, h func(any)) {
			editor.UpdateAuthScheme("a/a", func(a *ir.AuthScheme) { h(*a) })
		}, func(doc *ir.Document) any { return doc.Auth["a/a"] }},
		{"document", func(editor *ir.Editor, h func(any)) {
			editor.UpdateDocument(func(document *ir.Document) { h(*document) })
		},
			func(doc *ir.Document) any {
				own := *doc
				own.Services, own.Types, own.Servers, own.Channels, own.Messages, own.Auth = nil, nil, nil, nil, nil, nil
				return own
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc := wholeDoc(t, raw)
			var (
				copied   any
				original = references(tt.node(doc))
			)
			editor := ir.NewEditor(doc)
			tt.update(editor, func(node any) {
				copied = node
				require.NotEmpty(t, original)
				for addr, path := range references(node) {
					if at, shared := original[addr]; shared {
						t.Errorf("the copy's %s is the node's %s", path, at)
					}
				}
			})
			_, diags := editor.Finish()

			require.Empty(t, diags)
			assert.Empty(t, cmp.Diff(tt.node(doc), copied), "the copy differs from the node")
		})
	}
}

// wholeDoc returns a document with every field of each node filled, the nodes
// at the IDs TestEditor_UpdateCopiesEveryNodeWhole updates, each node holding
// raw as what it leaves unmodeled.
func wholeDoc(t *testing.T, raw ir.Unmodeled) *ir.Document {
	t.Helper()
	doc := &ir.Document{}
	irtest.Fill(t, doc)
	doc.Unmodeled = raw
	svc := &doc.Services[0]
	svc.ID, svc.Unmodeled = "service/a", raw
	group := &svc.Groups[0]
	group.ID, group.Unmodeled, group.Groups = "operation-group/a", raw, nil
	operation := &group.Operations[0]
	operation.ID, operation.Unmodeled = "o/a", raw
	operation.Examples = append(operation.Examples, ir.Example{Value: &ir.Value{Kind: ir.ValueBytes, Bytes: []byte("raw")}})
	for serverID, server := range doc.Servers {
		delete(doc.Servers, serverID)
		server.ID, server.Unmodeled = "v/a", raw
		doc.Servers["v/a"] = server
	}
	for channelID, channel := range doc.Channels {
		delete(doc.Channels, channelID)
		channel.ID, channel.Unmodeled = "c/a", raw
		doc.Channels["c/a"] = channel
	}
	for messageID, message := range doc.Messages {
		delete(doc.Messages, messageID)
		message.ID, message.Unmodeled = "m/a", raw
		doc.Messages["m/a"] = message
	}
	for authID, a := range doc.Auth {
		delete(doc.Auth, authID)
		a.ID, a.Unmodeled = "a/a", raw
		doc.Auth["a/a"] = a
	}
	return doc
}

// TestEditor_UpdateKeepsAliasingAndEndsACycle pins that the copy shares one
// copy wherever the node shares one pointer, map or slice, keeps slices of two
// lengths over one array apart, and copies a value containing itself, as a
// compiler bug could build, into the same cycle rather than recursing until the
// depth cap refuses it.
func TestEditor_UpdateKeepsAliasingAndEndsACycle(t *testing.T) {
	t.Parallel()
	shared := &ir.Value{Kind: ir.ValueString, String: "shared"}
	list := []ir.Value{{Kind: ir.ValueString, String: "listed"}}
	extensions := ir.Unmodeled{"x-a": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`1`)}}
	constructor := &ir.ConstructorValue{Scalar: "type/s", Name: "now"}
	constructor.Args = []ir.Value{{Kind: ir.ValueConstructor, Constructor: constructor}}
	base := []string{"a", "b", "c"}
	node := &ir.Scalar{ID: "type/s", Tags: base[:2], Namespace: base[:3], Examples: []ir.Example{
		{Name: "a", Value: shared, Input: &ir.ScenarioInput{Body: &ir.Value{Kind: ir.ValueList, List: list}}, Unmodeled: extensions},
		{Name: "b", Value: shared, Input: &ir.ScenarioInput{Body: &ir.Value{Kind: ir.ValueList, List: list}}, Unmodeled: extensions},
		{Name: "c", Value: &ir.Value{Kind: ir.ValueConstructor, Constructor: constructor}},
	}}

	cp, ok := updatedCopy(t, node).(*ir.Scalar)

	require.True(t, ok)
	examples := cp.Examples
	assert.Same(t, examples[0].Value, examples[1].Value, "one shared pointer, one shared copy")
	assert.NotSame(t, shared, examples[0].Value)
	assert.Same(t, &examples[0].Input.Body.List[0], &examples[1].Input.Body.List[0], "one shared slice, one shared copy")
	assert.NotSame(t, &list[0], &examples[0].Input.Body.List[0])
	assert.Equal(t, reflect.ValueOf(examples[0].Unmodeled).Pointer(), reflect.ValueOf(examples[1].Unmodeled).Pointer(),
		"one shared map, one shared copy")
	assert.NotEqual(t, reflect.ValueOf(extensions).Pointer(), reflect.ValueOf(examples[0].Unmodeled).Pointer())
	assert.Equal(t, []string{"a", "b"}, cp.Tags, "two lengths over one array are two slices")
	assert.Equal(t, []string{"a", "b", "c"}, cp.Namespace)
	assert.NotSame(t, &base[0], &cp.Tags[0])
	copied := examples[2].Value.Constructor
	assert.NotSame(t, constructor, copied)
	assert.Same(t, copied, copied.Args[0].Constructor, "the cycle comes out as the same cycle")
}

// nestedValue returns a list value nested depth lists deep.
func nestedValue(depth int) *ir.Value {
	value := &ir.Value{Kind: ir.ValueString, String: "leaf"}
	for range depth {
		value = &ir.Value{Kind: ir.ValueList, List: []ir.Value{*value}}
	}
	return value
}

// TestEditor_UpdateRefusesANodeTooDeepToCopy pins the copy's bound: a node
// with a step past ir.MaxWalkDepth is refused and left as it was, and one whose
// deepest step lands on the cap is copied.
func TestEditor_UpdateRefusesANodeTooDeepToCopy(t *testing.T) {
	t.Parallel()
	// A property's default sits 5 steps below the node, plus 2 a level (a List
	// and its element), and its fields a step further: at onCap levels the
	// deepest step is the cap itself. The walk, stepping into the same fields,
	// is cut at the same depth.
	onCap := (ir.MaxWalkDepth - 6) / 2
	for _, tc := range []struct {
		depth   int
		refused bool
	}{{onCap, false}, {onCap + 1, true}} {
		t.Run(fmt.Sprint(tc.depth), func(t *testing.T) {
			t.Parallel()
			node := &ir.Model{ID: "type/deep",
				Properties: []ir.Property{{ID: "type/deep/p", Default: nestedValue(tc.depth)}}}
			doc := &ir.Document{Types: ir.TypeRegistry{"type/deep": node}}

			editor := ir.NewEditor(doc)
			editor.UpdateType("type/deep", func(typeDef ir.TypeDef) { typeDef.Common().Access = "internal" })
			out, diags := editor.Finish()

			walkCut := ir.WalkDocument(node, "node", ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool { return true }))
			require.Equal(t, tc.refused, walkCut, "the fixture is not on the cap the walk keeps")
			if !tc.refused {
				assert.Empty(t, diags)
				assert.Equal(t, "internal", out.Types["type/deep"].Common().Access)
				return
			}
			assert.Equal(t, []string{fmt.Sprintf(`internal: edit: update rejected: `+
				`"type/deep" nests deeper than %d levels, past what an edit copies`, ir.MaxWalkDepth)},
				refusals(t, diags))
			assert.Same(t, node, out.Types["type/deep"])
		})
	}
}

// ExampleNewEditor removes the types nothing references, as a filter pass
// would: the document it edits keeps them, and the one Finish returns does not.
func ExampleNewEditor() {
	doc := &ir.Document{Types: ir.TypeRegistry{
		"type/kept": &ir.List{ID: "type/kept", ElementType: ir.TypeRef{Target: "type/elem"}},
		"type/elem": &ir.Primitive{ID: "type/elem", PrimitiveKind: ir.PrimitiveString},
		"type/lost": &ir.Any{ID: "type/lost"},
	}}
	referenced := map[ir.TypeID]bool{"type/kept": true} // say an operation names it
	for _, typeDef := range doc.Types {
		for id := range ir.TypeEdges(typeDef) {
			referenced[id] = true
		}
	}

	editor := ir.NewEditor(doc)
	for _, id := range slices.Sorted(maps.Keys(doc.Types)) {
		if !referenced[id] {
			editor.RemoveType(id)
		}
	}
	out, diags := editor.Finish()

	fmt.Println(slices.Sorted(maps.Keys(out.Types)), len(diags))
	fmt.Println(slices.Sorted(maps.Keys(doc.Types)))
	// Output:
	// [type/elem type/kept] 0
	// [type/elem type/kept type/lost]
}

// wireNames returns n wire-name overrides, a map whose entries the copy keeps
// nothing of its own for.
func wireNames(count int) map[string]string {
	names := map[string]string{}
	for i := range count {
		names["format"+strconv.Itoa(i)] = "name"
	}
	return names
}

// editedOnce returns a document holding a model for each entry of ids, with as
// many wire-name overrides as the entry gives, and an edit of it that has
// updated each model once.
func editedOnce(t *testing.T, ids map[ir.TypeID]int) (*ir.Document, *ir.Editor) {
	t.Helper()
	doc := &ir.Document{Types: ir.TypeRegistry{}}
	for id, n := range ids {
		model := &ir.Model{ID: id}
		if n > 0 {
			model.WireNameByFormat = wireNames(n)
		}
		doc.Types[id] = model
	}
	editor := ir.NewEditor(doc)
	for id := range ids {
		editor.UpdateType(id, func(ir.TypeDef) {})
	}
	return doc, editor
}

// updating returns a call updating id in editor, changing nothing.
func updating(editor *ir.Editor, id ir.TypeID) func() {
	return func() { editor.UpdateType(id, func(ir.TypeDef) {}) }
}

// TestEditor_CopiesMapEntriesWithoutAllocatingEach holds a copy's cost per map
// entry at nothing beyond what the copy keeps, here nothing: an edit reads
// entries into storage it keeps, where reflect.MapIter.Key and Value copy each
// into an allocation of its own. Both maps fit one map group, so six more
// entries must cost no more. It is not run in parallel: AllocsPerRun measures
// the process.
func TestEditor_CopiesMapEntriesWithoutAllocatingEach(t *testing.T) {
	_, editor := editedOnce(t, map[ir.TypeID]int{"type/few": 2, "type/many": 8})
	assert.Equal(t, testing.AllocsPerRun(10, updating(editor, "type/few")), testing.AllocsPerRun(10, updating(editor, "type/many")))
	_, diags := editor.Finish()
	assert.Empty(t, diags)
}

// TestEditor_KeepsEntryStorageFromCopyToCopy holds the storage an edit reads
// map entries into to being set up once for the edit, not once for each copy:
// in an edit that has copied before, a node's map costs only its own copy,
// less than in an edit copying for the first time each time. It is not run in
// parallel: AllocsPerRun measures the process.
func TestEditor_KeepsEntryStorageFromCopyToCopy(t *testing.T) {
	ids := map[ir.TypeID]int{"type/plain": 0, "type/mapped": 8}
	doc, editor := editedOnce(t, ids)
	kept := testing.AllocsPerRun(10, updating(editor, "type/mapped")) - testing.AllocsPerRun(10, updating(editor, "type/plain"))
	afresh := func(id ir.TypeID) func() {
		return func() { ir.NewEditor(doc).UpdateType(id, func(ir.TypeDef) {}) }
	}
	first := testing.AllocsPerRun(10, afresh("type/mapped")) - testing.AllocsPerRun(10, afresh("type/plain"))
	assert.Less(t, kept, first, "an edit that has copied a map before sets up nothing for the next")
}
