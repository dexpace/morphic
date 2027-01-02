// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// code applies a rule written in Go. A name the engine does not know is a
// table error, reported as one.
func (r ruler) code(rule Rule) {
	switch rule.Name {
	case "tag-parents":
		tagParents(r, rule)
	case "path-template-parameters":
		templateParameters(r, rule)
	case "path-templates-distinct":
		distinctTemplates(r, rule)
	case "server-url-template":
		serverTemplate(r, rule)
	case "server-url-variables":
		serverVariables(r, rule)
	case "server-url-parts":
		serverURLParts(r, rule)
	case "additional-operations-methods":
		additionalMethods(r, rule)
	case "encoding-applies":
		encodingApplies(r, rule)
	case "nullable-applies":
		nullableApplies(r, rule)
	case "dependent-required":
		dependentRequired(r, rule)
	case "vocabulary":
		vocabulary(r, rule)
	case "dependencies":
		dependencies(r, rule)
	default:
		at := r.w.path.Pointer()
		r.w.add(diag.Newf(ir.SeverityError, diag.InternalInvariant, r.w.locate(at),
			"the %s names the rule %q, which the engine does not implement", r.f.obj.Name, rule.Name), at)
	}
}

// standardMethods are the methods a Path Item Object has a field for.
func standardMethods() []string {
	return []string{"get", "put", "post", "delete", "options", "head", "patch", "trace", "query"}
}

// tagParents reports a tag whose parent no tag declares, and a tag nested under
// itself through its parents. A name declared twice is nested as its first
// declaration says, as the lowering groups it.
func tagParents(evaluator ruler, rule Rule) {
	list := yamltree.Deref(evaluator.f.byKey["tags"])
	if list == nil || list.Kind != yaml.SequenceNode {
		return
	}
	var names []string
	parent := map[string]string{}
	declared := map[string]bool{}
	for _, item := range list.Content {
		kv := evaluator.keysOf(item)
		name, ok := yamltree.ScalarText(kv["name"])
		if !ok || declared[name] {
			continue
		}
		declared[name] = true
		names = append(names, name)
		if up, ok := yamltree.ScalarText(kv["parent"]); ok {
			parent[name] = up
		}
	}
	onCycle := cycles(names, parent)
	for i, item := range list.Content {
		kv := evaluator.keysOf(item)
		name, named := yamltree.ScalarText(kv["name"])
		up, nested := yamltree.ScalarText(kv["parent"])
		switch {
		case !named || !nested:
		case !declared[up]:
			evaluator.fail(rule, classReference, evaluator.w.path.Child("tags", strconv.Itoa(i), "parent"),
				"tag "+quote(name)+" is nested under "+quote(up)+", which no tag declares")
		case parent[name] == up && onCycle[name]:
			evaluator.fail(rule, classCircular, evaluator.w.path.Child("tags", strconv.Itoa(i), "parent"),
				"tag "+quote(name)+" is nested under itself through its parents")
		}
	}
}

// cycles returns the names that following parents from leads back to. A walk
// stops at a name an earlier walk reached, so each name is stepped through
// once, and the work is linear in the names however long a chain or cycle is.
func cycles(names []string, parent map[string]string) map[string]bool {
	on := map[string]bool{}
	done := map[string]bool{}
	for _, start := range names {
		at := map[string]int{}
		var path []string
		name := start
		for range len(names) + 1 {
			if done[name] {
				break
			}
			if idx, seen := at[name]; seen {
				for _, token := range path[idx:] {
					on[token] = true
				}
				break
			}
			at[name] = len(path)
			path = append(path, name)
			up, ok := parent[name]
			if !ok {
				break
			}
			name = up
		}
		for _, token := range path {
			done[token] = true
		}
	}
	return on
}

// quote spells a name in the double quotes a message uses.
func quote(text string) string { return `"` + text + `"` }

// operationAt is one operation of a path item: its node and the key it is
// written under, its method's field or, where extra holds, an entry of
// additionalOperations. The zero operationAt names the path item itself.
type operationAt struct {
	node  *yaml.Node
	key   string
	extra bool
}

// operationsOf lists the operations a path item writes, its own methods and the
// entries of additionalOperations.
func operationsOf(evaluator ruler, item map[string]*yaml.Node) []operationAt {
	var out []operationAt
	for _, method := range standardMethods() {
		if operation, ok := item[method]; ok {
			out = append(out, operationAt{node: operation, key: method})
		}
	}
	for _, pair := range evaluator.w.view.MappingPairs(item["additionalOperations"]) {
		out = append(out, operationAt{node: pair.Val, key: pair.Key, extra: true})
	}
	return out
}

