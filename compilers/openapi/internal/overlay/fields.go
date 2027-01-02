// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package overlay

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// form is the shape of value a fixed field of an overlay object takes.
type form uint8

const (
	formString form = iota
	formBool
	formAny
	formObject
	formList
)

// String names f in a finding.
func (f form) String() string {
	return [...]string{"a string", "a boolean", "any value", "an object", "a list"}[f]
}

// field is one fixed field of an object: its name, its form, the version that
// first defines it, and whether the object must write it.
type field struct {
	name     string
	form     form
	since    version
	required bool
}

// object names an object of the overlay document.
type object uint8

const (
	objOverlay object = iota
	objInfo
	objAction
	objReference
	objComponents
	objReusable
	objFields
)

// fieldsOf returns the fixed fields of overlayObject, as the Overlay
// Specification gives them, each with the version that first defines it. An
// overlay's version and its actions are read apart, since what they refuse is
// said otherwise.
func fieldsOf(overlayObject object) []field {
	switch overlayObject {
	case objOverlay:
		return []field{{"overlay", formString, v10, false}, {"info", formObject, v10, true},
			{"extends", formString, v10, false}, {"actions", formList, v10, false},
			{"$self", formString, v12, false}, {"components", formObject, v12, false}}
	case objInfo:
		return []field{{"title", formString, v10, true}, {"version", formString, v10, true}, {"description", formString, v11, false}}
	case objAction:
		return append([]field{{"target", formString, v10, true}}, fieldsOf(objFields)...)
	case objReference:
		return []field{{"$ref", formString, v12, true}, {"target", formString, v12, true}, {"description", formString, v12, false}}
	case objComponents:
		return []field{{"actions", formObject, v12, false}}
	case objReusable:
		return []field{{"description", formString, v12, false}, {"fields", formObject, v12, false}}
	default:
		return []field{{"description", formString, v10, false}, {"update", formAny, v10, false},
			{"remove", formBool, v10, false}, {"copy", formString, v11, false}}
	}
}

// fieldOf returns the field of overlayObject named name, and whether overlayObject
// has one.
func fieldOf(overlayObject object, name string) (field, bool) {
	for _, field := range fieldsOf(overlayObject) {
		if field.name == name {
			return field, true
		}
	}
	return field{}, false
}

// fits reports whether node, a field's value with its alias followed, takes
// form expectedForm, reading a scalar as the compiler reads one: a timestamp is
// the string it spells.
func fits(node *yaml.Node, expectedForm form) bool {
	switch expectedForm {
	case formAny:
		return node != nil
	case formObject:
		return node != nil && node.Kind == yaml.MappingNode
	case formList:
		return node != nil && node.Kind == yaml.SequenceNode
	default:
	}
	scalar, err := value.Classify(node)
	if err != nil {
		return false
	}
	if expectedForm == formBool {
		return scalar.Kind == value.ScalarBool
	}
	return scalar.Kind == value.ScalarString || scalar.Kind == value.ScalarTimestamp
}

// isTrue reports whether node is the boolean true.
func isTrue(node *yaml.Node) bool {
	scalar, err := value.Classify(node)
	return err == nil && scalar.Kind == value.ScalarBool && scalar.Bool
}

// reader reads one overlay document by the fields its version defines,
// collecting what it finds.
type reader struct {
	view     *yamltree.View
	declared string
	diags    []ir.Diagnostic
	at       ir.Provenance
	version  version
}

// invalid records an openapi/invalid-overlay error at the pointer at of the
// overlay document.
func (r *reader) invalid(at jsontext.Pointer, format string, args ...any) {
	r.diags = append(r.diags, diag.Newf(ir.SeverityError, diag.InvalidOverlay,
		ir.Provenance{Source: r.at.Source, Pointer: at}, "invalid overlay: "+format, args...))
}

