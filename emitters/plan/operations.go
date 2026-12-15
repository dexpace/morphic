// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"fmt"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// OpPlan holds what the plan derives of one operation
// (docs/emitters/plan/operations.md). It holds the fields built so far: each
// other field of that document lands with the change deriving it (GitHub
// #2136), so a field missing here is one not built, never an operation's lack
// of it.
type OpPlan struct {
	// Inferred maps each field a heuristic of the plan decided, by its path,
	// "Effects" so far, to the operation's provenance marked with that
	// heuristic; the SDK and the docs say the field was inferred.
	Inferred map[string]ir.Provenance `json:"inferred,omitempty"`
	// RequestContent is the content the request is sent as, an element of
	// Operation.Request.Contents that [Policy.ContentRanking] chooses
	// (docs/emitters/plan/responses.md#one-choice), for an operation the API
	// sends too; nil = no request or no content. The merge-patch tie of that
	// section is not read yet: it lands with Policy.MergePatch. The SDK's
	// request builder, the mock and the docs read it.
	RequestContent *ir.Content `json:"requestContent,omitzero"`
	// Stability is the operation's own tier, else its nearest group's that
	// states one; "" = none states one (docs/emitters/operations/stability.md).
	// The SDK documents the tier, and may have a caller acknowledge it, and
	// the docs badge it.
	Stability ir.Stability `json:"stability,omitempty"`
	// Bindings is every binding of the operation, in the order a target picks
	// the one it lowers from (docs/emitters/plan/bindings.md). The SDK's
	// request builder and response reader, the mock and the docs read it.
	Bindings BindingView `json:"bindings,omitzero"`
	// Auth is the operation's options, priority-ordered: its own, else its
	// service's unless the API sends it (docs/emitters/operations/auth.md).
	// Empty is a stated public requirement and nil none stated. The SDK's auth
	// selector and the docs read it.
	Auth []AuthOption `json:"auth,omitzero"`
	// Effects says whether calling the operation is safe and idempotent
	// (docs/emitters/plan/policy.md#an-operations-effects-come-from-its-binding).
	// The runtime's retries and the docs read it.
	Effects Effects `json:"effects,omitzero"`
}

// AuthOption is one option of an operation's OR-of-ANDs: every scheme it
// names must be satisfied together.
type AuthOption struct {
	// Schemes are the requirement's own, shared with the document, and nil
	// where it names none, so a plan decodes to what encoded it.
	Schemes []ir.SchemeUse `json:"schemes,omitempty"`
}

// operationWalk is one walk of a document's operations: the plans recorded so
// far, the effects of each method [methodRegistry] holds, the groups the tier
// scans have read, the policy the walk plans under and its ranking, read once,
// the reader of arrangements and the findings it reports. Its zero value
// plans an operation holding no parameter binding.
type operationWalk struct {
	plans         map[ir.OperationID]OpPlan
	methodEffects map[string]Effects
	arrangements  *arrangementReader
	ranking       contentRanking
	findings      []ir.Diagnostic
	policy        Policy
	steps         int
}

// operationPlans returns the plan of every operation [ir.ForEachOperationAt]
// reaches in doc under policy, or nil where it reaches none. A walk the bounds
// cut leaves out what it did not reach, which pass.Validate reports as
// ir/walk-truncated, so the plan reports nothing of its own there. It returns
// an emitters/plan/unarranged-value for each parameter binding whose
// ParamBind.Text it sets, in walk order. Types are the plans of doc's types,
// and ranking is policy's ContentRanking, which Build reads once for the run.
func operationPlans(doc *ir.Document, types map[ir.TypeID]TypePlan, policy Policy, ranking contentRanking) (map[ir.OperationID]OpPlan, []ir.Diagnostic) {
	walk := operationWalk{
		methodEffects: methodRegistry(),
		arrangements:  newArrangementReader(doc.Types, types),
		ranking:       ranking,
		policy:        policy,
	}
	ir.ForEachOperationAt(doc, walk.plan)
	return walk.plans, walk.findings
}

// plan records the plan of operation, found at place, unless one is recorded
// at its ID already: of two operations sharing an ID the first is kept, as
// irverify reads one (ir/duplicate-operation-id).
func (w *operationWalk) plan(operation ir.Operation, place ir.OperationPlace) {
	if _, seen := w.plans[operation.ID]; seen {
		return
	}
	operationPlan := OpPlan{
		Stability: w.stability(operation, place.Groups),
		Auth:      authOptions(operation, place.Service),
		Bindings:  w.bindings(operation),
	}
	if operation.Request != nil {
		operationPlan.RequestContent = w.ranking.choose(operation.Request.Contents)
	}
	effects, inferred := effectsOf(operation, w.policy, w.methodEffects)
	operationPlan.Effects = effects
	if inferred {
		marked := operation.Provenance
		marked.Inferred = inferredProtocolEffects
		operationPlan.Inferred = map[string]ir.Provenance{effectsPath: marked}
	}
	if w.plans == nil {
		w.plans = map[ir.OperationID]OpPlan{}
	}
	w.plans[operation.ID] = operationPlan
}

