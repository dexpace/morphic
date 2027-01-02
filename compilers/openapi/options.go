// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapi

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"mime"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi/internal/deprecation"
	"github.com/dexpace/morphic/compilers/openapi/internal/docpath"
	"github.com/dexpace/morphic/compilers/openapi/internal/httpconventions"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/pagination"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/jsonerror"
)

// GroupingStrategy selects how operations are grouped into OperationGroups. It
// is the injectable-policy seam (architecture principle 6): grouping is inferred
// policy, not source semantics, and can be switched or disabled.
//
// The vocabulary is declared once, beneath both walks, and named here rather
// than restated: two declarations of one strategy set can drift, and a strategy
// only the public half knew would fall through to the default unreported.
type GroupingStrategy = servicectx.GroupingStrategy

// Grouping strategies.
const (
	// GroupByTags groups operations by their first OpenAPI tag (default).
	GroupByTags = servicectx.GroupByTags
	// GroupByPathPrefix groups operations by the first path segment.
	GroupByPathPrefix = servicectx.GroupByPathPrefix
	// GroupByExtension groups operations by the group path a vendor extension
	// states, nesting a group for each segment, and an operation stating none by
	// GroupingExtension.Fallback.
	GroupByExtension = servicectx.GroupByExtension
)

// GroupingExtension is what GroupByExtension reads: which extension states an
// operation's group path, what a list there means, and how an operation stating
// none is grouped. It is named here for the reason GroupingStrategy is.
type GroupingExtension = servicectx.GroupingExtension

// ExtensionLists is what a list value of a grouping extension means.
type ExtensionLists = servicectx.ExtensionLists

// The readings of a list value.
const (
	// ListsAreSegments reads a list as one path, each entry adding its segments.
	ListsAreSegments = servicectx.ListsAreSegments
	// ListsAreGroups reads a list as several paths, filing the operation under
	// the first and making a group for each of the rest.
	ListsAreGroups = servicectx.ListsAreGroups
)

// DefaultGroupingExtension returns the extension GroupByExtension reads where
// the caller names none. It is exported so a caller can start from it.
func DefaultGroupingExtension() GroupingExtension { return servicectx.DefaultGroupingExtension() }

// StreamingInference is the media-type streaming policy: which media types imply
// that a body is a sequence of frames when the document declares nothing that
// says so. It is another injectable-policy seam (architecture principle 6), and it is
// named here rather than restated for the reason GroupingStrategy is.
type StreamingInference = servicectx.StreamingInference

// DefaultStreamingMediaTypes returns the media types and suffixes StreamingInference
// classifies as streams when the caller names none. It is exported so a caller
// extending the list can start from it rather than transcribe it.
func DefaultStreamingMediaTypes() []string { return servicectx.DefaultStreamingMediaTypes() }

// BinaryInference is the binary media-type policy: which media types mean a body or
// part is a file when its schema says nothing more than that it is a string. It
// is another injectable-policy seam (architecture principle 6), named here for
// the reason GroupingStrategy is.
type BinaryInference = servicectx.BinaryInference

// DefaultBinaryMediaTypes returns the media types BinaryInference classifies as
// binary when the caller names none, for the reason DefaultStreamingMediaTypes
// is exported.
func DefaultBinaryMediaTypes() []string { return servicectx.DefaultBinaryMediaTypes() }

// ExtensionPromotions is the vendor-extension promotion policy: which x-* keys
// are read into which typed IR field. It is another injectable-policy seam
// (architecture principle 6), and is named here rather than restated for the
// reason GroupingStrategy is.
type ExtensionPromotions = promotion.ExtensionPromotions

// ExtensionTarget names one typed IR field a promoted extension fills.
type ExtensionTarget = promotion.ExtensionTarget

// ExtensionSource is one place a policy reads a fact from: an extension key,
// and the member of its object value where it holds several facts.
type ExtensionSource = promotion.ExtensionSource