// object reads node, at the pointer at, as the object overlayObject, named what
// in a finding: each fixed field the version defines in its form, each x- field
// taken as an extension, and any other refused, as is a required field missing.
// It returns the fields written, a field of the wrong form held as nil, and nil
// where node is no object.
func (r *reader) object(node *yaml.Node, at jsontext.Pointer, overlayObject object, what string) map[string]*yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		r.invalid(at, "%s is no object", what)
		return nil
	}
	pairs := r.view.MappingPairs(node)
	if !r.view.Expanded(node) {
		r.invalid(at, "%s merges through `<<` deeper than %d levels", what, yamltree.MergeDepthLimit)
		return nil
	}
	got := map[string]*yaml.Node{}
	for _, pair := range pairs {
		if !strings.HasPrefix(pair.Key, "x-") {
			got[pair.Key] = r.field(overlayObject, what, jsonpointer.Append(at, pair.Key), pair)
		}
	}
	for _, field := range fieldsOf(overlayObject) {
		if _, written := got[field.name]; field.required && field.since <= r.version && !written {
			r.invalid(at, "%s names no %s", what, field.name)
		}
	}
	return got
}

// field returns the value pair writes for a field of overlayObject, or nil,
// refusing it, where overlayObject defines no such field at the version read or
// pair's value is of the wrong form.
func (r *reader) field(overlayObject object, what string, at jsontext.Pointer, pair yamltree.Pair) *yaml.Node {
	field, defined := fieldOf(overlayObject, pair.Key)
	switch {
	case !defined:
		r.invalid(at, "%s sets %q, a field Overlay 1.%d does not define for it", what, pair.Key, r.version)
	case field.since > r.version:
		r.invalid(at, "%s sets %s, which Overlay 1.%d introduced; this overlay declares %s", what, pair.Key, field.since, r.declared)
	case !fits(pair.Val, field.form):
		r.invalid(at, "the %s %s sets is not %s", pair.Key, what, field.form)
	default:
		return pair.Val
	}
	return nil
}

// overlay reads the document's root as an overlay: its version first, which
// decides what the rest may write, then each of its fields.
func (r *reader) overlay(root *yaml.Node) plan {
	if root == nil || root.Kind != yaml.MappingNode {
		r.invalid("", "the document is no object")
		return plan{}
	}
	declared := r.view.ChildByToken(root, "overlay")
	switch {
	case declared == nil:
		r.invalid("", "it declares no overlay version")
		return plan{}
	case !fits(declared, formString):
		r.invalid("/overlay", "its overlay version, %s, is not a string", declared.Value)
		return plan{}
	}
	version, known := versionOf(declared.Value)
	if !known {
		r.invalid("/overlay", "overlay version %q is not one the compiler applies, which are 1.0.x, 1.1.x and 1.2.x", declared.Value)
		return plan{}
	}
	r.version, r.declared = version, declared.Value
	fields := r.object(root, "", objOverlay, "the overlay")
	if info := fields["info"]; info != nil {
		r.object(info, "/info", objInfo, "the info object")
	}
	overlayPlan := plan{at: r.at, declared: declared.Value, version: version, selfURI: r.uri(fields, "$self", v12)}
	r.uri(fields, "extends", v12)
	reusable := r.components(fields["components"])
	// An actions field of the wrong form is refused where it is read (field),
	// which says all that its list holding no action would say again.
	if actions, written := fields["actions"]; actions != nil || !written {
		overlayPlan.actions = r.actions(actions, reusable)
	}
	return overlayPlan
}

// uri reads the field name as a URI reference, which from version noFragment
// on holds no fragment, and returns it as written.
func (r *reader) uri(fields map[string]*yaml.Node, name string, noFragment version) string {
	node := fields[name]
	if node == nil {
		return ""
	}
	at := jsonpointer.Append("", name)
	if _, err := url.Parse(node.Value); err != nil {
		r.invalid(at, "%s %q is no URI reference", name, node.Value)
		return ""
	}
	if r.version >= noFragment && strings.Contains(node.Value, "#") {
		r.invalid(at, "%s %q holds a fragment, which Overlay 1.2 does not admit", name, node.Value)
		return ""
	}
	return node.Value
}

// components reads the components object and returns the fields of each
// reusable action it declares, by key.
func (r *reader) components(node *yaml.Node) map[string]map[string]*yaml.Node {
	if node == nil {
		return nil
	}
	actions := r.object(node, "/components", objComponents, "the components object")["actions"]
	if actions == nil {
		return nil
	}
	out := map[string]map[string]*yaml.Node{}
	for _, pair := range r.view.MappingPairs(actions) {
		at := jsonpointer.Append(jsontext.Pointer("/components/actions"), pair.Key)
		what := fmt.Sprintf("reusable action %q", pair.Key)
		fields := map[string]*yaml.Node{}
		if fieldsNode := r.object(pair.Val, at, objReusable, what)["fields"]; fieldsNode != nil {
			fields = r.object(fieldsNode, jsonpointer.Append(at, "fields"), objFields, "the fields of "+what)
		}
		out[pair.Key] = fields
	}
	return out
}