// expressions returns the names of the template expressions of a path, less
// its fragment (fragmentAt), which is no part of the route a request is sent to.
func expressions(path string) []string {
	return braced(path[:fragmentAt(path)])
}

// fragmentAt returns where a path key's fragment begins, or its length where
// it carries none, as the lowering splits one (docs/compilers/openapi.md#path-keys):
// at the first "#" outside a template expression, "{", a name holding no brace,
// then "}", or the first "#" after a "?", which ends the path in a query.
func fragmentAt(path string) int {
	for i := 0; i < len(path); i++ {
		switch path[i] {
		case '#':
			return i
		case '?':
			if at := strings.IndexByte(path[i:], '#'); at >= 0 {
				return i + at
			}
			return len(path)
		case '{':
			if offset := strings.IndexAny(path[i+1:], "{}"); offset > 0 && path[i+1+offset] == '}' {
				i += offset + 1
			}
		}
	}
	return len(path)
}

// braced returns the text of each {group} text writes, up to the first brace no
// group closes.
func braced(text string) []string {
	var out []string
	rest := text
	for {
		_, after, ok := strings.Cut(rest, "{")
		if !ok {
			return out
		}
		name, tail, closed := strings.Cut(after, "}")
		if !closed {
			return out
		}
		out = append(out, name)
		rest = tail
	}
}

// distinctTemplates reports a path that is the same as an earlier one once the
// names of its template expressions are set aside.
func distinctTemplates(evaluator ruler, rule Rule) {
	first := map[string]string{}
	for _, pair := range evaluator.f.pairs {
		if strings.HasPrefix(pair.Key, "x-") {
			continue
		}
		shape := pair.Key
		for _, name := range expressions(pair.Key) {
			shape = strings.Replace(shape, "{"+name+"}", "{}", 1)
		}
		if earlier, dup := first[shape]; dup {
			evaluator.fail(rule, classDuplicate, evaluator.w.path.Child(pair.Key),
				"path "+quote(pair.Key)+" is identical to "+quote(earlier)+" once the template names are set aside")
			continue
		}
		first[shape] = pair.Key
	}
}

// pathParam is a path parameter a parameter list writes: its name, the
// operation holding the list, and the index of its entry in it.
type pathParam struct {
	name      string
	operation operationAt
	index     int
}

// tokens spells the tokens from the Paths Object to pp, written under the path
// key path.
func (pp pathParam) tokens(path string) []string {
	tokens := []string{path}
	switch {
	case pp.operation.extra:
		tokens = append(tokens, "additionalOperations", pp.operation.key)
	case pp.operation.key != "":
		tokens = append(tokens, pp.operation.key)
	}
	return append(tokens, "parameters", strconv.Itoa(pp.index))
}

// paramList is the path parameters a parameter list writes. A parameter the
// document does not let the check read, a $ref to another document or to
// nothing, may be one too, so it answers for any template expression.
type paramList struct {
	found  []pathParam
	unread bool
}

// answers reports whether the list holds a path parameter named name, or
// might.
func (l paramList) answers(name string) bool {
	return l.unread || slices.ContainsFunc(l.found, func(pp pathParam) bool { return pp.name == name })
}

// pathParams reads the path parameters written in list, the parameter list of
// operation, a $ref into the components read there.
func pathParams(evaluator ruler, list *yaml.Node, operation operationAt) paramList {
	node := yamltree.Deref(list)
	if node == nil || node.Kind != yaml.SequenceNode {
		return paramList{}
	}
	var out paramList
	for i, entry := range node.Content {
		kv := evaluator.keysOf(entry)
		if ref, ok := yamltree.ScalarText(kv["$ref"]); ok {
			kv = evaluator.keysOf(localParameter(evaluator, ref))
			if _, again := kv["$ref"]; again || len(kv) == 0 {
				out.unread = true
				continue
			}
		}
		in, _ := yamltree.ScalarText(kv["in"])
		if name, ok := yamltree.ScalarText(kv["name"]); ok && in == "path" {
			out.found = append(out.found, pathParam{name: name, operation: operation, index: i})
		}
	}
	return out
}