// The typed fields promotion can fill today.
const (
	// TargetDeprecation states that what a key sits on is deprecated.
	TargetDeprecation = promotion.TargetDeprecation
	// TargetDeprecationMessage fills ir.Deprecation.Message.
	TargetDeprecationMessage = promotion.TargetDeprecationMessage
	// TargetDeprecationSince fills ir.Deprecation.Since.
	TargetDeprecationSince = promotion.TargetDeprecationSince
	// TargetDeprecationRemovalVersion fills ir.Deprecation.RemovalVersion.
	TargetDeprecationRemovalVersion = promotion.TargetDeprecationRemovalVersion
	// TargetDeprecationRemovalDate fills ir.Deprecation.RemovalDate.
	TargetDeprecationRemovalDate = promotion.TargetDeprecationRemovalDate
	// TargetDeprecationReplacedBy fills ir.Deprecation.ReplacedBy.
	TargetDeprecationReplacedBy = promotion.TargetDeprecationReplacedBy
	// TargetEnumOpen clears ir.Enum.Closed, or ir.Union.Closed on the union a
	// mixed enum lowers to.
	TargetEnumOpen = promotion.TargetEnumOpen
	// TargetUnionOpen clears ir.Union.Closed on a union a oneOf or anyOf lowers
	// to.
	TargetUnionOpen = promotion.TargetUnionOpen
	// TargetStability fills ir.Operation.Stability.
	TargetStability = promotion.TargetStability
	// TargetRedaction asks for a value to be redacted.
	TargetRedaction = promotion.TargetRedaction
	// TargetAllowReserved sets ir.HTTPParamBinding.AllowReserved on a parameter
	// writing no allowReserved.
	TargetAllowReserved = promotion.TargetAllowReserved
	// TargetServerName names an ir.Server the document names in no other way.
	TargetServerName = promotion.TargetServerName
	// TargetTokenEndpointAuthMethods fills
	// ir.OAuthFlow.TokenEndpointAuthMethods.
	TargetTokenEndpointAuthMethods = promotion.TargetTokenEndpointAuthMethods
	// TargetPaginationCursor fills the InputCursor of a cursor ir.Pagination.
	TargetPaginationCursor = promotion.TargetPaginationCursor
	// TargetPaginationOffset fills the InputCursor of an offset ir.Pagination.
	TargetPaginationOffset = promotion.TargetPaginationOffset
	// TargetPaginationPage fills the InputCursor of a page ir.Pagination.
	TargetPaginationPage = promotion.TargetPaginationPage
	// TargetPaginationLimit fills ir.Pagination.InputLimit.
	TargetPaginationLimit = promotion.TargetPaginationLimit
	// TargetPaginationItems fills ir.Pagination.Items.
	TargetPaginationItems = promotion.TargetPaginationItems
	// TargetPaginationNextCursor fills ir.Pagination.NextCursor.
	TargetPaginationNextCursor = promotion.TargetPaginationNextCursor
	// TargetPaginationHasMore fills ir.Pagination.HasMore, and the stop
	// ir.PageStopNoMore beside it.
	TargetPaginationHasMore = promotion.TargetPaginationHasMore
	// TargetPaginationNextLink fills ir.Pagination.NextLink.
	TargetPaginationNextLink = promotion.TargetPaginationNextLink
	// TargetPaginationTotalCount fills ir.Pagination.TotalCount.
	TargetPaginationTotalCount = promotion.TargetPaginationTotalCount
	// TargetPaginationTotalPages fills ir.Pagination.TotalPages.
	TargetPaginationTotalPages = promotion.TargetPaginationTotalPages
	// TargetStreamTerminator fills ir.StreamDetail.Terminator, from a key on a
	// streaming content of a success response or on the operation.
	TargetStreamTerminator = promotion.TargetStreamTerminator
	// TargetStreamCondition fills ir.StreamDetail.Condition, from a key on the
	// operation naming an input of its request.
	TargetStreamCondition = promotion.TargetStreamCondition
	// TargetParamChoices fills ir.Operation.ParamChoices, from a key on the
	// operation naming alternatives among its parameters.
	TargetParamChoices = promotion.TargetParamChoices
)

// NullableInference is the nullable-inference policy: whether a null a schema
// spells, by `nullable: true` or beside a $ref, widens what it is written on. It
// is another injectable-policy seam (architecture principle 6), and is named
// here rather than restated for the reason GroupingStrategy is.
type NullableInference = schemactx.NullableInference

// NullableInferenceHeuristic is the name ir.TypeRef.Inferred carries on a
// reference whose null the nullable-inference policy read in.
const NullableInferenceHeuristic = schemactx.NullableInferenceHeuristic

// DiscriminatorInference is the discriminator-inference policy: whether a
// union's tags are read off the strings each variant pins its tag property
// to, where the document declares no mapping or no discriminator, and a
// subtype's off the strings it admits, where it is routed by name. It is another
// injectable-policy seam (architecture principle 6), and is named here rather
// than restated for the reason GroupingStrategy is.
type DiscriminatorInference = schemactx.DiscriminatorInference

// DiscriminatorInferenceHeuristic is the name a union's Provenance.Inferred
// carries where the discriminator-inference policy filled its discriminator,
// and a subtype's where it read its tag.
const DiscriminatorInferenceHeuristic = schemactx.DiscriminatorInferenceHeuristic

// KindInference is the kind-inference policy: whether a schema naming no kind
// lowers as one writing the type its shape keywords speak of. It is another
// injectable-policy seam (architecture principle 6), named here for the reason
// GroupingStrategy is.
type KindInference = schemactx.KindInference

// KindInferenceHeuristic is the name a type node's Provenance.Inferred carries
// where the kind-inference policy read its kind off its shape keywords.
const KindInferenceHeuristic = schemactx.KindInferenceHeuristic

// IdempotencyInference is the idempotency policy: whether an operation
// declaring an `Idempotency-Key` header parameter, and no idempotency, takes it
// as its idempotency token. It is another injectable-policy seam (architecture
// principle 6), named here for the reason GroupingStrategy is.
type IdempotencyInference = httpconventions.IdempotencyInference

// IdempotencyInferenceHeuristic is the name an operation's Provenance.Inferred
// carries where the idempotency policy read its token.
const IdempotencyInferenceHeuristic = httpconventions.IdempotencyInferenceHeuristic

// SecretInference is the secret policy: whether a parameter, a header or a
// property whose name says it holds a credential, and whose value is text, is
// redacted where the document asks for no redaction. It is another
// injectable-policy seam (architecture principle 6), named here for the reason
// GroupingStrategy is.
type SecretInference = httpconventions.SecretInference

// SecretInferenceHeuristic is the name a parameter's, a header's or a
// property's Provenance.Inferred carries where the secret policy set its
// Secret.
const SecretInferenceHeuristic = httpconventions.SecretInferenceHeuristic

// HTTPDateInference is the HTTP-date policy: whether a response header whose
// field an RFC defines as an HTTP-date, and whose schema declares a date-time
// with no encoding, is written and read as an HTTP-date. It is another
// injectable-policy seam (architecture principle 6), named here for the reason
// GroupingStrategy is.
type HTTPDateInference = httpconventions.HTTPDateInference

// HTTPDateInferenceHeuristic is the name a header's Provenance.Inferred
// carries where the HTTP-date policy set its Encoding.
const HTTPDateInferenceHeuristic = httpconventions.HTTPDateInferenceHeuristic

