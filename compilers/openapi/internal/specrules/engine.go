// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// MaxDepth bounds how many objects deep the check descends. Each object it
// descends into is a mapping nested below the one holding it, and the
// pre-parse scan admits no document nested past 1,024 levels with its aliases
// expanded (treescan.MaxNesting, to which a test of the load phase holds this), so
// the bound stops the check of no document the compiler admits.
const MaxDepth = 1024

// Locator returns the provenance of the source position at a pointer.
type Locator func(pointer jsontext.Pointer) ir.Provenance

// Options configures one check.
type Options struct {
	// Locate places a finding in the source. Unset, findings carry no
	// position.
	Locate Locator
	// OnObjectVisited, when set, is told each mapping read as an object of a kind and
	// not as a Reference Object taking its place. The node is the
	// mapping itself, its aliases followed.
	OnObjectVisited func(kind Kind, node *yaml.Node)
	// Skip, when set, is asked of each mapping about to be read as an object
	// of a kind, its aliases followed; one it answers true for is not read, so
	// a caller handing it what OnObjectVisited recorded reads each (node, kind) once.
	Skip func(kind Kind, node *yaml.Node) bool
	// OnValueValidated, when set, is told each value the check refuses as the wrong type
	// where it is written (a value with none of the shapes its field admits, or
	// no mapping where an object belongs; never a null), with refused true, and
	// each value it accepts inside a frame an alias, an anchor or a `<<` merge
	// shares, with refused false. The node is the value, its alias followed.
	OnValueValidated func(node *yaml.Node, refused bool)
	// Referenced, when set, is told each mapping read as a Reference Object
	// taking the place of an object of kind, its aliases followed.
	Referenced func(kind Kind, node *yaml.Node)
	// SchemaRulesAtRoot, when set, returns the rows the schema at a pointer, Root
	// included, is read with where it roots a dialect of its own, which
	// sit over DefaultSchemaRules and the rows of a schema holding it.
	SchemaRulesAtRoot func(at jsontext.Pointer) (SchemaRules, bool)
	// OnDeferredSchema, when set, is handed each Schema Object no schema holds, which
	// the check then does not read: the rows it is read with are not known
	// yet. CheckPending reads them once they are.
	OnDeferredSchema func(Pending)
	// Root is the pointer the root is read at in the document Locate answers
	// in, empty for that document's own root.
	Root jsontext.Pointer
	// DefaultSchemaRules is the rows a Schema Object no schema holds is read with, its
	// document's; one a schema holds reads the rows of the schema holding
	// it. The zero SchemaRules are the declared minor's own.
	DefaultSchemaRules SchemaRules
	// Budget bounds the work: how many objects, entries and items a check
	// reads. Unset, it is unbounded, as the zero budget.Limit is.
	Budget budget.Limit
	// Shared, when set, reads the root as an object other places may read as
	// other kinds, so OnValueValidated is told every value the check accepts, not only
	// those an alias, an anchor or a `<<` merge shares.
	Shared bool
	// Start is the kind of the object the root node is. Unset, the root is
	// the OpenAPI Object.
	Start Kind
	// AnnotateReadPointer, when set, has a finding Locate places elsewhere than the
	// pointer it was read at, through an alias or a merge key, name that
	// pointer, under Root.
	AnnotateReadPointer bool
}

// Pending is a Schema Object a check handed back unread (Options.OnDeferredSchema): where
// it is read and how deep, so CheckPending reads it as the check would have.
type Pending struct {
	at    objectToCheck
	ptr   jsontext.Pointer
	depth int
}

// Checker judges documents against the table.
type Checker struct{ spec Spec }

// NewChecker returns a Checker over the table.
func NewChecker() Checker { return Checker{spec: Table()} }

// Spec returns the table c judges against, which the load phase reads a
// document's Schema Object rows from (Spec.SchemaRules) without building it
// again.
func (c Checker) Spec() Spec { return c.spec }

