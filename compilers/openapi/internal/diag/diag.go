// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package diag

import (
	"encoding/json/jsontext"
	"fmt"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// The stable codes the OpenAPI compiler reports under. They are stable strings
// so CI can allowlist them (docs/ir/provenance.md).
const (
	// Validation reports a document breaking a rule of the OpenAPI Specification
	// at its declared minor, which the load phase's rule table finds; it is
	// suffixed with the finding's class (e.g.
	// "openapi/validation/required-field"). The load phase reports two classes
	// of its own: "unreadable-object", what the parser cannot build, and
	// "walk-failed", an error its walk returned.
	Validation = "openapi/validation"
	// UnsupportedVersion reports an OpenAPI version the compiler cannot lower.
	UnsupportedVersion = "openapi/unsupported-version"
	// UnresolvedRef reports a $ref, a schema's or a reference object's, whose
	// own hop resolves to nothing, at the $ref, in whichever document writes
	// it, with why (reftable.Hop.FailureReason); a $ref whose chain ends on it reports
	// nothing of its own (docs/compilers/openapi.md#references). The lowering
	// reports a $ref it cannot follow at its position too, kept only where the
	// load phase reported none there (openapi.withoutRereported), once however
	// many of its readers meet it.
	UnresolvedRef = "openapi/unresolved-ref"
	// UnresolvedSecurityScheme reports a security requirement naming a scheme
	// the compiler resolved no mechanism for, at the requirement, from
	// auth.Registry: a name no securitySchemes entry declares, an entry naming no
	// mechanism, or one that resolves to nothing. The requirement is kept, naming
	// a scheme of kind unresolved (docs/ir/auth.md).
	//
	// A warning where the key is a name, as the requirement still says which
	// credential is demanded, and an error where it is a URI that names
	// nothing, as a $ref that does is
	// (docs/compilers/openapi.md#security-requirements). A code apart from
	// UnresolvedRef, as the requirement is kept where a lost reference is not.
	UnresolvedSecurityScheme = "openapi/unresolved-security-scheme"
	// InvalidLink reports a link, at the link, whose target, a parameter it
	// names or a value it reads names nothing the document declares, names it
	// ambiguously or breaks the runtime-expression grammar. The link is kept
	// verbatim (docs/compilers/openapi.md#links). A warning, as a broken rule
	// the validator finds is: nothing is lost, and the rest of the document
	// remains.
	InvalidLink = "openapi/invalid-link"
	// UnmodeledLink reports a link, at the link, that reads a value no
	// ir.LinkValue spells, such as an operation of another document or a member
	// reached through an array index, and is kept verbatim. An info: the
	// document is sound, and the IR has no field for what it says.
	UnmodeledLink = "openapi/unmodeled-link"
	// CyclicRef reports a degenerate cycle. A recursive YAML anchor is refused
	// before the parser library overflows its stack on it
	// (docs/parser-library.md#alias-cycle). A loop of schema $refs that never
	// reaches a schema is reported once, at its least member the source writes,
	// else at the least source $ref leading into it (GitHub #912), and the
	// document still compiles: the compiler binds every $ref itself
	// (docs/parser-library.md#schema-cycle-overflow). A loop of reference
	// objects is reported the same way, where the parser's resolver would
	// answer by declaration order (docs/parser-library.md#reference-object-cycle).
	CyclicRef = "openapi/cyclic-ref"
	// CycleScanFailed reports that the pre-parse alias scan aborted on a fault
	// of its own (treescan.CheckAliases), leaving its protection against a recursive
	// anchor incomplete for the source. It is a warning: the compile still
	// proceeds.
	CycleScanFailed = "openapi/cycle-scan-failed"
	// SourceTooLarge reports a document with more YAML nodes than the pre-parse
	// scan indexes (treescan.MaxIndexedNodes). Every answer the index gives
	// about such a document is a partial one, including the node count the
	// alias-expansion allowance is derived from, so the document is refused rather
	// than scanned against a bound computed from a count that stopped early.
	SourceTooLarge = "openapi/source-too-large"
	// SourceTooDeep reports a document nested deeper than the pre-parse scan
	// admits (treescan.MaxNesting), its aliases expanded. What the parser builds
	// costs more per node the deeper the node, so the document is refused before
	// the parser builds it, at the least pointer where its nesting passes the
	// bound (GitHub #905). An overlay document is refused alike before it is
	// applied, and one an external reference names, failing the reference.
	SourceTooDeep = "openapi/source-too-deep"
	// TaggedMapping reports a mapping carrying a YAML tag other than !!map, which
	// OpenAPI forbids: its YAML form limits tags to YAML 1.2's JSON schema
	// ruleset. At a reference position whose model is a struct (a request body,
	// response, parameter and the like) the parser leaves the model unbuilt and
	// dereferences it, on a goroutine no recover here reaches
	// (docs/parser-library.md#tagged-mapping-panic, GitHub #474).
	//
	// The document is refused before parsing whatever the position, since telling
	// the faulting ones apart would mean copying the parser's object model, at
	// the tagged mapping with the least pointer. A tagged scalar is not refused
	// (docs/compilers/openapi.md#values).
	TaggedMapping = "openapi/tagged-mapping"
	// StreamDocumentsDropped reports a YAML stream holding more than one
	// document with content. An OpenAPI document is one YAML document, so the
	// first is what is lowered; every one after it reaches the IR in no form at
	// all, which is a losslessness failure rather than a degradation (the
	// distinction UnpreservableConstruct draws) and so an error, though the
	// compile proceeds with the first (GitHub #387). A document that holds
	// nothing — a bare separator, an explicit null — drops nothing and is not
	// reported.
	StreamDocumentsDropped = "openapi/stream-documents-dropped"
	// YAMLVersionMismatch reports a document read as YAML 1.2, as YAML 1.2
	// asks of a processor, that declares another version: a later minor, at
	// its directive, and in a document declaring 1.1 each plain scalar, each
	// one tagged !!int and each line-break character YAML 1.1 reads as another
	// JSON value
	// (docs/compilers/openapi.md#yaml-decoding).
	YAMLVersionMismatch = "openapi/yaml-version-mismatch"
	// ParseError reports a source that declares one of this compiler's
	// discriminating keys and does not parse as YAML or JSON, or is JSON that
	// writes half of a UTF-16 surrogate pair, whose message then names the
	// escape and its position. It is reported from detection rather than from
	// the compile, because a document that cannot be parsed never reaches one:
	// without it the engine could only say no compiler recognized the source,
	// which is wrong twice over — this compiler did recognize it, and the reason
	// it declined is the parse error it holds.
	ParseError = "openapi/parse-error"
	// InvalidOverlay reports an overlay document that could not be parsed, or that
	// parsed but is not a valid Overlay — a missing version or one no Overlay
	// Specification names, no actions, a field of the wrong form or one its
	// version does not define, a reference naming no reusable action, a selector
	// that is no RFC 9535 query — as overlay.read and overlay.readSelector find. Nothing is applied, so the compile refuses rather
	// than lowering a source the caller believes was patched.
	InvalidOverlay = "openapi/invalid-overlay"
	// OverlayFailed reports an overlay that does not fit the document it is
	// applied to, or no rule applies as written: an action setting both update
	// and copy (overlay.read), one whose selector selects nothing under strict
	// application or whose write the specification's rules refuse
	// (overlay.runSequence), and an application that panicked. Actions apply in
	// order and the ones that landed are not undone, so the compile refuses.
	OverlayFailed = "openapi/overlay-failed"
	// OverlayAction reports a warning about the overlay or a single action,
	// naming the action and its target: that it changed nothing, because what it
	// writes is there already, because it selects nothing under lax application,
	// or because it sets no modifier; that it sets a field with no effect beside
	// another; that it writes a merge key, or inside a node YAML aliases name;
	// or that the source holds aliases or merge keys a selector does not read
	// through, as overlay.runSequence and overlay.read find; or that a pattern
	// a selector writes matches no string (overlay.readSelector).
	OverlayAction = "openapi/overlay-action"
	// OverlayAnchoredPattern reports a pattern a selector hands match or search
	// that writes `^` or `$` outside a class, which is read as an anchor where
	// RFC 9485's grammar reads the character, naming the class that writes it
	// (overlay.readSelector). Info, as the anchor may be what was meant; a
	// pattern the anchor leaves matching no string is OverlayAction's instead.
	OverlayAnchoredPattern = "openapi/overlay-anchored-pattern"
	// OverlayReplacedValue reports an action that replaced a primitive the source
	// declares, as against adding one the source lacks, naming both values: an
	// overlay written to fill a gap keeps winning once the source fills it, and
	// this is how that shows (overlay.runSequence). Info, as overriding is a
	// legitimate use.
	OverlayReplacedValue = "openapi/overlay-replaced-value"
	// OverlayOriginIncomplete reports that the overlay applied but the walk that
	// attributes positions to it exceeded its node budget. Provenance degrades to
	// naming the source for every position, which is what a compile with no
	// overlay reports; nothing else about the lowering changes.
	OverlayOriginIncomplete = "openapi/overlay-origin-incomplete"
	// ValidationOnlyKeyword reports a validation-only JSON Schema keyword kept
	// verbatim under Unmodeled
	// (docs/ir/boundaries.md#validation-only-constructs).
	ValidationOnlyKeyword = "openapi/validation-only-keyword"
	// FalseSchema reports a boolean `false` schema (matches nothing).
	FalseSchema = "openapi/false-schema"
	// EmptyEnum reports an `enum` whose member list is empty. JSON Schema gives it
	// a meaning, a value space holding no member so the position accepts no
	// instance, which the IR states exactly as a closed Enum with no members.
	//
	// Warning where FalseSchema is info: a boolean `false` schema is the idiom for
	// "forbid this here", but an empty member list is that statement written the
	// way nobody does on purpose, usually a generator emitting a list it never
	// filled. Not an error: the document is well-formed.
	EmptyEnum = "openapi/empty-enum"
	// DuplicateEnumValue reports an `enum` entry whose value an earlier entry
	// already holds, at the repeat's own position, whether the set lowers to an
	// Enum or a Union. Every occurrence is kept, since dropping one would lose a
	// declaration; in an Enum each repeat's member ID ends in its occurrence
	// number. Entries compare as JSON Schema compares instances: a number by its
	// value, an object regardless of member order.
	//
	// Warning: the document is well-formed, and JSON Schema's own uniqueness
	// requirement on enum is a SHOULD.
	DuplicateEnumValue = "openapi/duplicate-enum-value"
	// RepeatedEntry reports an entry of a list of names written again, at the
	// repeat's own position, naming the index of its first occurrence: a tag an
	// operation lists twice, from operation.lowerOperation, and a scope a
	// requirement lists twice for one scheme, from auth.Registry. Each list names
	// a set, so the entry is kept once, at its first occurrence.
	//
	// Warning, as DuplicateEnumValue is: no rule of the specification is broken,
	// and the repeat adds nothing.
	RepeatedEntry = "openapi/repeated-entry"
	// InvalidNumericLiteral reports a numeric bound literal that is not a finite
	// number, at every schema the rule table's check reads, in its dialect
	// (error severity: Morphic owns these keywords, so this is the sole
	// diagnostic for the defect — see specrules' decimalBound).
	InvalidNumericLiteral = "openapi/invalid-numeric-literal"
	// InvalidExclusiveBound reports an exclusiveMinimum/exclusiveMaximum whose value
	// form is wrong for the schema's dialect (a boolean under 2020-12, or a
	// number under 3.0's or draft 4's), at every schema the rule table's check
	// reads — see specrules' decimalBound.
	InvalidExclusiveBound = "openapi/invalid-exclusive-bound"
	// InvalidStatusKey reports a responses-map key that names no status: not a
	// 100–599 code, not one of the 1XX–5XX wildcard ranges, not "default". The
	// response still lowers, with no status condition rather than the catch-all
	// range that "default" alone denotes (GitHub #262).
	InvalidStatusKey = "openapi/invalid-status-key"
	// DuplicateStatusKey reports two responses-map keys on one operation that
	// resolve to the same status range — "4XX" beside "4xx", or "200" beside a
	// second "200" a merge key introduced. The key reaches the IR neutralized,
	// so both lower to one hint and one condition, and an ErrorCase carries no
	// ID: name and conditions are the whole of what tells two apart. Both are
	// kept, because neither key is wrong on its own and dropping one would
	// choose one on nothing but declaration order.
	DuplicateStatusKey = "openapi/duplicate-status-key"
	// DuplicateParameter reports a parameter list entry repeating the name and
	// location of an earlier entry in the same list (ids.ParamKeyOf), its $refs
	// resolved, which OpenAPI forbids (RepeatedParameter). The rule table
	// leaves it here, where every entry is read through its $ref: every list
	// the source writes is checked whether or not it lowers (load), and a list
	// another document writes where it lowers (the parameter lowering) or where
	// a path item mounting no operation keeps it. Either keeps every
	// occurrence, a repeat of one spelling numbered.
	//
	// An error, as the specification forbids the repeat.
	DuplicateParameter = "openapi/duplicate-parameter"
	// DuplicateServerName reports a servers list entry whose name an earlier
	// entry in the same list already has, compared as written, at the repeat's
	// name. Load checks every list the source writes, the document's, a path
	// item's or an operation's, lowered or not, but none only a $ref reaches
	// (GitHub #880). Both entries are kept, though a consumer keying servers by
	// name cannot tell them apart. Names equal only once canonicalized, and URL
	// hints, are not reported: an emitter uniquifies them.
	//
	// Warning, where DuplicateParameter is an error: OpenAPI 3.2 calls the name
	// "an optional unique string" with no RFC 2119 keyword.
	DuplicateServerName = "openapi/duplicate-server-name"
	// InvalidMethodKey reports an additionalOperations key that names no method:
	// the empty string. The operation still lowers, binding the key as written, so
	// nothing the entry declares is lost — what is reported is that the binding's
	// method is unusable. speakeasy rejects a key naming a *standard* method, which
	// belongs in its own field, but accepts this one.
	InvalidMethodKey = "openapi/invalid-method-key"
	// DegradedConstruct reports a construct the compiler could not lower as
	// written: kept raw for want of a home or past a bound (callbacks too deep,
	// operation.operationCallbacks), lowered weaker (a mixed enum as a union, an
	// unconvertible value as the top type), or dropped (an example). A promotion
	// or grouping by extension reports an extension kept but read into no field
	// or group (promotion.Promoter, operation.extensionPaths). It marks the lossy
	// lowerings reported, not every one.
	DegradedConstruct = "openapi/degraded-construct"
	// UnsatisfiableSchema reports a schema, branch or member no instance
	// satisfies: conjuncts or const/enum sets sharing no value, a non-object
	// allOf entry beside a model, closed additionalProperties refusing a
	// required member, a oneOf matching null in multiple branches, value-set
	// or union members excluded by their type, bounds or rest, or a closed
	// union whose constraints refuse every variant value. A composition cycle
	// whose member counts admit no object is passes.Validate's
	// pass/unsatisfiable-bounds.
	//
	// Warning: the document is valid, and what it describes holds no value.
	UnsatisfiableSchema = "openapi/unsatisfiable-schema"
	// CompositionLowering reports that a schema writing a structural rest
	// beside a oneOf/anyOf was lowered by distributing the rest across the
	// union variants (lowerDistributedUnion), or, for a subtype a discriminator
	// routes to, by composing a Union minted for it as a mixin of its model
	// (lowerSubtypeUnion; docs/ir/models.md#composition-beside-a-union,
	// docs/compilers/openapi.md#union-beside-structure). Nothing is lost, so
	// this records a decision rather than a degradation: the IR's shape no
	// longer mirrors the source's, which is what a reader comparing the two
	// needs told.
	CompositionLowering = "openapi/composition-lowering"
	// DynamicRefExpanded reports that a $dynamicRef was resolved to the one
	// $dynamicAnchor matching it in this document
	// (docs/compilers/openapi.md#dynamic-ref). Like CompositionLowering this
	// records a decision rather than a loss: the reference resolved, but what the
	// source wrote as dynamic is now a fixed target, so a reader comparing IR to
	// source needs telling that the indirection was collapsed at compile time
	// rather than left to evaluation.
	DynamicRefExpanded = "openapi/dynamic-ref-expanded"
	// ConflictingRedeclaration reports that inline allOf entries redeclare one field
	// with disagreeing values. The judgment finds the types narrower (no
	// diagnostic), overlapping (a DegradedConstruct: shared values the merge
	// does not narrow) or disjoint; only disjoint types, a scalar against a
	// structure and two structures of different instance types conflict. A
	// constraint keyword no one value states, such as two patterns, is usually
	// satisfiable, but the merge can keep only the source-order choice. A bound
	// intersects, so it never reports here.
	//
	// Either way the passed-over declaration is kept whole under the merged
	// property's Unmodeled (merge.keepPassedOverDeclaration).
	ConflictingRedeclaration = "openapi/conflicting-redeclaration"
	// DisjointVisibility reports one field restricted to lifecycle sets that
	// share nothing — readOnly against writeOnly — so no lifecycle admits it at
	// all. Both spellings raise it under this one code: one schema writing both
	// flags, and inline allOf entries whose intersection is empty. It is
	// neither of its neighbours: ConflictingRedeclaration keeps an arbitrary
	// source-order choice, and DegradedConstruct lowers to a weaker shape,
	// whereas Visibility{None: true} is the exact answer and a shape the
	// IR already has. It is reported nonetheless, because a field no request or
	// response can carry is seldom what the document set out to say.
	DisjointVisibility = "openapi/disjoint-visibility"
	// AliasAmplification reports a document whose YAML aliases expand it past a
	// fixed multiple of its own size (treescan's maxAliasAmplification, with a floor
	// for small documents) — a billion-laughs shape that would exhaust memory
	// inside soa.Unmarshal (docs/parser-library.md#alias-expansion, GitHub #27).
	// A positive, measured finding, unlike CycleScanFailed, it refuses the
	// document outright, at the least pointer of the smallest structures past
	// the ratio.
	//
	// It is a ratio and no caller's budget, so no setting admits a document it
	// names. A document inside the ratio whose aliases still add more nodes than
	// openapi.Limits.MaxAliasSurplus is BudgetExceeded instead, and one past both
	// is this.
	AliasAmplification = "openapi/alias-amplification"
	// PointerAmplification reports a document whose nodes' JSON pointers, the
	// keys and indexes on the way to each, total past a fixed multiple of the
	// bytes it writes (treescan's maxPointerAmplification, with a floor for small
	// documents). A compile spells a pointer for every node of the model it
	// reads, and the IR's IDs embed them, so long keys nested deep cost gigabytes
	// inside every other bound (GitHub #931). It refuses the document before the
	// parser builds it, at the document, and like AliasAmplification no setting
	// admits one. Values kept verbatim are counted too (GitHub #1499).
	PointerAmplification = "openapi/pointer-amplification"
	// BudgetExceeded reports an input that crossed a budget. openapi.Limits sets
	// most: document bytes or nodes (overlays included), alias nodes, enum
	// members (GitHub #75), external documents, and $ref or path-item copies.
	// Fixed bounds cover load's schema $refs, cross-document chains, rule checks,
	// detection's merges, schema's settlement rounds and reads, a field's judged
	// allOf declarations, and a format or content keyword's $ref chain.
	//
	// Unlike AliasAmplification's bomb, none is the input's fault. Each is an
	// error: the document is refused, validation stops, an enum loses its members
	// (UnpreservableConstruct), unreached targets stay unresolved, or excess work
	// stays verbatim or unsettled.
	BudgetExceeded = "openapi/budget-exceeded"
	// InternalInvariant reports that one of the compiler's own invariants broke,
	// such as a pointer naming a type ID the registry does not hold. It is a
	// compiler bug, not a problem with the source, but it is reported rather
	// than dropped in silence, since the alternative is losing constructs with
	// no trace at all. An entry the registry refused is compilerkit.RegistryRefused
	// instead.
	InternalInvariant = "openapi/internal-invariant"
	// DuplicateOperationID reports an operationId that one declaration claims
	// more than once because it is mounted more than once: a path item or an
	// operation reused by a $ref, a YAML alias or a merge key. The document
	// writes the id once, so it is a warning, but each mount is an operation of
	// its own and an emitter renders them all under one identifier.
	DuplicateOperationID = "openapi/duplicate-operation-id"
	// ConflictingOperationID reports an operationId that a second declaration
	// writes again. OpenAPI requires the id to be unique among every operation
	// the document describes, webhooks and callbacks included, and this is the
	// document repeating it, so it is an error (GitHub #502).
	ConflictingOperationID = "openapi/conflicting-operation-id"
	// PathItemRefCollision reports a construct declared beside a path item's
	// $ref that the item it references declares too, or the fields beside a
	// later $ref of its chain: a method or additionalOperations key, summary,
	// description, servers, x-* name, undeclared key, or item-level (name, in)
	// parameter.
	//
	// OpenAPI does not say which declaration wins, so the one nearer the use
	// site does, as for a $ref-adjacent schema sibling, and the other is not
	// lowered at that mount. A warning, as InvalidStatusKey is: the document
	// still lowers, and nothing is lost unnamed (GitHub #577).
	PathItemRefCollision = "openapi/path-item-ref-collision"
	// IncompleteSecurityScheme reports a securitySchemes entry that omits the
	// field naming its mechanism: `type`, or for type http the RFC 7235
	// `scheme` token. It lowers to a scheme of kind unresolved, keeping what it
	// wrote, and a requirement naming it remains (GitHub #294).
	//
	// An error: OpenAPI requires both fields, and what the entry means is missing
	// (docs/compilers/openapi.md#validation), so a reader told only that it was
	// degraded would look for a mechanism that is not there.
	IncompleteSecurityScheme = "openapi/incomplete-security-scheme"
	// OAuth2NoFlow reports an oauth2 securitySchemes entry that states no way to
	// obtain a token: its flows object declares no flow — `flows: {}`, or only
	// x-* and keys that name no flow — and it has no oauth2MetadataUrl. Every
	// flow is optional, so the loader accepts that shape; a `flows` its
	// REQUIRED-field rule finds missing is that rule's to report (GitHub #646).
	// Placed at the declaration, which its same-document aliases share (#874).
	//
	// A warning, where IncompleteSecurityScheme is an error, because no rule of
	// the specification is broken: the IR states exactly what the document said.
	// ReservedHeaderName is a warning alike, since the document lowers whole.
	OAuth2NoFlow = "openapi/oauth2-no-flow"
	// EmptyRequestContent reports a request body whose content map is empty, at
	// the map. Every minor's schema admits it, and OpenAPI 3.2 says the map
	// SHOULD hold an entry, leaving a body with none implementation-defined
	// (GitHub #622). The body lowers to a Payload with no Contents, keeping
	// whether it must be sent, its description and its x-*. A content the
	// parser finds missing is the parser's to report.
	//
	// A warning, as OAuth2NoFlow is: the document lowers whole, but states no
	// way to send the body.
	EmptyRequestContent = "openapi/empty-request-content"
	// UnknownEncodingKey reports an encoding entry of a form body whose key
	// names no property the body's schema declares, through $ref, allOf, oneOf
	// and anyOf, where no catch-all admits a member it names no property for and
	// the part walk read every position declaring one, at the entry, beside the
	// info keeping it whole; and a key of the nested encoding a 3.2 Encoding
	// Object writes naming none of its part's
	// (docs/compilers/openapi.md#multipart-encoding).
	//
	// A warning, as InvalidStatusKey is: OpenAPI gives such an entry no effect,
	// and the entry is kept.
	UnknownEncodingKey = "openapi/unknown-encoding-key"
	// ReservedHeaderName reports a header declaration OpenAPI says SHALL be
	// ignored, because the protocol layer already owns the name. Three positions:
	//
	//   - §4.8.12, a parameter with in: header named Accept, Content-Type or
	//     Authorization;
	//   - §4.8.17, a Content-Type entry in a response's headers map;
	//   - §4.8.15, a Content-Type entry in an encoding's headers map.
	//
	// The compiler drops no declaration for its name, since dropping it is a
	// loss and an emitter's call (invariant 2; GitHub #39); the diagnostic lets
	// an emitter suppress it. It is unconditional, not an Options switch,
	// because nothing is inferred (invariant 6). Warning, not error: the
	// document is well-formed.
	ReservedHeaderName = "openapi/reserved-header-name"
	// UnloweredConstruct reports a construct malformed or contradictory, so not
	// lowered as written: a consumer gets the IR without it. A default no
	// ir.Value holds is reported once, where it is written, and every carrier
	// reading it takes none (schema.PositionAnnotationSources.Default).
	UnloweredConstruct = "openapi/unlowered-construct"
	// UnpreservableConstruct reports a construct that reached the IR in no form at
	// all: the compiler had no field to model it and its source node could not be
	// converted to JSON either, so Unmodeled could not hold it. It is an error
	// because it is a losslessness failure rather than a degradation —
	// DegradedConstruct's constructs survive in a weaker shape, and these survive
	// in none (GitHub #144).
	UnpreservableConstruct = "openapi/unpreservable-construct"
	// UnknownSchemaKeyword reports a JSON Schema keyword the schema model does
	// not name, or names but the schema's dialect does not define (`nullable`
	// with the nullable-inference policy off), kept verbatim under Unmodeled.
	//
	// Info, because the document did nothing wrong: JSON Schema requires an
	// implementation to ignore a keyword it does not recognize, and says such a
	// keyword may carry meaning for other tooling, so it is legal input rather
	// than a defect. What is recorded is this compiler's own
	// decision — that it read no meaning from the keyword and kept the text — which
	// is the same thing ValidationOnlyKeyword records beside it.
	UnknownSchemaKeyword = "openapi/unknown-schema-keyword"
	// UnknownObjectKey reports a key on an OpenAPI object that the specification
	// neither defines nor admits as an extension, a key beside a Reference
	// Object's $ref included. The rule table reports it wherever the object is
	// written, lowered or not; the lowering keeps it and reports nothing.
	//
	// Warning where its schema neighbour UnknownSchemaKeyword is info: OpenAPI
	// gives its objects a closed key set and requires extensions to be prefixed
	// x-, so such a key is a document error, usually a misspelling of the field
	// beside it. Not an error, for the reason ReservedHeaderName is not: the
	// document still lowers.
	UnknownObjectKey = "openapi/unknown-object-key"
	// UnknownExtension reports a vendor extension under a prefix the promotion
	// policy owns that the compiler reads no key of, by its mapping or by
	// grouping, naming the nearest key it reads (promotion.UnreadExtensions).
	// Warning for UnknownObjectKey's reason: a key under a prefix a policy owns
	// is most likely one it reads, misspelt.
	UnknownExtension = "openapi/unknown-extension"
	// UnpromotedExtension reports a promotion key whose value states nothing
	// usable, saying why, at the key: a key a target reads that states nothing
	// the target can fill on its node, or states it where the node has nothing
	// to fill, as a stream's terminator or the input selecting it (streamext) and
	// a choice among parameters (paramchoice)
	// (docs/compilers/openapi.md#extension-promotion), and a pagination key
	// written true where neither its path item nor the document's root states
	// a walk (docs/compilers/openapi.md#extension-pagination). Info: the key is
	// kept verbatim, so nothing it says is lost.
	UnpromotedExtension = "openapi/unpromoted-extension"
	// UnmodeledConstruct reports constructs with no IR home: docs beside a $ref
	// whose position holds none, on a callback or a parameter or header
	// content entry, kept verbatim
	// (docs/compilers/openapi.md#reference-object-siblings); a format kept
	// beside a contentEncoding naming another encoding; a bound on the text
	// spelling another kind or a number
	// (docs/compilers/openapi.md#string-formats); and a model discriminator's
	// mapping route or defaultMapping kept verbatim, or a union branch beside
	// it naming neither the model nor a subtype. Info: nothing is lost, and
	// each entry leaves when its field arrives.
	UnmodeledConstruct = "openapi/unmodeled-construct"
	// NonObjectFormBody reports a multipart/form-data or url-encoded body whose
	// schema names no object, so it names no part to send
	// (docs/compilers/openapi.md#multipart-encoding). A warning: the body
	// lowers as declared, and the document likely says other than it means.
	NonObjectFormBody = "openapi/non-object-form-body"
	// BodyWithoutSemantics reports a request body on a GET, HEAD or DELETE, for
	// which HTTP defines no semantics (docs/compilers/openapi.md#request-body).
	// An info: the body lowers as declared, and APIs do take one.
	BodyWithoutSemantics = "openapi/body-without-semantics"
	// BodyForbiddenByMethod reports a request body on a TRACE or CONNECT, which
	// HTTP has a client send none with (docs/compilers/openapi.md#request-body).
	// A warning: the body lowers as declared, and none can be sent.
	BodyForbiddenByMethod = "openapi/body-forbidden-by-method"
	// UnknownKeyLimitExceeded reports an object declaring more keys the model does not
	// name than the compiler keeps, so the ones past the bound reached the IR in no
	// form at all.
	//
	// Every collection here is bounded, and this one is over a key set the
	// document chooses the size of. The bound is far above what any document
	// writes by accident, so tripping it is either a generated file or a
	// hostile one; the diagnostic is what keeps the discarded remainder from
	// being an unreported loss.
	UnknownKeyLimitExceeded = "openapi/unknown-key-limit-exceeded"
	// UnknownKeyUnreachable reports a key the parsed model reported as undeclared
	// whose value the raw mapping does not present, so nothing of it reached the
	// IR.
	//
	// Distinct from UnpreservableConstruct beside it, which is a value that was
	// found and could not be rendered. This one was never reached: the parser
	// reads a mapping through its `<<` merge keys and the raw readers here do not,
	// so a merged-in key is named by the census and has no pair to read. Warning
	// rather than that one's error because such a document is legal and still
	// lowers.
	UnknownKeyUnreachable = "openapi/unknown-key-unreachable"
	// UnmodeledKeyCollision reports a key whose Unmodeled entry is
	// already held by a construct declared somewhere else, so the key reached
	// the IR in no form.
	//
	// The carriers holding more than one object's entries are where two constructs
	// can spell one entry: a parameter's own keys and the keywords its schema had
	// no home for share one unscoped namespace on ir.Parameter. Copying a path
	// item's entries onto an operation is guarded too (unmodeled.CopyEntriesInto),
	// refusing a key on that operation alone. Warning rather than error because
	// the document is otherwise lowered whole, and the entry that did survive is
	// in it.
	UnmodeledKeyCollision = "openapi/unmodeled-key-collision"
	// InvalidLocationKeyword reports a style, explode or allowReserved at in:
	// querystring, at the keyword. OpenAPI 3.2 binds the whole query string from
	// the parameter's content there and states its serialization through the
	// media type alone, so none of the three has anything left to qualify.
	//
	// A warning, though 3.2 says MUST NOT: the value lowers as declared, since
	// dropping stated content is an emitter's call (invariant 2), and what the
	// parameter means is the content's to say, which it does.
	InvalidLocationKeyword = "openapi/invalid-location-keyword"
	// InapplicableLocationKeyword reports a Parameter Object field written where
	// it has no effect, at the keyword: an allowReserved where its document's
	// version does not apply it — before 3.2 anywhere but in: query, in 3.2 a
	// header or a cookie in style cookie — and an allowEmptyValue under a style
	// that cannot write an empty value. A code of its own, apart from
	// InvalidLocationKeyword, because no MUST is broken: the keyword simply has
	// no effect, and a consumer may weigh that differently. A warning, and the
	// value lowers as declared (invariant 2).
	InapplicableLocationKeyword = "openapi/inapplicable-location-keyword"
	// MissingArrayItems reports a schema in an OpenAPI 3.0 document that writes
	// type array and no `items`, which 3.0 requires, at the schema's pointer. It
	// lowers as it would in 3.1, where `items` is optional: a List's element is
	// the top type. A warning rather than an error: nothing the document
	// declared is dropped. A code of its own rather than DegradedConstruct,
	// because nothing is kept in a weaker shape.
	MissingArrayItems = "openapi/missing-array-items"
	// LaterVersionConstruct reports, from the rule table's check, a field or a
	// value a later OpenAPI minor added to its object, lowered as that minor
	// does; a keyword JSON Schema 2020-12 added, in a 3.0 schema or a draft's,
	// read as 2020-12 reads it; or a keyword beside a $ref its schema's minor or
	// dialect ignores, applied as later versions apply it. Each reading loses
	// least: a consumer can set the construct aside, and could not recover the
	// lowering from a verbatim copy
	// (docs/compilers/openapi.md#later-version-construct).
	//
	// A warning: the construct lowers, though the version or dialect it is
	// written in reads it otherwise.
	LaterVersionConstruct = "openapi/later-version-construct"
	// ItemSchemaOnNonStream reports an itemSchema on a media type whose body is one
	// document, so it has no sequence of items to describe
	// (docs/compilers/openapi.md#item-schema). It still lowers to Content.Item.
	//
	// Warning, not a validation finding: the specification says what itemSchema
	// describes and forbids no media type, so the document stays valid.
	ItemSchemaOnNonStream = "openapi/item-schema-on-non-stream"
	// InvalidPathKey reports a Paths Object key that breaks OpenAPI's path
	// templating rules, those of 3.2.0 §4.8.2 read at every version: no leading
	// "/", a character a path admits only percent-encoded, a brace outside a
	// template expression, an expression used twice, an empty segment, a query
	// or a fragment. One warning per key names each, at the key's path item.
	//
	// Warning, as InvalidStatusKey is: the key is used as written, but for a
	// fragment, which the URI template leaves out and each operation's binding
	// keeps. Matching the expressions to path parameters is #640's.
	InvalidPathKey = "openapi/invalid-path-key"
	// InferredNullable reports a null the nullable-inference policy reads in
	// where the version does not: a `nullable: true` in a 3.1 or 3.2 schema,
	// beside one $ref, in a 3.0 schema without a type or with a keyword or
	// union excluding null, or on a contradicted allOf entry, at the keyword;
	// value keywords admitting null beside one $ref over a non-null target, at
	// that object; or a null-only union branch beside a rest excluding null, at
	// the branch. Reported once; each reference whose null rests on it is
	// marked Inferred (docs/compilers/openapi.md#nullable). Info: evident
	// intent; the mark keeps the declared one.
	InferredNullable = "openapi/inferred-nullable"
	// NullableNotApplied reports, at the keyword, a `nullable: true` beside a
	// $ref that the nullable-inference policy leaves unwidened, as a conjunct
	// beside it excludes null, naming each such conjunct
	// (docs/compilers/openapi.md#nullable). Warning: the null its author wrote
	// is on no reference, which changes what the wire admits.
	NullableNotApplied = "openapi/nullable-not-applied"
	// UnsupportedSchemaDialect reports a `$schema` on a schema resource root, or a
	// jsonSchemaDialect, naming a JSON Schema dialect the rule table has no
	// rows for, at it: the schemas it governs are read in the dialect their
	// OpenAPI version names (docs/compilers/openapi.md#dialect-keywords).
	// Warning: a keyword written in that dialect may read otherwise there.
	UnsupportedSchemaDialect = "openapi/unsupported-schema-dialect"
	// InvalidItemsList reports `items` written as a list, a tuple as JSON
	// Schema's drafts before 2020-12 spell one, in a schema whose dialect takes
	// no list there, at it. The rule table's check reports it, reading the
	// schema with the rows of its dialect (docs/compilers/openapi.md#tuples).
	// Error, as the table's mismatch is.
	InvalidItemsList = "openapi/invalid-items-list"
	// InferredDiscriminator reports a mapping the discriminator-inference
	// policy reads off the strings a union's variants pin their tag to, where
	// the discriminator declares none or its mapping leaves variants out and
	// OpenAPI's implicit mapping does not route them by all they admit, at the
	// discriminator; and a subtype's tag it reads off the values the subtype
	// admits, where they rule out the name it is routed by, at the subtype.
	// The node is marked Inferred
	// (docs/compilers/openapi.md#discriminator-inference). Info, as
	// InferredNullable is: the reading is the document's evident intent, and
	// the mark keeps the declared one.
	InferredDiscriminator = "openapi/inferred-discriminator"
	// InferredHTTPDate reports a response header or a header parameter the
	// HTTP-date policy writes and reads as an HTTP-date, a field an RFC defines
	// so whose schema declares a date-time, whose text format spells as RFC
	// 3339's, at the header or the parameter (httpconventions). The node is marked
	// Inferred (docs/compilers/openapi.md#http-date-inference).
	// Info, as InferredDiscriminator is: the reading departs from what the
	// format says, and the mark keeps what the document declared.
	InferredHTTPDate = "openapi/inferred-http-date"
	// IdempotencyNotInferred reports an operation binding an Idempotency-Key
	// header parameter that the idempotency policy cannot settle as its token,
	// saying why, at the operation: it is sent by a method whose safety the
	// compiler does not know, or binds the header more than once
	// (docs/compilers/openapi.md#idempotency-inference). Info: the document
	// declares no idempotency, so nothing it says is lost.
	IdempotencyNotInferred = "openapi/idempotency-not-inferred"
	// ReplacementNotInferred reports a deprecation whose message names an entity
	// the replacement policy would read as its replacement, beside a name naming
	// none or several, so the names fill nothing, saying which, at the
	// deprecated node (docs/compilers/openapi.md#replacement-inference). Info:
	// the message keeps its prose, so nothing it says is lost.
	ReplacementNotInferred = "openapi/replacement-not-inferred"
	// PaginationNotInferred reports an operation whose request or response names a
	// pagination the pagination-inference policy cannot settle into an
	// ir.Pagination, saying why, at the operation: it is left with none
	// (docs/compilers/openapi.md#pagination-policy). Info: the document
	// declares no pagination, so nothing it says is lost.
	PaginationNotInferred = "openapi/pagination-not-inferred"
)

// Newf builds an ir.Diagnostic with a formatted message. It is the single
// constructor for this compiler's diagnostics, so severity, code and provenance
// are always populated.
func Newf(sev ir.Severity, code string, prov ir.Provenance, format string, args ...any) ir.Diagnostic {
	return ir.NewDiagnostic(sev, code, fmt.Sprintf(format, args...), prov)
}

// RepeatedParameter is the message DuplicateParameter carries at an entry
// naming name in in that repeats the entry at first, which names firstName,
// saying how that one is spelled where a header's differs in case. Load's
// walk and the parameter lowering each report a repeat, so one function words
// both.
func RepeatedParameter(name, in string, first jsontext.Pointer, firstName string) string {
	message := fmt.Sprintf("parameter %q in %q repeats the entry at %s", name, in, first)
	if firstName == name {
		return message
	}
	return message + fmt.Sprintf(", spelled %q, as HTTP compares header names in any case", firstName)
}

// Series joins items as an English list without an Oxford comma: "", "a",
// "a and b", or "a, b and c".
func Series(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	last := len(items) - 1
	return strings.Join(items[:last], ", ") + " and " + items[last]
}

// QuotedSeries Go-quotes each of items between prefix and suffix, so a control
// character or invalid byte is escaped rather than written raw, and joins them
// with Series: `"a"`, `"a" and "b"`, or `"a", "b" and "c"`.
func QuotedSeries(items []string, prefix, suffix string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = strconv.Quote(prefix + item + suffix)
	}
	return Series(quoted)
}

// HasError reports whether any diagnostic carries error severity. The load phase
// uses it to tell a refusal (a real spec problem, e.g. a degenerate cycle) from
// advisory warnings it must carry forward rather than abort on.
func HasError(diags []ir.Diagnostic) bool {
	return ir.HasError(diags)
}