// ReplacementInference is the replacement policy: whether a deprecation whose
// message names what to use instead, in a form the document's entities
// resolve, names it in ReplacedBy too. It is another injectable-policy seam
// (architecture principle 6), named here for the reason GroupingStrategy is.
type ReplacementInference = deprecation.Inference

// ReplacementInferenceHeuristic is the name a deprecated node's
// Provenance.Inferred carries where the replacement policy read its
// replacements out of the message.
const ReplacementInferenceHeuristic = deprecation.InferenceHeuristic

// TitleNames is the title-names policy: whether a schema's title names the
// anonymous node built from it, in place of the hint its position composes.
// It is another injectable-policy seam (architecture principle 6), and is
// named here rather than restated for the reason GroupingStrategy is.
type TitleNames = schemactx.TitleNames

// PaginationInference is the pagination-inference policy: whether an
// operation's pagination is read off the names of its query parameters and of
// its success responses' members. It is another injectable-policy seam
// (architecture principle 6), and is named here rather than restated for the
// reason GroupingStrategy is.
type PaginationInference = pagination.Inference

// PaginationInferenceHeuristic is the name an operation's Provenance.Inferred
// carries where the pagination-inference policy filled its Pagination.
const PaginationInferenceHeuristic = pagination.InferenceHeuristic

// DefaultExtensionPromotions returns the extension-to-field mapping applied
// when the caller names none. It is exported so a caller changing the mapping
// can start from it rather than transcribe it.
func DefaultExtensionPromotions() map[ExtensionTarget][]ExtensionSource {
	return promotion.DefaultExtensionPromotions()
}

// Options configures the OpenAPI compiler. It is the concrete type this
// compiler expects in compilers.Options.FormatOptions; the zero value is valid
// and normalized by withDefaults.
//
// It stays whole here while each phase below takes its own input projected from
// it — load.Options, and the strategy the lowering context carries. Its shape is
// a published contract, since a caller outside this package constructs this
// exact type by field, and most of it describes work no single phase does.
type Options struct {
	// Grouping selects the operation-grouping strategy.
	Grouping GroupingStrategy `json:"grouping,omitempty"`
	// GroupingExtension is what GroupByExtension reads, set as text by the
	// options grouping-key, grouping-lists, grouping-aliases and
	// grouping-fallback, and refused with any other strategy. Naming neither Key
	// nor Lists reads DefaultGroupingExtension's, its Aliases unless the caller
	// names one, and naming one without the other is refused, since conventions
	// disagree on a list. Fallback defaults to GroupByTags.
	GroupingExtension GroupingExtension `json:"groupingExtension,omitzero"`
	// StreamingInference selects which media types imply a stream. The zero value is
	// the default list, on; a caller who wants only what a document declares
	// disables it.
	StreamingInference StreamingInference `json:"streamingInference"`
	// BinaryInference selects which media types make a file of a body or part whose
	// schema says no more than that it is a string. The zero value is the
	// default list, on; a caller who wants only what a document declares
	// disables it.
	BinaryInference BinaryInference `json:"binaryInference"`

	// Promotions selects which vendor extensions are read into typed IR fields.
	// The zero value is the default mapping, on; a caller who wants extensions
	// kept verbatim and nothing more disables it.
	Promotions ExtensionPromotions `json:"promotions"`
	// NullableInference selects whether a null a schema spells widens what it is
	// written on, a reference it decides marked as inferred. The zero value is
	// on; a caller who wants only what the document's version says disables it.
	NullableInference NullableInference `json:"nullableInference"`
	// DiscriminatorInference selects whether a union's tags are read off the
	// strings each variant pins its tag property to, where the document
	// declares no mapping or no discriminator, and a subtype's routed by name
	// off the strings it admits, what it reads marked as inferred. The zero value is on;
	// a caller who wants only what the document declares disables it.
	DiscriminatorInference DiscriminatorInference `json:"discriminatorInference"`
	// KindInference selects whether a schema naming no kind lowers as one
	// writing the type its shape keywords speak of, the node marked as
	// inferred. The zero value is on; a caller who wants such a schema read as
	// the top type, its keywords kept, disables it.
	KindInference KindInference `json:"kindInference"`
	// IdempotencyInference selects whether an operation declaring an
	// `Idempotency-Key` header parameter, and no idempotency, takes it as its
	// idempotency token, marked as inferred. The zero value is on; a caller who
	// wants only what the document declares disables it.
	IdempotencyInference IdempotencyInference `json:"idempotencyInference"`
	// SecretInference selects whether a parameter, a header or a property whose
	// name says it holds a credential is redacted, marked as inferred. The zero
	// value is on; a caller who wants only the redaction the document asks for
	// disables it.
	SecretInference SecretInference `json:"secretInference"`
	// HTTPDateInference selects whether a date-time response header whose field
	// an RFC defines as an HTTP-date is written and read as one, marked as
	// inferred. The zero value is on; a caller who wants the text the format
	// names disables it.
	HTTPDateInference HTTPDateInference `json:"httpDateInference"`
	// ReplacementInference selects whether a deprecation whose message names
	// what to use instead names it in ReplacedBy too, marked as inferred. The
	// zero value is on; a caller who wants the replacement left in the message
	// disables it.
	ReplacementInference ReplacementInference `json:"replacementInference"`
	// PaginationInference selects whether an operation's pagination is read off
	// the names of its query parameters and of its success responses' members,
	// what it reads marked as inferred. The zero value is on; a caller who wants
	// only what the document declares disables it.
	PaginationInference PaginationInference `json:"paginationInference"`
	// TitleNames selects whether a schema's title names the anonymous node
	// built from it, its title its summary either way. The zero value is on; a
	// caller who wants every such node named by its position disables it.
	TitleNames TitleNames `json:"titleNames"`
	// AllowExternalRefs lets a read of another document leave the directory the
	// source lies in (Source.Location, else Source.Path) for any file and
	// http(s) URLs. Off by default, since a spec is untrusted: reads stay
	// inside that directory, symbolic links included, and follow relative
	// references alone. On or off, a reference in a document read over
	// http(s) reads only http(s) URLs.
	//
	// Reads go through compilers.Options.Reader; with none, nothing is read.
	// Each document read is a Document.Sources entry, and what it declares is
	// lowered there. One past the source's budgets or pre-parse refusals fails
	// each reference naming it.
	AllowExternalRefs bool `json:"allowExternalRefs"`
	// URIMappings maps where the documents named under a URI prefix are read
	// from, as the caller writes it: nothing is mapped unless it is written
	// here. Each is applied where a document is opened, before any read judges
	// it, and never to an $id or a $self, which keeps the URI it writes
	// (docs/compilers/openapi.md#references).
	URIMappings []URIMapping `json:"uriMappings,omitempty"`
	// Overlay is an OpenAPI Overlay document to apply to the source before
	// lowering, or nil for none. It is the source-document patching hook
	// architecture §2.2 names, and is deliberately not the IR overlay pass beside
	// it: a fix that has to land before naming and hoisting heuristics read the
	// broken shape cannot be made afterwards.
	Overlay *Overlay `json:"overlay,omitzero"`
	// Limits bounds how large an input this compile will lower. The zero value
	// takes every default.
	Limits Limits `json:"limits"`
}