// Check judges the tree root, an object of the kind Options.Start names, as an
// OpenAPI document declaring version, and returns what it finds. A version the
// table does not cover is held to nothing. Findings come in a fixed order: one
// object after another, its fields as the table lists them, then its patterned
// keys, then its rules.
func (c Checker) Check(ctx context.Context, root *yaml.Node, declared string, opts Options) []ir.Diagnostic {
	check, ok := c.newWalker(ctx, declared, opts)
	if !ok {
		return nil
	}
	start := opts.Start
	if start == 0 {
		start = Document
	}
	check.root = yamltree.DocumentRoot(root)
	check.object(objectToCheck{kind: start, node: check.root, shared: opts.Shared}, 0)
	reportPathNotReturned(&check.reporter, &check.path, check.minor, 0)
	return check.diags
}

// CheckPending judges each Schema Object a check handed back unread
// (Options.OnDeferredSchema), in the order given, as that check would have read it, with
// opts' rows. One walk reads them all, so a node two of them mount draws one
// finding and one budget bounds them.
func (c Checker) CheckPending(ctx context.Context, pending []Pending, declared string, opts Options) []ir.Diagnostic {
	opts.OnDeferredSchema = nil
	check, ok := c.newWalker(ctx, declared, opts)
	if !ok {
		return nil
	}
	for _, pendingItem := range pending {
		if check.stopped {
			break
		}
		check.path.Reset(pendingItem.ptr)
		check.object(pendingItem.at, pendingItem.depth)
		reportPathNotReturned(&check.reporter, &check.path, check.minor, len(pendingItem.ptr))
	}
	return check.diags
}

// newWalker starts a check of a document declaring declared under opts, and is
// false for a version the table does not cover.
func (c Checker) newWalker(ctx context.Context, declared string, opts Options) (*walker, bool) {
	minor, ok := ParseMinor(declared)
	if !ok {
		return nil, false
	}
	check := &walker{ctx: ctx, spec: c.spec, minor: minor, view: yamltree.New(), work: budget.New(opts.Budget)}
	check.locate, check.declared, check.seen, check.rows = opts.Locate, declared, opts.OnObjectVisited, opts.DefaultSchemaRules
	check.readAt, check.rootAt, check.said = opts.AnnotateReadPointer, opts.Root, map[ir.DiagnosticKey]saying{}
	check.rootRows, check.later, check.judged, check.referenced = opts.SchemaRulesAtRoot, opts.OnDeferredSchema, opts.OnValueValidated, opts.Referenced
	check.skip = opts.Skip
	if check.rows.rows == nil {
		check.rows, _ = c.spec.SchemaRules(declared, "")
	}
	if check.locate == nil {
		check.locate = func(jsontext.Pointer) ir.Provenance { return ir.Provenance{} }
	}
	return check, true
}

// walker is one check in progress. It holds the context the check runs under
// for object and charge, which every read asks first: a check stops reading
// once its context is done, as it stops at its budget, with no diagnostic,
// since what stopped it is no finding about the document. Nor is anything
// after it: every loop that descends, pushes onto the path, reports or hands
// back something leaves once cancelled, and deferred or skipped objects ask
// the context before invoking their callbacks, where after the budget a walk
// goes on judging what it holds open.
type walker struct {
	ctx        context.Context
	spec       Spec
	view       *yamltree.View
	root       *yaml.Node
	seen       func(Kind, *yaml.Node)
	judged     func(*yaml.Node, bool)
	referenced func(Kind, *yaml.Node)
	skip       func(Kind, *yaml.Node) bool
	// rows is the rows a Schema Object no schema holds is read with
	// (Options.DefaultSchemaRules), rootRows those of a dialect root (Options.SchemaRulesAtRoot),
	// and later what is handed a schema left unread (Options.OnDeferredSchema).
	rows     SchemaRules
	rootRows func(jsontext.Pointer) (SchemaRules, bool)
	later    func(Pending)
	// path is the position being read, relative to Options.Root: a descent
	// pushes its token and pops back after, and a finding spells it where it
	// is made, so a position read and found sound spells no pointer.
	path jsonpointer.Path
	reporter
	work      budget.Counter
	minor     Minor
	stopped   bool
	cancelled bool
}

// objectToCheck is an object to read at the walk's path: its kind, node, the
// key its parent holds it under, and the kind of that parent, zero at the root.
// rows is the rows of the schema holding it, where one does, and shared says
// its parent's frame is shared (frame.shared).
type objectToCheck struct {
	node   *yaml.Node
	held   string
	rows   SchemaRules
	kind   Kind
	in     Kind
	shared bool
}