// localParameter follows a $ref of the form #/components/parameters/name in the
// document being checked, one hop.
func localParameter(evaluator ruler, ref string) *yaml.Node {
	name, ok := strings.CutPrefix(ref, "#/components/parameters/")
	if !ok || evaluator.w.root == nil || strings.Contains(name, "/") {
		return nil
	}
	name = jsontext.Pointer(name).LastToken() // name holds no '/', so it is the one token
	node := evaluator.w.view.ChildByToken(yamltree.Deref(evaluator.w.root), "components")
	node = evaluator.w.view.ChildByToken(yamltree.Deref(node), "parameters")
	return evaluator.w.view.ChildByToken(yamltree.Deref(node), name)
}

// templateParameters reports a path parameter that names no template expression
// of its path, and a template expression that no path parameter answers: one in
// the path item itself, or one in each of its operations.
func templateParameters(evaluator ruler, rule Rule) {
	for _, pair := range evaluator.f.pairs {
		item := evaluator.keysOf(pair.Val)
		if !strings.HasPrefix(pair.Key, "x-") && len(item) > 0 {
			checkPathItem(evaluator, rule, pair.Key, item)
		}
	}
}

// checkPathItem judges one path item against the template expressions of its
// path. An item with no operation and no parameter has nothing to answer with,
// which the specification allows of an empty item. One that writes a $ref
// shares what the item it names holds with the operations written beside it,
// as the lowering does, so a path parameter there may answer for any of them.
func checkPathItem(evaluator ruler, rule Rule, path string, item map[string]*yaml.Node) {
	exprs := expressions(path)
	shared := pathParams(evaluator, item["parameters"], operationAt{})
	if _, refers := item["$ref"]; refers {
		shared.unread = true
	}
	reportStrayParams(evaluator, rule, path, exprs, shared)
	operations := operationsOf(evaluator, item)
	perOperation := make([]paramList, 0, len(operations))
	for _, operation := range operations {
		own := pathParams(evaluator, evaluator.keysOf(operation.node)["parameters"], operation)
		reportStrayParams(evaluator, rule, path, exprs, own)
		perOperation = append(perOperation, own)
	}
	for _, name := range exprs {
		if unanswered(name, shared, perOperation) {
			evaluator.fail(rule, classReference, evaluator.w.path.Child(path),
				"template expression {"+name+"} of "+quote(path)+" has no path parameter in the path item or in each of its operations")
		}
	}
}

// unanswered reports whether the expression has no path parameter in the path
// item and some operation lacks one too.
func unanswered(name string, shared paramList, perOperation []paramList) bool {
	return !shared.answers(name) && slices.ContainsFunc(perOperation, func(own paramList) bool { return !own.answers(name) })
}

// reportStrayParams reports each path parameter that names none of exprs.
func reportStrayParams(evaluator ruler, rule Rule, path string, exprs []string, params paramList) {
	for _, pp := range params.found {
		if !slices.Contains(exprs, pp.name) {
			evaluator.fail(rule, classReference, evaluator.w.path.Child(pp.tokens(path)...),
				"path parameter "+quote(pp.name)+" matches no template expression of "+quote(path))
		}
	}
}

// serverTemplate reports a server URL that is no template: a brace with no
// partner, an empty variable name, or a variable written twice.
func serverTemplate(evaluator ruler, rule Rule) {
	url, ok := yamltree.ScalarText(evaluator.f.byKey["url"])
	if !ok {
		return
	}
	if fault := templateFault(url); fault != "" {
		evaluator.fail(rule, classSyntax, evaluator.w.path.Child("url"), "field \"url\" "+fault)
	}
}

// serverVariables reports a variable a server URL names in braces that its
// variables map does not define: the URL has nothing to substitute there. A
// group naming no usable variable is the template's fault, not a variable's.
func serverVariables(evaluator ruler, rule Rule) {
	url, ok := yamltree.ScalarText(evaluator.f.byKey["url"])
	if !ok {
		return
	}
	defined := evaluator.keysOf(evaluator.f.byKey["variables"])
	for _, name := range braced(url) {
		if _, ok := defined[name]; !ok && name != "" && !strings.Contains(name, "{") {
			evaluator.fail(rule, classReference, evaluator.w.path.Child("url"),
				"field \"url\" names the variable "+quote(name)+", which variables does not define")
		}
	}
}