// Compiled-in defaults for Limits, each calibrated against measured documents
// rather than chosen round. The measurements are of three flagship public
// descriptions, taken 2026-08-09: GitHub's REST API (12,920,264 bytes, 471,735
// parsed YAML nodes, largest enum 53 members), Stripe's (7,967,776 bytes,
// 265,846 nodes, largest enum 599 members) and Kubernetes' aggregated Swagger
// (4,475,339 bytes, 138,990 nodes, no enum at all).
const (
	// DefaultMaxSourceBytes is the byte budget: 64 MiB, a 5.2x margin over the
	// largest measured description. It is the only budget enforceable before a
	// YAML source is parsed, which is why it is the loosest — it exists to bound
	// that parse, and everything finer is measured after it. A JSON text is
	// held to the node budget as it is read.
	DefaultMaxSourceBytes = 1 << 26
	// DefaultMaxSourceNodes is the parsed-node budget: 2,097,152, a 4.4x margin
	// over the largest measured description. Node count, not byte count, is what
	// the phases after the parse cost — building the typed model and resolving
	// its references peaked at 1.5 GB of RSS for GitHub's 471,735 nodes — so this
	// is the budget that bounds a compile, and the byte budget above is only what
	// gets a document far enough to be counted.
	DefaultMaxSourceNodes = 1 << 21
	// DefaultMaxEnumMembers is the per-enum member budget: 65,536, a 109x margin
	// over the largest measured enum and roughly 7x the largest registry an API
	// might reasonably inline (IATA airport codes, BCP-47 language subtags, both
	// under 10,000 entries).
	//
	// An enum's IR cost per source node is disproportionate: every member becomes
	// an ir.EnumMember, and a heterogeneous enum adds a hoisted Literal type and a
	// union variant per member. One 1,000,000-member enum turned 10 MB of source
	// into 2.6 GB of peak RSS while well inside the node budget above (GitHub #75).
	// An enum at this budget compiles in under 200 MB.
	DefaultMaxEnumMembers = 1 << 16
	// DefaultMaxAliasSurplus is the alias budget: 262,144 nodes that YAML
	// aliases may add to a document beyond its own. The three descriptions
	// above barely alias, so it is measured against 1,693 real OpenAPI and
	// Swagger specs, those three among them and 199 chosen for their anchors,
	// whose largest surplus is 15,727 nodes: a 16.7x margin.
	//
	// It bounds the memory an alias-heavy document can cost, since the parser
	// builds a fresh subtree for every path through an alias
	// (docs/parser-library.md#alias-expansion), and, unlike a relative bound,
	// padding cannot lift it: at 1<<20 a purpose-built 93 KiB document peaked
	// at 4.4 GiB; at this default the largest one accepted peaks at 1.65 GiB.
	DefaultMaxAliasSurplus = 1 << 18
	// DefaultMaxExternalDocuments is the document budget: 16,384, a 4.7x margin
	// over the 3,476 files the $refs of DigitalOcean's public API description
	// reach, counted 2026-10-18, the largest split description found. The three
	// above are single files, and a description split per resource or per
	// schema is what reading external documents is for.
	DefaultMaxExternalDocuments = 1 << 14
	// DefaultMaxReferenceExpansion is the reference-expansion budget:
	// 16,777,216, a 4.3x margin over the 3,919,648 that the $refs of Microsoft
	// Graph's description of its generally available API copy, the most of the
	// descriptions the source budgets admit, measured 2026-11-04. Its beta
	// API's, past those budgets, copies 6,614,806, GitHub's REST API
	// description 3,121,777, Cloudflare's 270,530, and none of 1,840 others
	// more than 2,216,018. The costliest document built to spend it, a response
	// of inline headers, peaks near 5.6 GB writing its IR to standard output,
	// about what Microsoft Graph's description costs there (5.8 GB).
	DefaultMaxReferenceExpansion = 1 << 24
)