// bindings returns operation's binding view, each HTTP binding holding a
// parameter binding given its Params.
func (w *operationWalk) bindings(operation ir.Operation) BindingView {
	view := bindingView(operation.Bindings)
	var parameters map[ir.ParameterID]*ir.Parameter
	httpIndex := 0
	for index := range view.All {
		binding := view.All[index].HTTP
		if binding == nil {
			continue
		}
		if len(binding.ParamBindings) > 0 && parameters == nil {
			parameters = parametersByID(operation.Params)
		}
		view.All[index].Params = w.params(operation.ID, httpIndex, binding, parameters)
		httpIndex++
	}
	return view
}

// parametersByID returns each of parameters by its ID, the first of two
// sharing one, which irverify reports (ir/duplicate-parameter-id).
func parametersByID(parameters []ir.Parameter) map[ir.ParameterID]*ir.Parameter {
	byID := make(map[ir.ParameterID]*ir.Parameter, len(parameters))
	for index := range parameters {
		if _, seen := byID[parameters[index].ID]; !seen {
			byID[parameters[index].ID] = &parameters[index]
		}
	}
	return byID
}

// params returns what the plan derives of each parameter binding of binding,
// the HTTP binding at httpIndex of operation, whose parameters are by their
// IDs, and records a finding for each whose Text it sets; nil where binding
// holds none. A binding naming no parameter, which pass.Validate reports, is
// not judged.
func (w *operationWalk) params(operation ir.OperationID, httpIndex int, binding *ir.HTTPBinding, parameters map[ir.ParameterID]*ir.Parameter) []ParamBind {
	if len(binding.ParamBindings) == 0 {
		return nil
	}
	params := make([]ParamBind, len(binding.ParamBindings))
	for index := range binding.ParamBindings {
		paramBinding := &binding.ParamBindings[index]
		parameter, named := parameters[paramBinding.Param]
		if !named || !w.arrangements.text(paramBinding, parameter.Type.Target) {
			continue
		}
		params[index].Text = true
		w.findings = append(w.findings, unarrangedValue(operation, httpIndex, binding, index, parameter))
	}
	return params
}

// unarrangedValue reports that the parameter binding at index of binding, the
// HTTP binding at httpIndex of operation, binding parameter, holds a value no
// style arranges. It sits at the parameter's own provenance, its Node the
// binding's place, since a binding has no provenance of its own; source text
// is quoted to its first 64 characters.
func unarrangedValue(operation ir.OperationID, httpIndex int, binding *ir.HTTPBinding, index int, parameter *ir.Parameter) ir.Diagnostic {
	paramBinding := &binding.ParamBindings[index]
	name := fmt.Sprintf("%.64q", paramBinding.WireName)
	if paramBinding.Prefix != nil {
		name = fmt.Sprintf("prefix %.64q", *paramBinding.Prefix)
	}
	route := binding.URITemplate
	if route == "" {
		route = binding.WebhookName
	}
	where := parameter.Provenance
	where.Node = fmt.Sprintf("%s/bindings/http/%d/paramBindings/%d", operation, httpIndex, index)
	return ir.NewDiagnostic(ir.SeverityWarning, codeUnarrangedValue,
		fmt.Sprintf("the %s binding %s of parameter %s, under %s %.64q of operation %s, holds a value no style "+
			"arranges, so its input is its caller's text",
			paramBinding.Location, name, parameter.ID, binding.Method, route, operation),
		where)
}

// stability returns operation's own tier where it states one, else that of
// the innermost of groups, those enclosing it outermost first, that states
// one, else "". A tier outside the vocabulary is taken as stated, and irverify
// reports it (ir/unknown-stability). It reads at most every group enclosing
// the operation, which the walk holds to the levels 0 through
// [ir.MaxGroupDepth].
func (w *operationWalk) stability(operation ir.Operation, groups []ir.OperationGroup) ir.Stability {
	if operation.Stability != ir.StabilityUnstated {
		return operation.Stability
	}
	for _, operationGroup := range slices.Backward(groups) {
		w.steps++
		if operationGroup.Stability != ir.StabilityUnstated {
			return operationGroup.Stability
		}
	}
	return ir.StabilityUnstated
}

// authOptions returns operation's auth options: its own where it states them,
// an empty list included, else none for an operation the API sends, which
// inherits no requirement (docs/ir/auth.md#inbound-operations), else
// service's. Each keeps nil apart from empty, and its options their order.
// Its service is the one whose groups hold it, never one extending that
// service, and Server.Auth, which a messaging target reads
// (docs/emitters/operations/client.md), is not read.
func authOptions(operation ir.Operation, service ir.Service) []AuthOption {
	switch {
	case operation.Auth != nil:
		return asOptions(operation.Auth)
	case operation.Bindings.Inbound():
		return nil
	default:
		return asOptions(service.Auth)
	}
}

// asOptions returns requirements as auth options in their order, nil for nil
// and empty for empty.
func asOptions(requirements []ir.AuthRequirement) []AuthOption {
	if requirements == nil {
		return nil
	}
	options := make([]AuthOption, len(requirements))
	for i, requirement := range requirements {
		if len(requirement.Schemes) > 0 {
			options[i].Schemes = requirement.Schemes
		}
	}
	return options
}