// serverURLParts reports a server URL writing a query or a fragment outside
// its variables' braces.
func serverURLParts(evaluator ruler, rule Rule) {
	url, ok := yamltree.ScalarText(evaluator.f.byKey["url"])
	if !ok {
		return
	}
	literal := url
	for _, name := range braced(url) {
		literal = strings.Replace(literal, "{"+name+"}", "", 1)
	}
	if at := strings.IndexAny(literal, "?#"); at >= 0 {
		part := map[byte]string{'?': "a query", '#': "a fragment"}[literal[at]]
		evaluator.fail(rule, classSyntax, evaluator.w.path.Child("url"), "field \"url\" carries "+part)
	}
}

// templateFault says what is wrong with a server URL template, or returns "".
func templateFault(url string) string {
	var seen []string
	rest := url
	for {
		before, after, ok := strings.Cut(rest, "{")
		if strings.Contains(before, "}") {
			return "has a } with no { before it"
		}
		if !ok {
			return ""
		}
		name, tail, closed := strings.Cut(after, "}")
		switch {
		case !closed:
			return "has a { with no } after it"
		case name == "" || strings.Contains(name, "{"):
			return "has a variable with no usable name"
		case slices.Contains(seen, name):
			return "writes the variable " + quote(name) + " more than once"
		}
		seen = append(seen, name)
		rest = tail
	}
}

// additionalMethods reports an additionalOperations entry named for a method
// that has a field of its own.
func additionalMethods(evaluator ruler, rule Rule) {
	for _, pair := range evaluator.w.view.MappingPairs(evaluator.f.byKey["additionalOperations"]) {
		if slices.Contains(standardMethods(), strings.ToLower(pair.Key)) {
			evaluator.fail(rule, classValues, evaluator.w.path.Child("additionalOperations", pair.Key),
				"additionalOperations holds an entry for "+quote(pair.Key)+", which the field "+quote(strings.ToLower(pair.Key))+" defines")
		}
	}
}

// contentOwners are the objects whose content map holds Media Type Objects
// keyed by a media type.
func contentOwners() []Kind { return []Kind{RequestBody, Response, Parameter, Header} }

// encodingApplies warns of an encoding a media type writes where the
// specification gives it no effect: encoding under a key that is no form media
// type, prefixEncoding or itemEncoding under one that is not multipart, and,
// before 3.2, encoding outside a request body. A Media Type Object held under
// any other key, a component's name, names no media type, so it is not judged.
func encodingApplies(evaluator ruler, rule Rule) {
	if !slices.Contains(contentOwners(), evaluator.f.at.in) {
		return
	}
	// RFC 6838 §4.2: names are case-insensitive, and parameters follow a ';'.
	name, _, _ := strings.Cut(evaluator.f.at.held, ";")
	name = strings.ToLower(strings.TrimSpace(name))
	multipart := strings.HasPrefix(name, "multipart/")
	for _, fieldName := range []string{"encoding", "prefixEncoding", "itemEncoding"} {
		if !evaluator.f.writes(fieldName, evaluator.w.minor) {
			continue
		}
		scope := ""
		switch {
		case fieldName == "encoding" && !multipart && name != "application/x-www-form-urlencoded":
			scope = "to multipart and application/x-www-form-urlencoded media types alone"
		case fieldName != "encoding" && !multipart:
			scope = "to multipart media types alone"
		case fieldName == "encoding" && evaluator.w.minor < V32 && evaluator.f.at.in != RequestBody:
			scope = "to request bodies alone"
		}
		if scope != "" {
			evaluator.fail(rule, classNoEffect, evaluator.w.path.Child(fieldName),
				"field "+quote(fieldName)+" has no effect under "+quote(evaluator.f.at.held)+", which the specification applies "+scope)
		}
	}
}

// nullableApplies warns of a `nullable: true` a 3.0 Schema Object writes with no
// `type` beside it, to which the specification applies it, so it has no
// effect, whatever the nullable-inference policy reads
// (docs/compilers/openapi.md#nullable). Beside a `$ref` every key is a later
// minor's construct, warned of as one (walker.reference), so it is left alone
// there.
func nullableApplies(evaluator ruler, rule Rule) {
	node := yamltree.Deref(evaluator.f.byKey["nullable"])
	if node == nil || !matches(Boolean, node) || !strings.EqualFold(node.Value, "true") ||
		evaluator.f.writes("type", evaluator.w.minor) || evaluator.f.writes("$ref", evaluator.w.minor) {
		return
	}
	evaluator.fail(rule, classNoEffect, evaluator.w.path.Child("nullable"),
		`field "nullable" has no effect without a "type" written in the same Schema Object, to which the specification applies it`)
}