// Limits bounds the size and cardinality of one compile, so a legal but
// pathologically large input is refused with a diagnostic rather than left to
// exhaust the host (GitHub #75).
//
// It is policy, not semantics (architecture principle 6): what counts as
// pathological depends on the machine, so each budget is the caller's. Zero
// takes the documented default and a negative value means unbounded, except
// where a field says a constant beside its budget still applies.
//
// Other bounds, such as schema nesting depth, are constants beside the code that
// walks them: no caller could legitimately want more.
type Limits struct {
	// MaxSourceBytes bounds one source document's size in bytes, checked before
	// it is parsed; it is the compiler's SourceLimit, so a caller reads a source
	// no further than it allows. It binds the same way on an overlay and on a
	// document an external reference names, each read no further.
	MaxSourceBytes int `json:"maxSourceBytes,omitzero"`
	// MaxSourceNodes bounds the nodes one document holds as it is read: the
	// source, the overlay and each document an external reference names, a
	// JSON text read no further than the first node past it and a YAML text
	// counted once parsed, before the typed model or the resolver builds from
	// it. It also bounds the tree an overlay leaves: an action that would build
	// past it is refused before it builds anything, so no overlay lifts a
	// source past it. What references reach in an external document is
	// validated within this budget plus MaxAliasSurplus.
	MaxSourceNodes int `json:"maxSourceNodes,omitzero"`
	// MaxEnumMembers bounds the members of a single enum. An enum past it lowers
	// as the top type with an error diagnostic naming the budget; the rest of the
	// document still lowers.
	MaxEnumMembers int `json:"maxEnumMembers,omitzero"`
	// MaxAliasSurplus bounds the nodes YAML aliases may add to a source
	// document or its overlay: its cost with every alias expanded
	// (docs/parser-library.md#alias-expansion), less its cost as written. A
	// source past it is refused before the model is built, an overlay before it
	// is applied, an external document before the resolver builds from it.
	//
	// Turning it off leaves alias refusal on: a document expanding past both
	// 128 times its own size and 32,768 nodes is refused anyway, as
	// openapi/alias-amplification, not openapi/budget-exceeded, so only
	// expansion up to the larger of the two goes unchecked. A document without
	// aliases adds nothing.
	MaxAliasSurplus int `json:"maxAliasSurplus,omitzero"`
	// MaxExternalDocuments bounds the documents external references read in one
	// compile: each file and each URL, read once however many references name
	// it. A document past it is not read, each reference into it is reported
	// unresolved, and the compile reports openapi/budget-exceeded once. It
	// bounds how many documents are read, not their size, which MaxSourceBytes
	// and MaxSourceNodes bound one at a time
	// (docs/compilers/openapi.md#source-budgets).
	MaxExternalDocuments int `json:"maxExternalDocuments,omitzero"`
	// MaxReferenceExpansion bounds what lowering copies through $refs and path
	// items. A declaration a $ref names, a schema aside, lowers again at every
	// $ref naming it, so each is charged what its chain's declarations weigh,
	// each component alias included: one for each YAML node, a YAML alias as a
	// copy of what it names, and one for each byte of scalar text, but one for a
	// schema, which lowers once. Each additionalOperations entry is charged its
	// copy of what its path item declares. A document past it is refused as
	// openapi/budget-exceeded, compiling to no Document.
	MaxReferenceExpansion int `json:"maxReferenceExpansion,omitzero"`
}

// URIMapping maps the documents a URI prefix names to where their bytes are:
// the URI Prefix + rest is read at Location + rest. Prefix is an absolute
// URI ending in "/", with no query or fragment. Location is a directory, a
// relative one read against the source's, or an http(s) URL ending in "/".
type URIMapping struct {
	Prefix   string `json:"prefix"`
	Location string `json:"location"`
}

// Overlay is one OpenAPI Overlay document and how strictly to apply it.
//
// The document arrives as bytes, or is read through compilers.Options.Reader,
// as every document beyond the source is, within the source's byte budget. A
// programmatic caller sets this through engine.RunOptions.TypedCompilerOptions; a
// caller with only text names the file with the "overlay" setting.
//
// An applied overlay becomes a second entry in Document.Sources, and every
// position it introduced or rewrote names that entry as its Provenance.Source.
// Positions it left alone keep the source's line and column, since the overlay
// applies to the parsed tree, not to re-serialised bytes.
type Overlay struct {
	// Path names the overlay document, and is recorded as its SourceInfo path.
	// With empty Data, it is the local file Compile reads through
	// compilers.Options.Reader; an empty path or an http(s) URL is refused.
	Path string `json:"path,omitempty"`
	// Data is the overlay document's bytes, or empty to read the one Path
	// names: no overlay document is empty.
	Data []byte `json:"data,omitempty"`
	// Lax turns off strict application.
	//
	// Strict — the zero value — is the default because an action whose selector
	// matches nothing is nearly always a typo in a JSONPath, and an overlay that
	// silently does nothing ships an SDK missing the very fix it was written to
	// make. Under strict such an action refuses the compile; under lax it is
	// reported as a warning, and the rest of the overlay applies.
	Lax bool `json:"lax,omitzero"`
}

// withDefaults returns a copy of o with unset fields filled from the defaults.
// The budgets keep the caller's spelling: each is read where it is projected
// onto the phase that keeps it (see loadOptions), its default beside it.
func (o Options) withDefaults() Options {
	if o.Grouping == "" {
		o.Grouping = GroupByTags
	}
	if o.Grouping != GroupByExtension {
		return o
	}
	if o.GroupingExtension.Key == "" && o.GroupingExtension.Lists == "" {
		def := DefaultGroupingExtension()
		def.Fallback = o.GroupingExtension.Fallback
		if o.GroupingExtension.Aliases != "" {
			def.Aliases = o.GroupingExtension.Aliases
		}
		o.GroupingExtension = def
	}
	if o.GroupingExtension.Fallback == "" {
		o.GroupingExtension.Fallback = GroupByTags
	}
	return o
}