// actions reads the list of actions, at least one, each an action or, in an
// Overlay 1.2 document, a reference to a reusable action.
func (r *reader) actions(node *yaml.Node, reusable map[string]map[string]*yaml.Node) []action {
	if node == nil || len(node.Content) == 0 {
		r.invalid("", "it holds no action")
		return nil
	}
	out := make([]action, len(node.Content))
	for i, entry := range node.Content {
		out[i] = r.action(i, len(node.Content), yamltree.Deref(entry), reusable)
	}
	return out
}

// action reads the action at index i of of, and its selectors.
func (r *reader) action(i, of int, node *yaml.Node, reusable map[string]map[string]*yaml.Node) action {
	at := jsontext.Pointer("/actions/" + strconv.Itoa(i))
	a := action{index: i, of: of, overlay: ir.Provenance{Source: r.at.Source, Pointer: at}}
	what := fmt.Sprintf("action %d of %d", i+1, of)
	var fields map[string]*yaml.Node
	if r.version == v12 && node != nil && node.Kind == yaml.MappingNode && r.view.ChildByToken(node, "$ref") != nil {
		fields = r.reference(node, at, what, reusable)
	} else {
		fields = r.object(node, at, objAction, what)
	}
	if target := fields["target"]; target != nil {
		a.target = target.Value
	}
	a.kind = kindOf(fields)
	if a.kind == kindUpdate {
		a.payload = fields["update"]
	}
	if a.kind == kindUpdate && fields["copy"] != nil {
		r.diags = append(r.diags, diag.Newf(ir.SeverityError, diag.OverlayFailed, a.overlay,
			"%s sets both update and copy, and the specification gives each no effect beside the other; "+
				"write one of them", a.label()))
	}
	r.selectors(&a, fields)
	r.diags = append(r.diags, idleFields(a, fields)...)
	return a
}

// selectors reads a's target and copy selectors as RFC 9535 queries.
func (r *reader) selectors(a *action, fields map[string]*yaml.Node) {
	var found []ir.Diagnostic
	if fields["target"] != nil {
		a.targets, found = readSelector(*a, "target", a.target)
		r.diags = append(r.diags, found...)
	}
	if node := fields["copy"]; node != nil {
		a.sources, found = readSelector(*a, "copy", node.Value)
		r.diags = append(r.diags, found...)
	}
}

// reference reads a Reusable Action Reference: its $ref names an entry of
// components.actions by a JSON pointer in the document's own fragment, and
// the action it names is that entry's fields at the reference's own
// target. A description, the reference's or the entry's, has no effect.
func (r *reader) reference(node *yaml.Node, at jsontext.Pointer, what string, reusable map[string]map[string]*yaml.Node,
) map[string]*yaml.Node {
	ref := r.object(node, at, objReference, what)
	text := ref["$ref"]
	if text == nil {
		return nil
	}
	key, ok := componentKey(text.Value)
	fields, found := reusable[key]
	if !ok || !found {
		r.invalid(jsonpointer.Append(at, "$ref"), "%s refers to %q, which names no reusable action of this document's "+
			"components.actions", what, text.Value)
		return nil
	}
	out := maps.Clone(fields)
	out["target"] = ref["target"]
	return out
}

// componentKey returns the key of components.actions the reference ref names,
// `#/components/actions/<key>` with the key escaped as RFC 6901 escapes a
// token, and whether it names one.
func componentKey(ref string) (string, bool) {
	u, err := url.Parse(ref)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path != "" || u.Opaque != "" || u.RawQuery != "" {
		return "", false
	}
	token, named := strings.CutPrefix(u.Fragment, "/components/actions/")
	if !named || strings.Contains(token, "/") {
		return "", false
	}
	if strings.Count(token, "~") != strings.Count(token, "~0")+strings.Count(token, "~1") {
		return "", false
	}
	// token holds no '/', so it is the last token of the pointer it spells.
	return jsontext.Pointer(token).LastToken(), true
}