// frame is a mapping read as an object, how deep it is, and for a Schema
// Object the rows it is read with, which its object is. booleans reports that
// true and false are the schemas its fields hold: by its rows for a
// Schema Object, which decides for those it holds, else by its minor, where
// the rows a schema is read with have the last word (shapeOf). where,
// unless empty, names what a finding about it holds it to in place of its
// minor.
type frame struct {
	obj      Object
	at       objectToCheck
	pairs    []yamltree.Pair
	byKey    map[string]*yaml.Node
	rows     SchemaRules
	where    string
	depth    int
	booleans bool
	// shared says another place may read what f holds: its parent's frame is
	// shared, or its node is an alias, anchored, or writes a `<<` key.
	shared bool
}

// sharedNode reports whether another place may read node: it is an alias, or
// the node it names is anchored.
func sharedNode(node *yaml.Node) bool {
	if node == nil {
		return false
	}
	return node.Kind == yaml.AliasNode || yamltree.Deref(node).Anchor != ""
}

// writesMerge reports whether the mapping node writes a `<<` key, whose sources
// another mapping may merge too.
func writesMerge(node *yaml.Node) bool {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if yamltree.IsMergeKey(node.Content[i]) {
			return true
		}
	}
	return false
}

// refuse tells Options.OnValueValidated that node, the value a field holds, is refused
// as the wrong type where it is written, unless it is a null, which every
// reader already takes for the field left out.
func (w *walker) refuse(node *yaml.Node) {
	if w.judged != nil && node != nil && !isNull(node) {
		w.judged(node, true)
	}
}

// accept tells Options.OnValueValidated that node, its alias followed, is accepted, when
// another place may read it too: a place that reads a node as well-typed keeps
// it as written whatever another refuses.
func (w *walker) accept(shared bool, node *yaml.Node) {
	if w.judged != nil && shared && node != nil {
		w.judged(node, false)
	}
}

// in names what a finding about f holds it to: the dialect a JSON Schema
// draft's rows read, else the minor minor, or what where names.
func (f frame) in(minor Minor) string {
	if f.where != "" {
		return f.where
	}
	return "OpenAPI " + minor.String()
}

// spend charges one unit of work and reports whether the walk may go on. The
// first time the depth or the budget runs out it says so, an error as any
// crossed budget is, and stops reading. Its callers (object and charge) have
// already checked stopped and the context.
func (w *walker) spend(depth int) bool {
	if depth <= MaxDepth && w.work.Spend(1) {
		return true
	}
	w.stopped = true
	w.diags = append(w.diags, diag.Newf(ir.SeverityError, diag.BudgetExceeded, w.locate(w.path.Pointer()),
		"the OpenAPI %s check stopped at this depth or work budget; what lies below is unchecked", w.minor))
	return false
}

// charge checks stopped and the context, then spends one unit of work at
// depth (spend), reporting whether a raw value walk may go on.
func (w *walker) charge(depth int) bool {
	if w.stopped {
		return false
	}
	if w.ctx.Err() != nil {
		w.stopped, w.cancelled = true, true
		return false
	}
	return w.spend(depth)
}

// reportPathNotReturned reports a broken invariant where path is not back at
// start, the mark it began at: a descent that did not pop back would have
// placed each later finding below where it was read.
func reportPathNotReturned(out *reporter, path *jsonpointer.Path, minor Minor, start int) {
	if path.Mark() == start {
		return
	}
	at := path.Pointer()
	out.add(diag.Newf(ir.SeverityError, diag.InternalInvariant, out.locate(at),
		"the OpenAPI %s check ended its walk at %q, not where it began", minor, at), at)
}