// checkGrouping refuses a grouping o cannot honour, o having its defaults: a
// strategy it does not name, as the text option refuses one, and a grouping
// extension it cannot read as asked: one beside another strategy, a key naming
// no extension, a key or list reading without the other, an aliases key naming
// no extension or the key itself, and a fallback that is not a strategy an
// operation stating no path can be grouped by. Each error names the text option
// setting the field, as GroupingExtension's doc pairs them.
func (o Options) checkGrouping() error {
	if err := checkStrategy(o.Grouping); err != nil {
		return err
	}
	ext := o.GroupingExtension
	if o.Grouping != GroupByExtension {
		if ext != (GroupingExtension{}) {
			return fmt.Errorf("openapi: options %q, %q, %q and %q apply only with %q set to %q",
				optGroupingKey, optGroupingLists, optGroupingAliases, optGroupingFallback, optGrouping, GroupByExtension)
		}
		return nil
	}
	if !strings.HasPrefix(ext.Key, "x-") {
		return fmt.Errorf("openapi: option %q: want an extension name starting \"x-\", got %q", optGroupingKey, ext.Key)
	}
	if ext.Lists != ListsAreSegments && ext.Lists != ListsAreGroups {
		return fmt.Errorf("openapi: option %q: want %q or %q beside %q, as conventions disagree on what a list means, got %q",
			optGroupingLists, ListsAreSegments, ListsAreGroups, optGroupingKey, ext.Lists)
	}
	if ext.Aliases != "" && (!strings.HasPrefix(ext.Aliases, "x-") || ext.Aliases == ext.Key) {
		return fmt.Errorf("openapi: option %q: want an extension name starting \"x-\" other than %q's, got %q",
			optGroupingAliases, optGroupingKey, ext.Aliases)
	}
	if ext.Fallback != GroupByTags && ext.Fallback != GroupByPathPrefix {
		return fmt.Errorf("openapi: option %q: want %q or %q, got %q",
			optGroupingFallback, GroupByTags, GroupByPathPrefix, ext.Fallback)
	}
	return nil
}

// The option names Options answers to as text. They are this compiler's own
// vocabulary: a caller writes them without knowing which compiler reads them,
// and nothing above this package holds the list.
const (
	optGrouping              = "grouping"
	optGroupingKey           = "grouping-key"
	optGroupingLists         = "grouping-lists"
	optGroupingAliases       = "grouping-aliases"
	optGroupingFallback      = "grouping-fallback"
	optAllowExternalRefs     = "allow-external-refs"
	optRefMap                = "ref-map"
	optOverlay               = "overlay"
	optOverlayAllowUnmatched = "overlay-allow-unmatched"
	optStreamingMedia        = "streaming-media"
	optBinaryMedia           = "binary-media"
	optPromotions            = "promotions"
	optPromotionTargets      = "promotion-targets"
	optPromotionPrefixes     = "promotion-prefixes"
)

// switchOptions maps the name of each policy in options that text turns on or
// off to the field saying it is off: the text names a policy as on or off, and
// the Go field its being off, as each policy's Disabled does. A name is the
// marker the policy leaves on what it fills
// (docs/compilers/openapi.md#policies), except for promotions (matching
// promotion-targets and promotion-prefixes) and title-names, which leaves none.
func switchOptions(options *Options) map[string]*bool {
	return map[string]*bool{
		string(NullableInferenceHeuristic):             &options.NullableInference.Disabled,
		string(DiscriminatorInferenceHeuristic):        &options.DiscriminatorInference.Disabled,
		string(KindInferenceHeuristic):                 &options.KindInference.Disabled,
		string(IdempotencyInferenceHeuristic):          &options.IdempotencyInference.Disabled,
		string(SecretInferenceHeuristic):               &options.SecretInference.Disabled,
		string(HTTPDateInferenceHeuristic):             &options.HTTPDateInference.Disabled,
		string(ReplacementInferenceHeuristic):          &options.ReplacementInference.Disabled,
		string(PaginationInferenceHeuristic):           &options.PaginationInference.Disabled,
		optPromotions:                                  &options.Promotions.Disabled,
		string(servicectx.StreamingInferenceHeuristic): &options.StreamingInference.Disabled,
		string(servicectx.BinaryInferenceHeuristic):    &options.BinaryInference.Disabled,
		"title-names":                                  &options.TitleNames.Disabled,
	}
}

// limitOptions maps the name of each budget in limits to the field it sets, so
// a caller holding only text sets the budgets a Go caller does.
func limitOptions(limits *Limits) map[string]*int {
	return map[string]*int{
		"max-source-bytes":        &limits.MaxSourceBytes,
		"max-source-nodes":        &limits.MaxSourceNodes,
		"max-enum-members":        &limits.MaxEnumMembers,
		"max-alias-surplus":       &limits.MaxAliasSurplus,
		"max-external-documents":  &limits.MaxExternalDocuments,
		"max-reference-expansion": &limits.MaxReferenceExpansion,
	}
}

