// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pagination

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/ir"
)

// position is one place a marking source's key says a pagination value sits:
// the members walked to it from a body, none for the body whole, or a header,
// the node whose key marks it, and whether its model is reached by more than
// one walk as short.
type position struct {
	segments []ir.PropertyID
	marking  *ir.Provenance
	shared   bool
	header   bool
}

// marker is one marking source of a pagination target, asked of the nodes of
// one operation, and whether any node it asked keeps its key, whatever its
// value says.
type marker struct {
	pg      *pager
	target  promotion.ExtensionTarget
	src     promotion.ExtensionSource
	diags   []ir.Diagnostic
	written bool
}

// marks returns the provenance of the node keeping unmodeled when src marks
// it.
func (m *marker) marks(unmodeled ir.Unmodeled, marking *ir.Provenance) (*ir.Provenance, bool) {
	st, diags := promotion.PageStatementOf(m.pg.p, m.target, m.src, unmodeled, nil)
	m.diags = append(m.diags, diags...)
	m.written = m.written || st.Written
	return marking, st.Stated
}

// marksUse returns the node marking a use of a type, the property or
// parameter holding the use or, where its own keys do not, the type it names.
func (m *marker) marksUse(own ir.Unmodeled, marking *ir.Provenance, of ir.TypeID) (*ir.Provenance, bool) {
	if at, ok := m.marks(own, marking); ok {
		return at, true
	}
	td := m.pg.w.Types[of]
	if ir.IsNilTypeDef(td) {
		return nil, false
	}
	common := td.Common()
	return m.marks(common.Unmodeled, &common.Provenance)
}

// markedInput resolves where src marks a value of operation's request: a
// parameter, or a member of its body.
func (pg *pager) markedInput(operation *ir.Operation, target promotion.ExtensionTarget, src promotion.ExtensionSource) (resolved[*ir.InputPath], string, []ir.Diagnostic) {
	markerValue := &marker{pg: pg, target: target, src: src}
	var found []*ir.InputPath
	var read []*ir.Provenance
	mediaTypes := paramMediaTypes(operation)
	for i := range operation.Params {
		parameter := &operation.Params[i]
		// A mark is a valued fact: the parameter's own key, else the nearest object
		// it carries writing one.
		own := promotion.Carried(pg.p, parameter.Unmodeled, promotion.CarrierScopes(mediaTypes[parameter.ID])...)
		if marking, ok := markerValue.marksUse(own, &parameter.Provenance, parameter.Type.Target); ok {
			found, read = append(found, &ir.InputPath{Param: &parameter.ID}), append(read, marking)
		}
	}
	body, failure := markerValue.within(operation.Request)
	if body != nil {
		found, read = append(found, &ir.InputPath{Segments: body.segments}), append(read, body.marking)
	}
	resolvedValue := resolved[*ir.InputPath]{read: read, at: operation.Provenance, stated: len(found) > 0 || failure != "",
		written: markerValue.written}
	switch {
	case failure != "":
		return resolvedValue, failure, markerValue.diags
	case len(found) > 1:
		return resolvedValue, "marks more than one value of the request", markerValue.diags
	case len(found) == 1:
		resolvedValue.value = found[0]
	}
	return resolvedValue, "", markerValue.diags
}

// markedOutput resolves where src marks a value of a page: a member of the page
// body of the success responses (pageBody), or one of their headers, which
// must all mark the same one. A member is held by every response declaring a
// page body, and a header by every response, as an expression's value is.
func (pg *pager) markedOutput(operation *ir.Operation, target promotion.ExtensionTarget, src promotion.ExtensionSource) (resolved[*ir.PropertyPath], string, []ir.Diagnostic) {
	markerValue := &marker{pg: pg, target: target, src: src}
	resolvedValue := resolved[*ir.PropertyPath]{at: operation.Provenance}
	var lacking, bodiedLacking bool // a response marks nothing, one declaring a body among them
	for i := range operation.Responses {
		body := pageBody(operation.Responses[i].Payload)
		found, failure := markerValue.inResponse(body, operation.Responses[i].Headers)
		switch {
		case failure != "":
			resolvedValue.stated = true
			return resolvedValue, failure, markerValue.diags
		case found == nil:
			lacking = true
			bodiedLacking = bodiedLacking || body != nil
		case resolvedValue.value == nil:
			resolvedValue.value, resolvedValue.read, resolvedValue.stated = found.path(), []*ir.Provenance{found.marking}, true
		case !sameOutput(resolvedValue.value, found.path()):
			return resolvedValue, "marks different members of the success responses", markerValue.diags
		default:
			resolvedValue.read = append(resolvedValue.read, found.marking)
		}
	}
	if resolvedValue.value != nil && (bodiedLacking || lacking && resolvedValue.value.In == "header") {
		return resolvedValue, "marks a value one of the success responses does not hold", markerValue.diags
	}
	resolvedValue.written = markerValue.written
	return resolvedValue, "", markerValue.diags
}