// object checks the mapping target holds as an object of its kind, and what
// lies below it.
func (w *walker) object(target objectToCheck, depth int) {
	obj, ok := w.spec.object(target.kind)
	node := yamltree.Deref(target.node)
	if !ok || node == nil {
		return
	}
	if w.stopped {
		return
	}
	if w.ctx.Err() != nil {
		w.stopped, w.cancelled = true, true
		return
	}
	if target.kind == Schema && target.in != Schema && w.later != nil {
		w.later(Pending{at: target, ptr: w.path.Pointer(), depth: depth})
		return
	}
	if w.skip != nil && node.Kind == yaml.MappingNode && w.skip(target.kind, node) {
		return
	}
	if !w.spend(depth) {
		return
	}
	current := frame{obj: obj, at: target, depth: depth, booleans: w.spec.booleanHeld(Schema, w.minor),
		shared: target.shared || sharedNode(target.node)}
	if target.kind == Schema {
		current.rows = w.rowsAt(target)
		current.obj, current.booleans = current.rows.rows.object, current.rows.Booleans()
		if current.rows.rows.draft {
			current.where = "this schema's dialect"
		}
	}
	if node.Kind != yaml.MappingNode {
		w.notMapping(current, node)
		return
	}
	current = frameOf(current, node, w.view)
	current.shared = current.shared || writesMerge(node)
	w.accept(current.shared, node)
	w.repeated(node, obj.Name)
	if w.reference(current, depth) {
		return
	}
	if w.seen != nil {
		w.seen(target.kind, node)
	}
	w.fields(current, depth)
	w.patterned(current, depth)
	if w.cancelled {
		return
	}
	w.unknown(current)
	rawKeys(w, current, depth)
	w.rules(current)
}

// rawKeys reads for repeated keys the value of each key current's object
// reads as no field and the lowering keeps verbatim: an extension, and a key
// the object defines at no minor, which unknown reports. An object taking
// patterned keys reads each other key as an entry, as a schema reads a keyword
// its dialect added later as a field.
func rawKeys(check *walker, current frame, depth int) {
	_, patterned := current.obj.patternAt(check.minor)
	for _, pair := range current.pairs {
		if check.cancelled {
			return
		}
		extension := strings.HasPrefix(pair.Key, "x-") && current.obj.Extensible
		if !extension && (patterned || current.defines(pair.Key)) {
			continue
		}
		if _, later := current.addedLater(pair.Key, check.minor); later {
			continue
		}
		mark := check.path.Push(pair.Key)
		rawRepeats(check, pair.Val, depth+1)
		check.path.Pop(mark)
	}
}

// unknown reports each key current's mapping writes that its object neither
// defines at any minor nor admits: no field, no patterned key, no x- extension.
// A Schema Object's keywords are its dialect's, and an object taking patterned
// keys at the declared minor admits every key, so neither is judged here. A key
// merged through `<<` is placed where it is written, as every field is.
func (w *walker) unknown(current frame) {
	if current.rows.rows != nil {
		return
	}
	if _, patterned := current.obj.patternAt(w.minor); patterned {
		return
	}
	places := newKeyPlacer(w, current.at.node)
	for _, pair := range current.pairs {
		if current.defines(pair.Key) || (current.obj.Extensible && strings.HasPrefix(pair.Key, "x-")) {
			continue
		}
		message := fmt.Sprintf("key %q is not defined by the %s it is written on and is not an x- extension",
			pair.Key, current.obj.Name)
		if current.obj.Kind == Reference {
			message = fmt.Sprintf("key %q is written beside a $ref, where the Reference Object defines only $ref, "+
				"summary and description, so OpenAPI ignores it", pair.Key)
		}
		w.add(diag.Newf(ir.SeverityWarning, diag.UnknownObjectKey, places.place(pair.Key), "%s", message),
			w.path.Child(pair.Key))
	}
}

// rowsAt returns the rows the Schema Object target names is read with: a
// dialect root's own (Options.SchemaRulesAtRoot), else those of the schema holding it,
// else its document's (Options.DefaultSchemaRules).
func (w *walker) rowsAt(target objectToCheck) SchemaRules {
	if w.rootRows != nil {
		if rows, root := w.rootRows(w.rootAt + w.path.Pointer()); root && rows.rows != nil {
			return rows
		}
	}
	if target.in == Schema && target.rows.rows != nil {
		return target.rows
	}
	return w.rows
}

// frameOf reads node, a mapping, as the object current is.
func frameOf(current frame, node *yaml.Node, view *yamltree.View) frame {
	current.pairs = view.MappingPairs(node)
	current.byKey = make(map[string]*yaml.Node, len(current.pairs))
	for _, pair := range current.pairs {
		current.byKey[pair.Key] = pair.Val
	}
	return current
}