// DecodeOptions implements compilers.Compiler: it turns textual settings into
// an Options value. Settings are read in sorted order so that a set with two
// bad values always reports the same one. An overlay is named, not read: the
// compile reads it.
func (*Compiler) DecodeOptions(set compilers.OptionSet) (any, error) {
	var decode optionDecode
	settings := decode.settings()
	for _, key := range slices.Sorted(maps.Keys(set.Settings)) {
		read, known := settings[key]
		if !known {
			return nil, fmt.Errorf("openapi: unknown option %q (known: %s)",
				key, strings.Join(slices.Sorted(maps.Keys(settings)), ", "))
		}
		if err := read(key, set.Settings[key]); err != nil {
			return nil, err
		}
	}
	opts, err := decode.finish()
	if err != nil {
		return nil, err
	}
	return opts, nil
}

// optionDecode is an Options under construction. The overlay is described by two
// settings — the document and how strictly to apply it — so it is assembled once
// every setting has been read, and neither order of the two changes the result.
type optionDecode struct {
	opts        Options
	overlayPath string
	lax         bool
	laxSet      bool
}

// settingReader reads value, the text of the setting key names, into what the
// setting sets.
type settingReader func(key, value string) error

// settings maps the name of each setting of the vocabulary to what reads its
// value into d.
func (d *optionDecode) settings() map[string]settingReader {
	extension := &d.opts.GroupingExtension
	settings := map[string]settingReader{
		optGrouping:              func(_, value string) error { return decodeGrouping(&d.opts.Grouping, value) },
		optGroupingKey:           readerInto(&extension.Key, decodeText),
		optGroupingLists:         readerInto(&extension.Lists, decodeText),
		optGroupingAliases:       readerInto(&extension.Aliases, decodeText),
		optGroupingFallback:      readerInto(&extension.Fallback, decodeText),
		optAllowExternalRefs:     readerInto(&d.opts.AllowExternalRefs, decodeBool),
		optRefMap:                func(_, value string) error { return decodeURIMappings(&d.opts.URIMappings, value) },
		optOverlay:               d.overlay,
		optOverlayAllowUnmatched: func(key, value string) error { d.laxSet = true; return decodeBool(&d.lax, key, value) },
		optStreamingMedia:        readerInto(&d.opts.StreamingInference.MediaTypes, decodeMediaList),
		optBinaryMedia:           readerInto(&d.opts.BinaryInference.MediaTypes, decodeMediaList),
		optPromotionTargets:      func(_, value string) error { return decodePromotionTargets(&d.opts.Promotions.Targets, value) },
		optPromotionPrefixes: func(_, value string) error {
			d.opts.Promotions.Prefixes = strings.Split(value, ",")
			return nil
		},
	}
	for name, disabled := range switchOptions(&d.opts) {
		settings[name] = func(key, value string) error {
			on := true
			err := decodeBool(&on, key, value)
			*disabled = !on
			return err
		}
	}
	for name, limit := range limitOptions(&d.opts.Limits) {
		settings[name] = readerInto(limit, decodeBudget)
	}
	return settings
}

// readerInto returns the reader storing in out what decode reads.
func readerInto[T any](out *T, decode func(out *T, key, value string) error) settingReader {
	return func(key, value string) error { return decode(out, key, value) }
}

// overlay reads the path of the overlay document. An empty path is refused
// rather than read as "no overlay". Taking it would apply none while the caller
// believes one was applied, and would then blame optOverlayAllowUnmatched for
// applying without an overlay the caller did in fact name.
func (d *optionDecode) overlay(key, value string) error {
	if value == "" {
		return fmt.Errorf("openapi: option %q: want a file path, got an empty value", key)
	}
	d.overlayPath = value
	return nil
}

// finish assembles the decoded Options, naming the overlay document a setting
// named, for the compile to read.
func (d *optionDecode) finish() (Options, error) {
	if err := d.opts.withDefaults().checkGrouping(); err != nil {
		return Options{}, err
	}
	if err := d.opts.Promotions.Check(); err != nil {
		return Options{}, fmt.Errorf("openapi: options %q, %q and %q: %w",
			optPromotions, optPromotionTargets, optPromotionPrefixes, err)
	}
	if d.overlayPath == "" {
		if d.laxSet {
			return Options{}, fmt.Errorf("openapi: option %q applies only with %q",
				optOverlayAllowUnmatched, optOverlay)
		}
		return d.opts, nil
	}
	d.opts.Overlay = &Overlay{Path: d.overlayPath, Lax: d.lax}
	return d.opts, nil
}

// decodeText reads one of the settings that fill GroupingExtension. An empty
// value is refused rather than read as unset, which would take a default the
// caller did not ask for; what a value must be is checked once the set is whole
// (checkGrouping), as one field's validity can turn on another's.
func decodeText[T string | ExtensionLists | GroupingStrategy](out *T, key, value string) error {
	if value == "" {
		return fmt.Errorf("openapi: option %q: want a value, got an empty one", key)
	}
	*out = T(value)
	return nil
}

// decodeGrouping reads a grouping strategy by its own name, which is the same
// string the JSON form uses.
func decodeGrouping(out *GroupingStrategy, value string) error {
	strategy := GroupingStrategy(value)
	if err := checkStrategy(strategy); err != nil {
		return err
	}
	*out = strategy
	return nil
}

// checkStrategy refuses a grouping strategy the compiler does not name, in the
// words of the text option, so a Go caller's misspelling is refused as the
// text one is rather than grouped by tags.
func checkStrategy(strategy GroupingStrategy) error {
	switch strategy {
	case GroupByTags, GroupByPathPrefix, GroupByExtension:
		return nil
	default:
		return fmt.Errorf("openapi: option %q: want %q, %q or %q, got %q",
			optGrouping, GroupByTags, GroupByPathPrefix, GroupByExtension, strategy)
	}
}

