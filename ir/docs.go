// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// Docs is the human-readable documentation attached to a named entity
// (docs/ir/annotations.md#docs-deprecation-examples).
type Docs struct {
	// Summary is a short single-line description.
	Summary string `json:"summary,omitempty"`
	// Description is CommonMark, exactly as the source wrote it. No text in it
	// is the IR's own markup, so nothing in it needs escaping.
	Description string `json:"description,omitempty"`
	// Refs are the spans of Description that name a type, ascending and
	// disjoint. They index this Description, so whatever replaces it replaces
	// them too.
	Refs []DocRef `json:"refs,omitempty"`
	// ExternalDocs links to supplementary documentation.
	ExternalDocs []ExternalDoc `json:"externalDocs,omitempty"`
}

// DocRef marks a span of [Docs].Description as naming a type, so an emitter can
// link the span to whatever the type renders as
// (docs/ir/annotations.md#references-in-prose). A span is half-open, in bytes of
// the UTF-8 text, and falls on rune boundaries.
//
// It is a mention rather than a use: no edge of the type graph, so it makes no
// type recursive, reachable or used.
type DocRef struct {
	// StartByte is the offset of the span's first byte.
	StartByte int `json:"startByte"`
	// EndByte is the offset just past the span's last byte.
	EndByte int `json:"endByte"`
	// Type is the type the span names.
	Type TypeID `json:"type"`
}

// ExternalDoc is an external documentation reference.
type ExternalDoc struct {
	// URL is the link target.
	URL string `json:"url,omitempty"`
	// Description labels the link.
	Description string `json:"description,omitempty"`
}

// Deprecation marks an entity as deprecated with optional migration guidance.
//
// A scheduled removal has two fields because a version and a date are two
// facts, not two spellings of one: a document may state either or both ("gone
// in 3.0.0", "gone on 2026-08-01"), and neither is derivable from the other
// without a release calendar the IR does not have. Keeping them apart is what
// lets a consumer compare a scheduled removal against a release date without
// re-parsing the string to work out which kind it was handed.
type Deprecation struct {
	// Message explains the deprecation and any migration path.
	Message string `json:"message,omitempty"`
	// Since is the version in which the entity was deprecated.
	Since string `json:"since,omitempty"`
	// RemovalVersion is the version in which the entity is scheduled for
	// removal. A removal the source states as a date belongs in RemovalDate.
	RemovalVersion string `json:"removalVersion,omitempty"`
	// RemovalDate is the date on which the entity is scheduled for removal —
	// the fact an RFC 8594 Sunset carries, and what the OpenAPI x-sunset
	// convention echoing it holds.
	//
	// It is the source's own text, neither parsed nor normalized: the IR
	// records which fact the document stated and leaves the calendar to the
	// consumer, since no source format defines the field and so none defines
	// its format either.
	RemovalDate string `json:"removalDate,omitempty"`
	// ReplacedBy names what the source says to use instead, in source order;
	// empty = it names nothing. An entity is never its own replacement.
	ReplacedBy []EntityRef `json:"replacedBy,omitempty"`
}

// Example is a documentation example. Field legality is contextual:
// Value/Headers apply to types, properties, parameters, contents, and messages;
// Input/Output/Error apply to operations. An Example never mixes the two arms,
// and never ends in both an Output and an Error: irverify reports the first as
// ir/example-arm-misplaced and the second as ir/multiple-example-outcomes.
type Example struct {
	// Name identifies the example.
	Name string `json:"name,omitempty"`
	// Summary is a short description of the example.
	Summary string `json:"summary,omitempty"`
	// Description is a long-form description of the example.
	Description string `json:"description,omitempty"`
	// Value is a single-value example (schemas, properties, parameters); for
	// message examples it is the payload.
	Value *Value `json:"value,omitzero"`
	// Headers holds the correlated header values for message examples (AsyncAPI
	// message examples are header+payload pairs — never split them).
	Headers *Value `json:"headers,omitzero"`
	// Input is what the operation scenario sends, paired with Output or Error;
	// nil = the example is no operation scenario.
	Input *ScenarioInput `json:"input,omitzero"`
	// Output is the operation-scenario success result paired with Input.
	Output *Value `json:"output,omitzero"`
	// Error ends the scenario in this error instead of Output.
	Error *ErrorExample `json:"error,omitzero"`
	// ExternalURL points to an externally hosted example.
	ExternalURL string `json:"externalURL,omitempty"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
}

// ScenarioInput is what one operation scenario sends: each parameter's value
// under the parameter's ID, whatever its binding, and the request body's value.
// An empty one sends nothing.
type ScenarioInput struct {
	// Params holds each parameter's value, keyed by the ID of a parameter of
	// the operation carrying the example.
	Params map[ParameterID]Value `json:"params,omitempty"`
	// Body is the value of the request content; nil = the scenario sends none.
	// It is nil on an operation that binds any parameter into its body, whole
	// or by property, where the parameters state the body.
	Body *Value `json:"body,omitzero"`
}

// ErrorExample is the error arm of an operation-scenario Example.
type ErrorExample struct {
	// Type is the error type produced by the scenario.
	Type TypeRef `json:"type"`
	// Content is the error value.
	Content Value `json:"content"`
}