// inResponse returns where m's source marks a value of a response whose page
// body is body and whose headers are headers: a member of the one or one of
// the other, and why it marks none where it marks more than one.
func (m *marker) inResponse(body *ir.Payload, headers []ir.Header) (*position, string) {
	found, failure := m.within(body)
	if failure != "" {
		return nil, failure
	}
	for i := range headers {
		property := &headers[i].Property
		mediaType := ""
		if property.Encoding != nil {
			mediaType = property.Encoding.MediaType
		}
		own := promotion.Carried(m.pg.p, property.Unmodeled, promotion.CarrierScopes(mediaType)...)
		marking, ok := m.marksUse(own, &property.Provenance, property.Type.Target)
		switch {
		case !ok:
		case found != nil:
			return nil, "marks more than one value of a response"
		default:
			found = &position{segments: []ir.PropertyID{property.ID}, marking: marking, header: true}
		}
	}
	return found, ""
}

// path is the page value p names.
func (p *position) path() *ir.PropertyPath {
	if p.header {
		return &ir.PropertyPath{In: "header", Segments: p.segments}
	}
	return &ir.PropertyPath{Segments: p.segments}
}

// within returns where m's source marks a value of body, the one position
// every content holds, and why it marks none where the contents mark different
// members, one marks more than one, or one marks none beside another marking
// one, since a pager reads whichever content arrives.
func (m *marker) within(body *ir.Payload) (*position, string) {
	if body == nil {
		return nil, ""
	}
	var out *position
	lacking := false // a content marks nothing
	for i := range body.Contents {
		found := m.search(body.Contents[i].Type.Target)
		switch {
		case len(found) == 0:
			lacking = true
		case len(found) > 1 || found[0].shared:
			return nil, "marks more than one member of a body, as near its root"
		case out == nil:
			out = &found[0]
		case !slices.Equal(out.segments, found[0].segments):
			return nil, "marks different members of a body's media types"
		}
	}
	if out != nil && lacking {
		return nil, "marks a member one of a body's media types does not hold"
	}
	return out, ""
}

// search returns the positions nearest root that m's source marks, root itself
// first: those at the least depth, each model walked once, at its least depth,
// so it ends within the registry's size. A model reached by two walks at one
// depth marks each member it holds twice, which shared records. It descends
// only into a model whose members reach the key (pager.reaching), so an
// operation pays for the walk only where the document writes the key below
// its body.
func (m *marker) search(root ir.TypeID) []position {
	if td := m.pg.w.Types[root]; !ir.IsNilTypeDef(td) {
		if marking, ok := m.marks(td.Common().Unmodeled, &td.Common().Provenance); ok {
			return []position{{marking: marking}}
		}
	}
	reach := m.pg.reaching(m.src.Key)
	if !reach[root] {
		return nil
	}
	seen := map[ir.TypeID]bool{root: true}
	level := []step{{model: root}}
	for len(level) > 0 {
		found, next := m.descend(level, seen, reach)
		if len(found) > 0 {
			return found
		}
		level = next
	}
	return nil
}

// step is one model a search reaches, the members walked to it, and whether
// another walk as short reaches it too.
type step struct {
	model  ir.TypeID
	trail  *trail
	shared bool
}

// trail is the members a search walked from its root to a model, the last
// first, so each model's walk extends its parent's rather than copying it, and
// a chain of models costs its length, not its square.
type trail struct {
	member ir.PropertyID
	up     *trail
	length int
}

// then is t extended by member.
func (t *trail) then(member ir.PropertyID) *trail {
	return &trail{member: member, up: t, length: t.size() + 1}
}

// size is how many members t holds, none for nil, the root's.
func (t *trail) size() int {
	if t == nil {
		return 0
	}
	return t.length
}

// segments is t's members from the root, then last.
func (t *trail) segments(last ir.PropertyID) []ir.PropertyID {
	out := make([]ir.PropertyID, t.size()+1)
	out[len(out)-1] = last
	for i, at := len(out)-2, t; at != nil; i, at = i-1, at.up {
		out[i] = at.member
	}
	return out
}