// decodePromotionTargets reads the promotion mapping's text: the JSON object
// ExtensionPromotions.Targets encodes as, from each target to its sources in
// order of precedence. A member no source declares is refused rather than
// dropped, as a misspelt one would read less than the caller asked; what the
// mapping names is checked once the set is whole (ExtensionPromotions.Check).
func decodePromotionTargets(out *map[ExtensionTarget][]ExtensionSource, value string) error {
	var targets map[ExtensionTarget][]ExtensionSource
	if err := json.Unmarshal([]byte(value), &targets, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("openapi: option %q: want a JSON object from each target to its sources: %w",
			optPromotionTargets, jsonerror.Format(err))
	}
	if len(targets) == 0 {
		return fmt.Errorf("openapi: option %q: want a target, got none; %q turns promotion off",
			optPromotionTargets, optPromotions)
	}
	*out = targets
	return nil
}

// decodeURIMappings reads value as mappings separated by commas, each split at
// the first "=" that follows a "/", so a prefix with no "=" in its path and a
// location naming a URL both read; each is held to mappingsOf.
func decodeURIMappings(out *[]URIMapping, value string) error {
	var ls []URIMapping
	for pair := range strings.SplitSeq(value, ",") {
		slash := strings.Index(pair, "/")
		eq := strings.Index(pair[max(slash, 0):], "=")
		if slash < 0 || eq < 0 {
			return fmt.Errorf("openapi: option %q: want prefix=location pairs separated by commas, got %q",
				optRefMap, pair)
		}
		ls = append(ls, URIMapping{Prefix: pair[:slash+eq], Location: pair[slash+eq+1:]})
	}
	if _, err := mappingsOf(ls); err != nil {
		return err
	}
	*out = ls
	return nil
}

// mappingsOf is ls as the load phase reads it, each prefix spelled as a located
// URL is (reftable.NormalURI), or why a prefix match could mistake one: a
// prefix that is no absolute URI, holds a query or a fragment, or ends in no
// "/" (else "https://e.com/x" would match "https://e.com/xy/b.yaml"), one
// prefix written twice however it is spelled, an empty location, and a URL
// location ending in no "/", which the rest of a URL would be appended to as
// the end of its last segment.
func mappingsOf(ls []URIMapping) ([]load.Mapping, error) {
	out := make([]load.Mapping, 0, len(ls))
	seen := map[string]bool{}
	for _, mapping := range ls {
		u, err := url.Parse(mapping.Prefix)
		switch {
		case err != nil || !u.IsAbs() || u.Opaque != "":
			return nil, fmt.Errorf("openapi: option %q: the prefix %q is no absolute URI", optRefMap, mapping.Prefix)
		case u.RawQuery != "" || u.ForceQuery || strings.Contains(mapping.Prefix, "#"):
			return nil, fmt.Errorf("openapi: option %q: the prefix %q holds a query or a fragment", optRefMap, mapping.Prefix)
		case !strings.HasSuffix(mapping.Prefix, "/"):
			return nil, fmt.Errorf("openapi: option %q: the prefix %q ends in no \"/\"", optRefMap, mapping.Prefix)
		case mapping.Location == "":
			return nil, fmt.Errorf("openapi: option %q: the prefix %q maps to no location", optRefMap, mapping.Prefix)
		case docpath.IsURL(mapping.Location) && !strings.HasSuffix(mapping.Location, "/"):
			return nil, fmt.Errorf("openapi: option %q: the location %q is a URL ending in no \"/\"", optRefMap, mapping.Location)
		case seen[reftable.NormalURI(u)]:
			return nil, fmt.Errorf("openapi: option %q: the prefix %q is mapped twice", optRefMap, mapping.Prefix)
		}
		seen[reftable.NormalURI(u)] = true
		out = append(out, load.Mapping{Prefix: reftable.NormalURI(u), Location: mapping.Location})
	}
	return out, nil
}

// decodeMediaList reads the media list of the setting key, streaming's or
// binary's: entries separated by commas, which no media type holds outside a
// parameter's quotes. An entry that is neither a media type nor a suffix is
// refused rather than kept: it could match nothing, and the list it sits in
// replaces the default.
func decodeMediaList(out *[]string, key, value string) error {
	entries := strings.Split(value, ",")
	for i, entry := range entries {
		entries[i] = strings.TrimSpace(entry)
		if !namesMedia(entries[i]) {
			return fmt.Errorf("openapi: option %q: want media types or +suffixes separated by commas, got %q",
				key, value)
		}
	}
	*out = entries
	return nil
}

// namesMedia reports whether entry has the form of a structured suffix or of a
// media type: `+suffix`, or `type/subtype`, each with any parameters. A suffix
// holds no second plus: a media type's starts at its last one, so `+a+b` could
// match nothing.
func namesMedia(entry string) bool {
	name, _, err := mime.ParseMediaType(entry)
	if err != nil {
		return false
	}
	if suffix, ok := strings.CutPrefix(name, "+"); ok {
		return suffix != "" && !strings.ContainsAny(suffix, "/+")
	}
	return strings.Contains(name, "/")
}

// decodeBudget reads a budget setting: a decimal integer, read as the Limits
// field it sets reads it, zero taking the default and a negative value none.
func decodeBudget(out *int, key, value string) error {
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("openapi: option %q: want an integer (0 for the default, negative for none), got %q",
			key, value)
	}
	*out = parsed
	return nil
}

// decodeBool reads a boolean setting, spelled as strconv.ParseBool accepts it.
func decodeBool(out *bool, key, value string) error {
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fmt.Errorf("openapi: option %q: want a boolean, got %q", key, value)
	}
	*out = parsed
	return nil
}