// notMapping reports a node that is no mapping where current's kind needs
// one, unless the kind admits a boolean there, and tells Options.OnValueValidated which.
func (w *walker) notMapping(current frame, node *yaml.Node) {
	if current.obj.Boolean.Holds(w.minor) && matches(Boolean, node) {
		w.accept(current.shared, node)
		return
	}
	w.refuse(node)
	w.report(ir.SeverityError, classType, w.path.Pointer(), "%s must be an object in %s (%s)", current.obj.Name, current.in(w.minor), current.obj.Name)
}

// reference reads a mapping that writes $ref as a Reference Object where the
// object's kind admits one, and reports whether it did. Its target is checked
// where the target is written. A kind that admits the reference only from a
// later minor draws the later-version warning for the $ref, and one whose
// $ref takes siblings only from a later minor (RefSiblings) draws it for each
// key beside the $ref, which the declared minor ignores and the later one
// applies. Options.Referenced is told of each it reads.
func (w *walker) reference(current frame, depth int) bool {
	if !current.refers() {
		return false
	}
	switch {
	case current.obj.Referenceable.Holds(w.minor):
	case current.obj.Referenceable.Later(w.minor):
		w.laterField(current.obj, "$ref", "", current.obj.Referenceable.Since, w.path.Child("$ref"))
	case current.obj.RefSiblings.Later(w.minor):
		for _, pair := range current.pairs {
			if pair.Key != "$ref" {
				w.laterSibling(current.obj, pair.Key, w.minor, current.obj.RefSiblings.Since, w.path.Child(pair.Key))
			}
		}
		return false
	case current.rows.IgnoresRefFields():
		for _, pair := range current.pairs {
			if readsBesideRef(current.rows, pair.Key) {
				w.ignoredBesideRef(pair.Key, w.path.Child(pair.Key))
			}
		}
		return false
	default:
		return false
	}
	rf := current
	rf.obj = w.spec.must(Reference)
	w.fields(rf, depth)
	w.unknown(rf)
	rawKeys(w, rf, depth)
	if w.cancelled {
		return true
	}
	if w.referenced != nil {
		w.referenced(current.at.kind, yamltree.Deref(current.at.node))
	}
	return true
}

// refers reports whether f writes a $ref, one a Schema Object writes null
// aside, which is read as left out.
func (f frame) refers() bool {
	ref, ok := f.byKey["$ref"]
	return ok && (f.obj.Kind != Schema || !isNull(yamltree.Deref(ref)))
}

// fields checks each field the object defines, and each a later minor, or for
// a Schema Object the dialect the compiler reads natively, added: warned of
// once, bar a key beside a 3.0 schema's $ref, which reference warned of, and
// read as that minor or dialect reads it.
func (w *walker) fields(current frame, depth int) {
	for _, specField := range current.obj.Fields {
		if w.cancelled {
			return
		}
		if !specField.Defined.Holds(w.minor) {
			continue
		}
		node, present := current.byKey[specField.Name]
		if !present {
			w.missing(current, specField)
			continue
		}
		w.value(current, specField, node, depth)
	}
	for _, pair := range current.pairs {
		if w.cancelled {
			return
		}
		specField, ok := current.addedLater(pair.Key, w.minor)
		if !ok {
			continue
		}
		if current.rows.rows == nil {
			w.laterField(current.obj, pair.Key, "", specField.Defined.Since, w.path.Child(pair.Key))
			w.value(current, specField, pair.Val, depth)
			continue
		}
		if !current.refers() || !current.obj.RefSiblings.Later(w.minor) {
			w.laterKeyword(current.rows, pair.Key, current.writesTuple(), w.path.Child(pair.Key))
		}
		w.value(current.asLater(specField, w.minor), specField, pair.Val, depth)
	}
}

// addedLater finds the field named key that f's object does not define and a
// later minor's does, or for a Schema Object, the dialect the compiler reads
// natively (SchemaRules.Later).
func (f frame) addedLater(key string, minor Minor) (Field, bool) {
	if f.rows.rows == nil {
		return f.obj.addedLater(key, minor)
	}
	specField, ok := f.rows.rows.later[key]
	return specField, ok
}

// asLater returns f as it reads specField, a field the dialect the compiler
// reads natively added: true and false are schemas there, as from 3.1, and a
// finding holds it to that dialect's minor. Only specField's row is that
// dialect's: the rules run at the declared minor, so at 3.0 none 3.1 states
// over the field holds, such as prefixItems holding an entry.
func (f frame) asLater(specField Field, minor Minor) frame {
	f.booleans, f.where = true, "OpenAPI "+max(specField.Defined.Since, minor).String()
	return f
}