// descend reads the members of each model of level, one depth of a search:
// the positions m's source marks among them, and the models of reach they
// reach that no shallower depth did, each once, which it adds to seen.
func (m *marker) descend(level []step, seen, reach map[ir.TypeID]bool) ([]position, []step) {
	var found []position
	var next []step
	at := map[ir.TypeID]int{}
	for _, stepValue := range level {
		for _, property := range m.pg.w.Members(stepValue.model) {
			if marking, ok := m.marksUse(property.Unmodeled, &property.Provenance, property.Type.Target); ok {
				found = append(found, position{segments: stepValue.trail.segments(property.ID), marking: marking, shared: stepValue.shared})
			}
			typeID := property.Type.Target
			if i, ok := at[typeID]; ok {
				next[i].shared = true
			} else if !seen[typeID] && reach[typeID] {
				at[typeID] = len(next)
				next = append(next, step{model: typeID, trail: stepValue.trail.then(property.ID), shared: stepValue.shared})
			}
		}
	}
	for typeID := range at {
		seen[typeID] = true
	}
	return found, next
}

// reaching returns the models whose members reach a node keeping key, a
// member or the type a member names, through members alone: the models a
// search under key can find a mark below, read once per key. A document whose
// models' members keep the key nowhere, as most write none, flattens no model.
func (pg *pager) reaching(key string) map[ir.TypeID]bool {
	if set, read := pg.reach[key]; read {
		return set
	}
	if pg.reach == nil {
		pg.reach = map[string]map[ir.TypeID]bool{}
	}
	set := map[ir.TypeID]bool{}
	pg.reach[key] = set
	keeps := pg.keeping("openapi:" + key)
	if !pg.anyMember(keeps) {
		return set
	}
	// Each keeping model's namers are added after it, so the set is the answer
	// and the registry's order, which seeds the queue, is not.
	namers, queue := pg.keepingModelsAndNamers(keeps, set)
	for len(queue) > 0 {
		typeID := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, namer := range namers[typeID] {
			if !set[namer] {
				set[namer] = true
				queue = append(queue, namer)
			}
		}
	}
	return set
}

// keeping returns whether a property, or the type it names, keeps entry in its
// Unmodeled.
func (pg *pager) keeping(entry string) func(*ir.Property) bool {
	return func(property *ir.Property) bool {
		if _, ok := property.Unmodeled[entry]; ok {
			return true
		}
		td := pg.w.Types[property.Type.Target]
		if ir.IsNilTypeDef(td) {
			return false
		}
		_, ok := td.Common().Unmodeled[entry]
		return ok
	}
}

// keepingModelsAndNamers reads every model's members once. It adds to set each
// model with a member keeps answers true for, returns those models, and
// returns, for each model, the models naming it by a member.
func (pg *pager) keepingModelsAndNamers(keeps func(*ir.Property) bool, set map[ir.TypeID]bool) (map[ir.TypeID][]ir.TypeID, []ir.TypeID) {
	namers := map[ir.TypeID][]ir.TypeID{}
	var found []ir.TypeID
	for id := range pg.w.Types {
		for _, property := range pg.w.Members(id) {
			if keeps(property) && !set[id] {
				set[id] = true
				found = append(found, id)
			}
			if pg.isModel(property.Type.Target) {
				namers[property.Type.Target] = append(namers[property.Type.Target], id)
			}
		}
	}
	return namers, found
}

// anyMember reports whether a property some model of the registry declares
// satisfies keeps. Every member a flattening reads is one, so this answers for
// every model's members without flattening any.
func (pg *pager) anyMember(keeps func(*ir.Property) bool) bool {
	for _, td := range pg.w.Types {
		if model, ok := td.(*ir.Model); ok {
			for i := range model.Properties {
				if keeps(&model.Properties[i]) {
					return true
				}
			}
		}
	}
	return false
}

// isModel reports whether id names a model, read through alias scalars
// as a model's members are (compileddoc.CompiledDocumentView.Members).
func (pg *pager) isModel(id ir.TypeID) bool {
	_, ok := pg.w.ChainEndNode(id).(*ir.Model)
	return ok
}

// paramMediaTypes returns the media type each binding of operation serializes
// its parameter in, by the parameter's ID: none for one its schema states.
func paramMediaTypes(operation *ir.Operation) map[ir.ParameterID]string {
	out := map[ir.ParameterID]string{}
	for _, hb := range operation.Bindings.HTTP {
		for _, pb := range hb.ParamBindings {
			out[pb.Param] = pb.ContentType
		}
	}
	return out
}