// dependentRequired reports an entry of dependentRequired that is no list of
// strings, and a string an entry lists twice: each lists the properties an
// instance holding the entry's key must hold too.
func dependentRequired(evaluator ruler, rule Rule) {
	for _, pair := range evaluator.w.view.MappingPairs(evaluator.f.byKey["dependentRequired"]) {
		list := yamltree.Deref(pair.Val)
		if list == nil || !matches(StringList, list) {
			evaluator.fail(rule, classType, evaluator.w.path.Child("dependentRequired", pair.Key),
				"field \"dependentRequired\" entry "+quote(pair.Key)+" must be a list of strings")
			continue
		}
		item := func(index int) jsontext.Pointer {
			return evaluator.w.path.Child("dependentRequired", pair.Key, strconv.Itoa(index))
		}
		repeats(list, yamltree.ScalarText, func(index, first int, text string) {
			evaluator.fail(rule, classDuplicate, item(index), "field \"dependentRequired\" entry "+quote(pair.Key)+
				" repeats "+quote(text)+" first written at "+string(evaluator.w.placed(item(first))))
		})
	}
}

// vocabulary reports a $vocabulary key that is no URI with a scheme, and a
// value that is no boolean, which says whether the vocabulary is required.
func vocabulary(evaluator ruler, rule Rule) {
	for _, pair := range evaluator.w.view.MappingPairs(evaluator.f.byKey["$vocabulary"]) {
		if !ValidFormat(AbsoluteURI, pair.Key) {
			evaluator.fail(rule, classFormat, evaluator.w.path.Child("$vocabulary", pair.Key),
				"field \"$vocabulary\" has the key "+quote(pair.Key)+", which must be "+describeFormat(AbsoluteURI))
		}
		if node := yamltree.Deref(pair.Val); node == nil || !matches(Boolean, node) {
			evaluator.fail(rule, classType, evaluator.w.path.Child("$vocabulary", pair.Key),
				"field \"$vocabulary\" entry "+quote(pair.Key)+" must be a boolean")
		}
	}
}

// dependencies judges each entry of a JSON Schema draft's `dependencies`: a
// list is held to distinct strings, and to the entries the rule's Min counts,
// any other entry is a schema, read as one, as the binder places it
// (reftable.DialectRule.Dependencies), and one that is neither is reported.
func dependencies(evaluator ruler, rule Rule) {
	for _, pair := range evaluator.w.view.MappingPairs(evaluator.f.byKey["dependencies"]) {
		if evaluator.w.cancelled {
			return
		}
		entry := yamltree.Deref(pair.Val)
		switch {
		case entry != nil && entry.Kind == yaml.SequenceNode:
			propertyDependency(evaluator, rule, pair.Key, entry)
		case entry != nil && (entry.Kind == yaml.MappingNode || evaluator.f.booleans && matches(Boolean, entry)):
			mark := evaluator.w.path.Push("dependencies")
			evaluator.w.path.Push(pair.Key)
			evaluator.w.object(objectToCheck{kind: Schema, node: pair.Val, held: pair.Key, rows: evaluator.f.rows, in: Schema,
				shared: evaluator.f.shared}, evaluator.f.depth+1)
			evaluator.w.path.Pop(mark)
		default:
			evaluator.fail(rule, classType, evaluator.w.path.Child("dependencies", pair.Key),
				"field \"dependencies\" entry "+quote(pair.Key)+" must be a list of strings or a schema")
		}
	}
}

// propertyDependency judges list, the entry of `dependencies` keyed key that
// lists the properties an instance holding key must hold too.
func propertyDependency(evaluator ruler, rule Rule, key string, list *yaml.Node) {
	what := "field \"dependencies\" entry " + quote(key)
	switch {
	case !matches(StringList, list):
		evaluator.fail(rule, classType, evaluator.w.path.Child("dependencies", key), what+" must be a list of strings or a schema")
		return
	case len(list.Content) < rule.Min:
		evaluator.fail(rule, classCount, evaluator.w.path.Child("dependencies", key), what+" must hold at least "+plural(rule.Min))
	}
	item := func(index int) jsontext.Pointer {
		return evaluator.w.path.Child("dependencies", key, strconv.Itoa(index))
	}
	repeats(list, yamltree.ScalarText, func(index, first int, text string) {
		evaluator.fail(rule, classDuplicate, item(index), what+" repeats "+quote(text)+" first written at "+
			string(evaluator.w.placed(item(first))))
	})
}