// writesTuple reports whether the Schema Object f writes its dialect's own
// tuple, an `items` list its rows read as one, beside which a `prefixItems`
// is kept verbatim.
func (f frame) writesTuple() bool {
	items := yamltree.Deref(f.byKey["items"])
	return items != nil && items.Kind == yaml.SequenceNode && f.rows.Takes("items", List)
}

// addedLater finds the field of o named key that only a later minor than minor
// defines, unless a JSON Schema keyword, which the schema lowering reads as it
// finds it.
func (o Object) addedLater(key string, minor Minor) (Field, bool) {
	var found Field
	for _, specField := range o.Fields {
		if specField.Name != key {
			continue
		}
		if specField.Defined.Holds(minor) {
			return Field{}, false
		}
		if specField.Defined.Later(minor) && found.Name == "" {
			found = specField
		}
	}
	return found, found.Name != "" && !found.IsJSONSchemaKeyword
}

// missing reports a required field the object does not write.
func (w *walker) missing(current frame, specField Field) {
	if !specField.Required.Holds(w.minor) || specField.Owner != "" {
		return
	}
	cite := citeFor(specField.Cites, w.minor)
	w.report(ir.SeverityError, classRequired, w.path.Pointer(), "%s field %q is REQUIRED in %s (%s)",
		current.obj.Name, specField.Name, current.in(w.minor), cite.Section)
}

// patterned checks the keys the object admits beside its fixed fields: every
// key that is neither a field nor, where the object takes them, an extension.
func (w *walker) patterned(current frame, depth int) {
	pat, ok := current.obj.patternAt(w.minor)
	if !ok {
		return
	}
	for _, pair := range current.pairs {
		if w.cancelled {
			return
		}
		if current.defines(pair.Key) || (current.obj.Extensible && strings.HasPrefix(pair.Key, "x-")) {
			continue
		}
		if pat.Keys != FormatNone && !ValidFormat(pat.Keys, pair.Key) {
			w.report(ir.SeverityError, classFormat, w.path.Child(pair.Key),
				"%s has the key %q, which must be %s in %s (%s)",
				current.obj.Name, pair.Key, describeFormat(pat.Keys), current.in(w.minor), citeFor(pat.Cites, w.minor).Section)
		}
		specField := Field{Name: pair.Key, Shape: pat.Shape, Of: pat.Of, Defined: Always(), Cites: pat.Cites}
		w.value(current, specField, pair.Val, depth)
	}
}

// patternAt returns the pattern of o that holds at minor minor.
func (o Object) patternAt(minor Minor) (Pattern, bool) {
	for _, entry := range o.Patterned {
		if entry.Span.Holds(minor) {
			return entry, true
		}
	}
	return Pattern{}, false
}

// fieldAt returns the field of o named name that minor minor defines, else the
// first so named, which a later minor added, else the zero Field, whose
// AnyShapeUnchecked shape admits every value.
func (o Object) fieldAt(name string, minor Minor) Field {
	var found Field
	for _, specField := range o.Fields {
		if specField.Name != name {
			continue
		}
		if specField.Defined.Holds(minor) {
			return specField
		}
		if found.Name == "" {
			found = specField
		}
	}
	return found
}

// defines reports whether the object names key as a field at any minor.
func (f frame) defines(key string) bool {
	for _, specField := range f.obj.Fields {
		if specField.Name == key {
			return true
		}
	}
	return false
}

// itemPointer is the pointer of item index of the sequence at ptr.
func itemPointer(ptr jsontext.Pointer, index int) jsontext.Pointer {
	return jsonpointer.Append(ptr, strconv.Itoa(index))
}

// citeFor picks the citation to name for a finding at minor minor: the latest
// one the minor has reached, else the first.
func citeFor(cites []Cite, minor Minor) Cite {
	var best Cite
	for _, cite := range cites {
		if cite.Minor <= minor && cite.Minor >= best.Minor {
			best = cite
		}
	}
	if best.Minor == 0 && len(cites) > 0 {
		return cites[0]
	}
	return best
}
