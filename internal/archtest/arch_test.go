// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir/irtest"
)

const module = "github.com/dexpace/morphic"

// subtreeSuffix marks an allowlist entry that admits a whole subtree rather than
// one package.
const subtreeSuffix = "/..."

// rules maps a directory (relative to repo root) to its allowed non-stdlib
// imports; test files are exempt. An unkeyed subdirectory is audited under its
// nearest keyed ancestor's allowlist.
//
// An entry is one exact import path, or a subtree when it ends in "/...". The
// distinction makes "compilers never import each other" expressible:
// compilers/openapi names the contract and framework packages individually, so
// no sibling compiler rides in. Prefer the exact form; a subtree suits an
// external module whose layout is not ours to enumerate, or a compiler's own
// internal tree.
var rules = map[string][]string{
	// What runs code the caller does not own, turns a panic in it into an
	// error, and quotes what that code says. It is below every package that
	// runs such code, a compiler, a pass or a compiler's own dependency, so it
	// reaches the standard library alone.
	"barrier": {},
	// Scratch state a check reads one collection after another through, which
	// knows no morphic concept, so both checkers share it from below ir.
	"scratchstate": {},
	// The path fold and a portable segment, which name no morphic concept, so
	// it sits beside barrier and below the engine, naming and the manifest,
	// which compare by it.
	"pathfold": {"golang.org/x/text/cases", "golang.org/x/text/unicode/norm"},
	// Tarjan's search for the strongly connected components of a directed
	// graph, which names no morphic concept, so ir and every package above it
	// that condenses a graph share one copy of it from below ir.
	"stronglyconnected": {},
	// The RFC 3339 time and date-time texts, read by their grammar, which name
	// no morphic concept, so ir's time primitives and the compiler's time
	// format share one reading of them from below ir.
	"rfc3339": {},
	// The IR reaches the standard library and the two packages below it alone.
	"ir":          {module + "/rfc3339", module + "/stronglyconnected"},
	"ir/irfacts":  {module + "/ir", module + "/stronglyconnected"},
	"ir/irtest":   {module + "/ir", "github.com/google/go-cmp" + subtreeSuffix},
	"ir/irverify": {module + "/ir", module + "/scratchstate"},
	"compilers":   {module + "/barrier", module + "/ir"},
	// What every compiler shares: the type registry, diagnostics and the naming
	// and ID grammars. It reaches ir alone, so no compiler's vocabulary rides in.
	"compilers/compile": {module + "/ir"},
	"compilers/openapi": {module + "/ir", module + "/compilers", module + "/compilers/compile",
		module + "/compilers/openapi/internal" + subtreeSuffix},
	// The diagnostic vocabulary sits at the bottom of the compiler's own import
	// graph: every package that reports anything reaches it, so it must reach
	// nothing of the compiler's. It reaches ir, and barrier, through which the
	// compiler runs a dependency and quotes what it says. Its own entry says
	// that, rather than letting it inherit the compiler's much wider allowlist
	// by being an unkeyed subdirectory.
	"compilers/openapi/internal/diag": {module + "/barrier", module + "/ir"},
	// The one counting of a compile's work and size against its limits. It
	// reaches the standard library alone, so any package that holds a count to
	// a limit, the lowest of them included, can count through it rather than
	// keep a counter of its own.
	"compilers/openapi/internal/budget": {},
	// The spelling of a JSON Pointer, the library's byte for byte in one
	// allocation. It reaches the standard library alone, so every package
	// appending a token to a pointer, the lowest of them included, can append
	// it here.
	"compilers/openapi/internal/jsonpointer": {},
	// The OpenAPI derivation of an ID from a pointer. It reaches the framework
	// for the grammar wrapped around a path, and the spelling of the path, and
	// nothing else: what is OpenAPI's here is the path, and a package that could
	// reach the compiler would be able to derive one from something other than a
	// source coordinate.
	"compilers/openapi/internal/ids": {
		module + "/ir", module + "/compilers/compile", module + "/compilers/openapi/internal/jsonpointer",
	},
	// Where a finding or a lowered position is placed: which input document
	// supplied a pointer, or a node of a decoded tree. It reaches ir, the YAML
	// node and jsonpointer alone, so the overlay that records an attribution,
	// the scans and checks that place a node and the lowerings that place a
	// pointer reach one answer as a value, without reaching each other.
	"compilers/openapi/internal/provenance": {module + "/ir", "go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// The one classification of a YAML scalar, and value lowering built on it.
	// It reaches ir for the value types, yaml for the node it reads and nodeview
	// for a mapping's members as the parser reads them, and nothing else: a
	// value is decided by its own wire spelling, so a package that could reach
	// the compiler would be able to let a surrounding schema type change what a
	// literal means.
	"compilers/openapi/internal/value": {module + "/ir",
		module + "/compilers/openapi/internal/nodeview", "go.yaml.in/yaml/v3"},
	// The compiler's RFC 9535 query evaluator, over the value a tree names. It
	// reaches nodeview for a mapping's members as the parser reads them, value
	// for a scalar's reading, ir for the decimal a number compares by, budget
	// for the steps a query spends and yaml for the tree, and nothing that
	// reports or lowers: a query selects, and its caller says what that means.
	"compilers/openapi/internal/jsonpath": {module + "/ir",
		module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/value", "go.yaml.in/yaml/v3"},
	// The yaml.v3 nodes tests build trees from: the constructors for the node
	// kinds a parse produces, the `<<` merge key among them. It reaches yaml and
	// nothing else, so any package's internal tests can import it, nodeview's
	// included: an internal test file cannot import a package that imports its
	// own.
	"compilers/openapi/internal/ynode": {"go.yaml.in/yaml/v3"},
	// The OpenAPI Specification's rules as data, and the engine that checks a
	// source tree against them at the minor it declares. It reads the tree
	// through nodeview, reports through diag, counts its work through budget,
	// judges a bound's decimal as the lowering reads it through value, orders
	// pointers as a document writes them through provenance, and reaches
	// nothing that loads or lowers: the table is the compiler's own
	// authority on the specification, so it depends on no parser library.
	"compilers/openapi/internal/specrules": {module + "/ir", module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/provenance",
		module + "/compilers/openapi/internal/value", "go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// The one reading of a $ref fragment, and the spelling the resolver is handed
	// for it (GitHub #911). It reaches the library's reference type for the
	// resolver's own reading and nothing of the compiler, so the scans, the loader
	// and the lowering can all reach it.
	"compilers/openapi/internal/fragment": {"github.com/speakeasy-api/openapi/references"},
	// The one reading of the raw source: mappings read the way the parser reads
	// them, through aliases and `<<` merge keys, and the one bounded walk of a
	// tree. The merge-key predicate is its own, written out and held to the
	// library's by the canary (docs/parser-library.md#merge-keys), so it reaches
	// budget for what its memo may hold and the YAML library alone, and is
	// below every package that reads raw YAML, which reads through it rather
	// than by a reading of its own.
	"compilers/openapi/internal/nodeview": {module + "/compilers/openapi/internal/budget",
		"go.yaml.in/yaml/v3"},
	// Every $ref of the source, a schema's and a reference object's, resolved
	// into a table over the decoded trees, never through the library's resolver
	// (GitHub #558). It reads a tree through nodeview, a fragment through
	// fragment and each object's fields off specrules' rule table, counts its
	// work through budget, condenses a loop of links through stronglyconnected,
	// and reaches nothing of the library's model or of what loads or lowers.
	"compilers/openapi/internal/reftable": {module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/fragment", module + "/compilers/openapi/internal/provenance",
		module + "/compilers/openapi/internal/nodeview", module + "/compilers/openapi/internal/specrules",
		module + "/stronglyconnected", "go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// The typed side of a reftable.ReferenceTargetTable: each schema of the
	// parsed model known by the position it was read at, located through the
	// library's walk, and one the library's decoder builds from raw YAML where
	// the model holds none, behind the compiler's barrier in diag.
	"compilers/openapi/internal/reftable/typed": {module + "/compilers/openapi/internal/reftable",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/nodeview",
		"github.com/speakeasy-api/openapi/jsonschema/oas3", "github.com/speakeasy-api/openapi/marshaller",
		"github.com/speakeasy-api/openapi/walk", "go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// The name of every node the lowering builds, as a function of the
	// documents and the node's coordinate (GitHub #981). It reads the grammar
	// through a reftable.ReferenceTargetTable, the raw tree through nodeview
	// and a $ref's fragment through fragment, composes names in compile's
	// grammar, and reads the words a title or a key spells through ir's. It
	// reaches nothing that lowers, so no lowering can make a name depend on the
	// order it runs in.
	"compilers/openapi/internal/naming": {module + "/ir", module + "/compilers/compile",
		module + "/compilers/openapi/internal/reftable",
		module + "/compilers/openapi/internal/fragment",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/statement", "go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// One walk over the decoded source tree, answering what the pre-lowering
	// refusals would otherwise each walk it to ask. It reaches nodeview for the
	// document root and budget for the steps its measure takes, and nothing
	// else: an index of what the source says is not allowed to depend on what
	// any consumer of it wants to say about that.
	"compilers/openapi/internal/sourcetreestats": {module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/nodeview", "go.yaml.in/yaml/v3"},
	// The pre-lowering refusals. They read the source through nodeview and the
	// index built over it, weigh it against its budgets through budget, report
	// through diag at the place provenance gives a node, and reach no part of
	// the lowering — nothing here has a document to lower yet.
	"compilers/openapi/internal/scan": {module + "/ir",
		module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/provenance",
		module + "/compilers/openapi/internal/sourcetreestats", "go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// What a schema or a carrier says about itself rather than about its shape,
	// plus how a construct is kept verbatim under Unmodeled, the validation-only
	// keywords among them. It reads each schema from its statement and the raw
	// nodes behind what a statement leaves out, those through nodeview and their
	// scalars through value, and holds no opinion about lowering — so it sits
	// below the schema lowering that asks it questions and above nothing that
	// asks it any. It reaches the library's yml package for the tags its decoder
	// accepts as a string, so a field read off a raw node decodes as the parser
	// decodes the fields it models, its extensions package for the extension
	// map of an object that is no schema, budget for the nodes a kept construct
	// may render, and provenance for where what it keeps and reports is placed.
	"compilers/openapi/internal/annotation": {module + "/ir",
		module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/fragment",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/provenance",
		module + "/compilers/openapi/internal/statement",
		module + "/compilers/openapi/internal/value",
		"github.com/speakeasy-api/openapi/extensions",
		"github.com/speakeasy-api/openapi/yml", "go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// What a schema position writes, read once into one value: each key in the
	// slot specrules gives it, each slot's values typed, and the inline allOf
	// entries flattened. It reaches the bindings for where each schema was read
	// and what its $ref names, nodeview for the keys as the parser reads them,
	// dialect and specrules for the rows in force, and the library's schema
	// model, in one file, so that the schema lowering and annotation, which sit
	// above it, read what a schema says without reading the parser.
	"compilers/openapi/internal/statement": {module + "/compilers/openapi/internal/reftable",
		module + "/compilers/openapi/internal/reftable/typed",
		module + "/compilers/openapi/internal/dialect",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/specrules",
		"github.com/speakeasy-api/openapi/jsonschema/oas3", "go.yaml.in/yaml/v3"},
	// The rows each schema of a compile is read with, by where it is, by its
	// node and by its document: one table the load phase fills and every reader
	// asks. It reaches reftable for where a schema is and the roots naming a
	// dialect, nodeview for the node an alias names, specrules for the rows,
	// and yaml for the trees a root governs, and nothing that judges or lowers.
	"compilers/openapi/internal/dialect": {module + "/compilers/openapi/internal/reftable",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/specrules", "go.yaml.in/yaml/v3"},
	// One reader of bytes: the source, an overlay and each document a reference
	// names become the parser's tree of their first document, read as JSON when
	// they are one JSON text (docs/parser-library.md#json-as-yaml) and else as a
	// YAML stream lexed as YAML 1.2 (docs/parser-library.md#yaml11-lexing). It
	// reaches yaml for the tree, budget for the node budget a read is held to
	// and nodeview for its one bounded walk, and nothing else: it words no
	// finding, so it stays below the loader that reports what it read.
	"compilers/openapi/internal/doctree": {module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/nodeview", "go.yaml.in/yaml/v3"},
	// Source-document patching: an OpenAPI Overlay applied to the decoded node
	// tree, and the attribution of what it changed. It reads the overlay's tree
	// by its own table of fields, reading a scalar through value, selects
	// through jsonpath and reports through diag, reaching nodeview for the
	// document root and the keys the parser reads, budget for the node budget it
	// builds within and provenance for the attribution it hands out — and
	// nothing that lowers, because it runs before there is anything to lower.
	"compilers/openapi/internal/overlay": {module + "/ir",
		module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/jsonpath",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/provenance",
		module + "/compilers/openapi/internal/value", "go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// The entry side: parse, check, resolve. It indexes the tree its one decode
	// produced through sourcetreestats, runs the pre-lowering refusals over
	// that index through scan, applies the caller's overlay through overlay,
	// places what it finds through provenance, and holds the tree, and what its
	// references reach, to the specification's rules through specrules, each
	// within its budget through budget. It reaches componentlookup to read
	// which mapping values name a position in the source as the lowering will,
	// the library's marshaller to build the object a reference lands on in raw
	// YAML, and the library's core models to tell its marshaller of the media
	// type reference it builds (load.MediaTypes). It reaches nothing that
	// lowers — at this point there is no document to lower.
	"compilers/openapi/internal/load": {module + "/ir", module + "/compilers",
		module + "/compilers/openapi/internal/reftable",
		module + "/compilers/openapi/internal/reftable/typed",
		module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/dialect",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/doctree",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/specrules",
		module + "/compilers/openapi/internal/overlay",
		module + "/compilers/openapi/internal/provenance",
		module + "/compilers/openapi/internal/componentlookup",
		module + "/compilers/openapi/internal/scan",
		module + "/compilers/openapi/internal/sourcetreestats",
		"github.com/speakeasy-api/openapi/jsonschema/oas3",
		"github.com/speakeasy-api/openapi/marshaller",
		"github.com/speakeasy-api/openapi/openapi",
		"github.com/speakeasy-api/openapi/openapi/core",
		"github.com/speakeasy-api/openapi/yml", "go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// Recognition of a source from its bytes, before the compile. It reaches load
	// for the parse the compile goes on to lower, budget for the byte budget that
	// parse is held to, and nodeview to read the root mapping as the parser does,
	// and nothing that lowers: it runs before anything has decided the bytes are
	// this compiler's.
	"compilers/openapi/internal/detect": {module + "/ir", module + "/compilers",
		module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/load",
		module + "/compilers/openapi/internal/nodeview", "go.yaml.in/yaml/v3"},
	// What a $ref names: the pointer it addresses and the type already interned
	// there. It reaches reftable for where a $ref lands, nodeview to read what a
	// reference object writes beside its $ref as the model reads a mapping,
	// compile for the registry it looks IDs up in, the library's openapi package
	// and core models to name each kind of reference once (ReferenceEnd), the
	// one it names no alias for included (ReferencedMediaType), yaml to stop a
	// walk at raw YAML, which holds none, and compilers for the file a file URI
	// names as a reader reads it. It reaches nothing that lowers — following a
	// reference far enough to lower its target recurses back into the schema
	// walk, so that stays with the walk. It reads where a reference lands from
	// the bindings and holds no schema of the library's model.
	"compilers/openapi/internal/componentlookup": {module + "/ir", module + "/compilers",
		module + "/compilers/openapi/internal/reftable",
		module + "/compilers/openapi/internal/reftable/typed",
		module + "/compilers/openapi/internal/fragment",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/nodeview",
		"github.com/speakeasy-api/openapi/openapi",
		"github.com/speakeasy-api/openapi/openapi/core",
		"github.com/speakeasy-api/openapi/references",
		"go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// allOf property reconciliation. It reaches annotation for the one field a
	// redeclaration unions rather than intersects, budget for the model pairs a
	// judgment compares, diag for what a fold reports, ids for the identity a
	// field takes of its own, provenance to place what it reports, typeformat
	// for how two primitive kinds relate, and rfc3339 for the time format's
	// text, which no primitive kind holds. The registry and the walk
	// that declared the field reach it as values, which is what keeps the
	// conflict lattice drivable without a walk.
	"compilers/openapi/internal/merge": {module + "/ir",
		module + "/compilers/openapi/internal/annotation",
		module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/provenance",
		module + "/compilers/openapi/internal/typeformat", module + "/rfc3339",
		module + "/compilers/openapi/internal/jsonpointer"},
	// The table that maps a (type, format) pair to a primitive kind, and the
	// relation between two kinds that table and ir's value domains give. It is its
	// own package because merge reads the relation and may not import schema,
	// whose walk reads the table, and the table is no part of merge's fold. It
	// reaches ir, and specrules for the kinds each keyword's slot applies to.
	"compilers/openapi/internal/typeformat": {module + "/ir", module + "/compilers/openapi/internal/specrules"},
	// The vendor-extension promotion policy: which extension fills which typed
	// field. It reads what a node keeps in Unmodeled, never the source, so it
	// reaches diag for what it reports and ids for the scope a key is kept under,
	// and nothing that lowers: the walks and the readers of the whole document
	// both read it.
	"compilers/openapi/internal/promotion": {module + "/ir",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/jsonpointer"},
	// What the schema lowering reads: the document whose content it reads, the
	// caller's policies and the indexes derived at entry. It is the substrate
	// the schema walk and the service walks share and so must reach neither. It
	// takes what the load phase read as values of the packages below, never
	// load itself: reftable and componentlookup for where each $ref lands,
	// which its scope reads, and dialect for the rows each schema is read with,
	// which specrules states, the dialect question asked of the table, never of
	// the version. It reaches naming for what each position is called, budget
	// for the limits it holds, provenance and diag for where a position of its
	// document is placed, ids for how the IDs of what that document declares
	// are qualified, promotion for the policy it carries, and statement for
	// what each schema says, read once for the run.
	"compilers/openapi/internal/lowering": {module + "/ir",
		module + "/compilers/openapi/internal/reftable",
		module + "/compilers/openapi/internal/reftable/typed",
		module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/dialect",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/naming",
		module + "/compilers/openapi/internal/specrules",
		module + "/compilers/openapi/internal/promotion",
		module + "/compilers/openapi/internal/provenance",
		module + "/compilers/openapi/internal/componentlookup",
		module + "/compilers/openapi/internal/statement"},
	// What the service lowerings read beside the schema lowering's context,
	// which it embeds: the parsed document, the source's index, how
	// operations group, which media types stream or are binary, and the budget
	// a $ref's copies are charged against. It reaches load for what the load
	// phase modelled beside path items' $refs and the media types it resolved,
	// provenance and ids for where each document it read places its positions
	// and how it qualifies their IDs, nodeview and yaml to weigh the
	// declaration a $ref names, annotation to keep what a reference writes
	// beside its $ref, and promotion for the list of texts a group path is
	// read as. The schema walk reaches none of it.
	"compilers/openapi/internal/service": {module + "/ir",
		module + "/compilers/openapi/internal/annotation",
		module + "/compilers/openapi/internal/reftable",
		module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/load",
		module + "/compilers/openapi/internal/lowering",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/specrules",
		module + "/compilers/openapi/internal/promotion",
		module + "/compilers/openapi/internal/provenance",
		module + "/compilers/openapi/internal/componentlookup",
		"github.com/speakeasy-api/openapi/openapi", "go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// The context the compiler's tests lower under, over a document the load
	// phase read. It is apart from openapitest, which internal tests of load
	// and of packages beneath it import, and so could not import a package that
	// reaches load.
	"compilers/openapi/internal/service/servicetest": {module + "/compilers",
		module + "/compilers/openapi/internal/load",
		module + "/compilers/openapi/internal/service",
		"github.com/stretchr/testify/require"},
	// The security schemes a document declares and the requirements that name
	// them. It is its own package because both sides of the compiler reach it:
	// the compiler's run lowers the schemes, and the service and operation walks
	// lower the requirements against them. It reads a field the model names no
	// member for off the raw node, through nodeview.
	"compilers/openapi/internal/auth": {module + "/ir",
		module + "/compilers/openapi/internal/annotation",
		module + "/compilers/openapi/internal/reftable",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/lowering",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/promotion",
		module + "/compilers/openapi/internal/componentlookup",
		module + "/compilers/openapi/internal/service",
		"github.com/speakeasy-api/openapi/openapi",
		module + "/compilers/openapi/internal/jsonpointer"},
	// What a deprecation names as its replacement, by a key or in its message,
	// read once the document is whole. It reaches promotion for the promotion
	// that reads the names, compileddoc for the document they name, ids for the
	// ID a schema's name gives it, and diag for what it reports, and nothing of
	// the walks (docs/compilers/openapi.md#policies).
	"compilers/openapi/internal/replacement": {module + "/ir",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/promotion",
		module + "/compilers/openapi/internal/compileddoc",
		module + "/compilers/openapi/internal/jsonpointer"},
	// What a document's names imply, read once the document is whole: an
	// operation's idempotency token, a credential's redaction and a header's
	// HTTP-date text. It reaches promotion for the promotion whose keys it
	// defers to, compileddoc for the document it reads, and diag for what it
	// reports, and nothing of the walks.
	"compilers/openapi/internal/convention": {module + "/ir",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/promotion",
		module + "/compilers/openapi/internal/compileddoc"},
	// A compiled document as the steps after the walks read it: its operations
	// listed, and its members, parameters and headers indexed. It reaches ir
	// alone, so it holds only what the document states, behind an IR ID: never
	// a step's answer, a policy, a source's context or the document itself.
	"compilers/openapi/internal/compileddoc": {module + "/ir"},
	// What a runtime expression names in a compiled service: its grammar, and
	// the body members it resolves to. It is its own package because the link
	// resolution in operation and the pagination promotion read an expression
	// alike, and the promotion may reach nothing of the walks operation holds.
	// It reaches compileddoc for the one reading of the finished document every
	// such step shares, and nothing of the walks.
	"compilers/openapi/internal/runtimeexpr": {module + "/ir",
		module + "/compilers/openapi/internal/compileddoc"},
	// The pagination an operation's extensions declare, and the pagination the
	// names it uses say, read once the document is whole. It reaches promotion
	// for the keys an operation writes, compileddoc for the document it reads,
	// and runtimeexpr for the expressions an extension writes, and nothing of
	// the walks.
	"compilers/openapi/internal/pagination": {module + "/ir",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/promotion",
		module + "/compilers/openapi/internal/runtimeexpr",
		module + "/compilers/openapi/internal/compileddoc"},
	// What an operation's and its streaming contents' keys state of the stream
	// it returns, read once the document is whole. It reaches promotion for the
	// policy and the reports it shares, compileddoc for the document it reads,
	// and runtimeexpr for the expression naming the input that asks for a
	// stream, and nothing of the walks.
	"compilers/openapi/internal/stream": {module + "/ir",
		module + "/compilers/openapi/internal/promotion",
		module + "/compilers/openapi/internal/runtimeexpr",
		module + "/compilers/openapi/internal/compileddoc"},
	// The choices among an operation's parameters its key states, read once the
	// document is whole. It reaches promotion for the policy and the reports it
	// shares, and compileddoc for the parameters a name resolves to, and
	// nothing of the walks.
	"compilers/openapi/internal/paramchoice": {module + "/ir",
		module + "/compilers/openapi/internal/promotion",
		module + "/compilers/openapi/internal/compileddoc",
		module + "/compilers/openapi/internal/jsonpointer"},
	// The servers a document declares, whichever object declares them, and the
	// registry they are lowered into. It is its own package for the reason auth
	// is: the service walk lowers the document's own list and the operation walk
	// a path item's and an operation's, into one registry the compiler's run
	// assigns.
	"compilers/openapi/internal/servers": {module + "/ir", module + "/compilers/compile",
		module + "/compilers/openapi/internal/annotation",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/promotion",
		module + "/compilers/openapi/internal/service",
		"github.com/speakeasy-api/openapi/openapi",
		module + "/compilers/openapi/internal/jsonpointer"},
	// The schema walk, and everything that recurses with it: composition,
	// reference following, and the preservation that hangs off both. It is one
	// package because they are one cycle (micro-compiler-design §5), and it
	// condenses the graphs it settles through stronglyconnected. It
	// reaches every part of the compiler below it — but nothing above: an import
	// of the compiler package from here is the cycle the extraction removed. It
	// reads each schema from its statement and imports none of the library's
	// schema model, which modelHolders holds it to by type.
	"compilers/openapi/internal/schema": {module + "/ir", module + "/ir/irfacts", module + "/compilers/compile",
		module + "/compilers/openapi/internal/annotation",
		module + "/compilers/openapi/internal/reftable",
		module + "/compilers/openapi/internal/reftable/typed",
		module + "/compilers/openapi/internal/budget",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/lowering",
		module + "/compilers/openapi/internal/merge",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/specrules",
		module + "/compilers/openapi/internal/promotion",
		module + "/compilers/openapi/internal/provenance",
		module + "/compilers/openapi/internal/componentlookup",
		module + "/compilers/openapi/internal/typeformat",
		module + "/compilers/openapi/internal/statement",
		module + "/compilers/openapi/internal/value", module + "/stronglyconnected", "go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// The operation walk: path items, webhooks and callbacks, the parameters
	// merged onto them, and the content of every body, response and header. It
	// reaches the schema walk for the positions it hoists, auth for the
	// requirements it reads, nodeview for the raw nodes behind the model,
	// specrules for the cases the Encoding Object's defaults are keyed by,
	// value for the constants a link passes, runtimeexpr for the expressions a
	// link reads and compileddoc for the document it reads them in, and nothing
	// above itself — the compiler assembles the document from what this returns
	// rather than the other way round.
	"compilers/openapi/internal/operation": {module + "/ir", module + "/compilers/compile",
		module + "/compilers/openapi/internal/annotation",
		module + "/compilers/openapi/internal/auth",
		module + "/compilers/openapi/internal/reftable/typed",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/lowering",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/specrules",
		module + "/compilers/openapi/internal/promotion",
		module + "/compilers/openapi/internal/componentlookup",
		module + "/compilers/openapi/internal/runtimeexpr",
		module + "/compilers/openapi/internal/schema",
		module + "/compilers/openapi/internal/servers",
		module + "/compilers/openapi/internal/service",
		module + "/compilers/openapi/internal/statement",
		module + "/compilers/openapi/internal/value",
		module + "/compilers/openapi/internal/compileddoc",
		"github.com/speakeasy-api/openapi" + subtreeSuffix, "go.yaml.in/yaml/v3",
		module + "/compilers/openapi/internal/jsonpointer"},
	// What a document says about itself: its info, and what the objects around
	// it write that lowers to no node of its own. It runs after both walks and
	// reaches neither: the compiler hands it the context and assigns what it
	// returns onto the Document.
	"compilers/openapi/internal/document": {module + "/ir",
		module + "/compilers/openapi/internal/annotation",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/ids",
		module + "/compilers/openapi/internal/nodeview",
		module + "/compilers/openapi/internal/service",
		"github.com/speakeasy-api/openapi/extensions",
		"github.com/speakeasy-api/openapi/openapi",
		module + "/compilers/openapi/internal/jsonpointer"},
	// The canaries that pin docs/parser-library.md. Its one production file is
	// the package doc: the tests call the library directly, and test files are
	// outside these rules.
	"compilers/openapi/internal/canary": {},
	// The scaffolding the compiler's test packages share. It is a production
	// package only in the sense that it holds non-test files; what governs it is
	// that every test package under compilers/openapi must be able to import it,
	// internal ones included. That is why its allowlist stops at ir, the contract
	// package and diag: an internal test file may not import a package that
	// imports its own, so anything further would shut out the tests of whatever
	// it reached. Widening this entry is how that becomes true silently.
	"compilers/openapi/internal/openapitest": {module + "/ir", module + "/compilers",
		module + "/compilers/openapi/internal/diag",
		module + "/compilers/openapi/internal/fragment",
		"github.com/speakeasy-api/openapi/jsonpointer",
		"github.com/speakeasy-api/openapi/jsonschema/oas3",
		"github.com/speakeasy-api/openapi/marshaller",
		"github.com/speakeasy-api/openapi/openapi",
		"github.com/speakeasy-api/openapi/references",
		"github.com/google/go-cmp" + subtreeSuffix,
		"github.com/speakeasy-api/openapi/sequencedmap",
		"github.com/stretchr/testify/assert",
		"github.com/stretchr/testify/require", "go.yaml.in/yaml/v3"},
	"pass": {module + "/ir", module + "/ir/irfacts", module + "/scratchstate"},
	// The emitter contract, Layer 2, ruled before its contract package exists
	// (unbuilt), so that package is audited from its first import. It reaches ir
	// and nothing else yet: never a compiler, the engine or another emitter
	// (docs/emitters/packages.md). Each package beneath it carries its own entry
	// (ownEntryRequired), and none goes in exempt (mayBeExempt).
	"emitters": {module + "/ir"},
	// The manifest as data, its codec and its digest rule; no I/O, which the
	// engine owns. It tells its reserved names by the path fold, and takes
	// nothing else until it holds entities, whose symbols it takes from
	// emitters/symbol (docs/emitters/packages.md).
	"emitters/manifest": {module + "/pathfold"},
	// The plan every emitter reads, derived once for all of them. It reaches ir
	// and the facts derived from it and nothing else yet, so it cannot read a
	// target's naming data, a runtime policy or a target
	// (docs/emitters/plan/plan-or-refine.md).
	"emitters/plan": {module + "/ir", module + "/ir/irfacts"},
	// The strict reading every configuration shares
	// (docs/emitters/contract/options.md). It reaches the standard library
	// alone until the versioned Decode adds ir (GitHub #2242).
	"emitters/options": {},
	// The type table's shape and the rules every target holds a table to, and
	// no target's rows. It knows no plan, since a refine helper resolves a
	// reference to its key (docs/emitters/packages.md).
	"emitters/typemap": {module + "/ir", module + "/emitters/options"},
	// The orchestration. It reaches the compiler package to compose the default
	// registry and nothing of any source format: what a spec looks like and what
	// its options are called are answered through the contract, so no parser is
	// named here. It reads a run's documents through its own reader package.
	"engine": {module + "/barrier", module + "/ir", module + "/ir/irverify", module + "/compilers",
		module + "/compilers/openapi", module + "/engine/cache", module + "/engine/reader",
		module + "/engine/triage", module + "/pass"},
	// Where a run's entries are kept between processes, and what names a build:
	// files published through the atomic replace, and read as a source is. What
	// an entry holds is the engine's, so it reaches nothing of the pipeline.
	"engine/cache": {module + "/engine/internal/atomicfile", module + "/engine/reader"},
	// What a run's references and settings name, read from disk, the network or
	// memory. It reaches the contract whose reader it implements and nothing
	// else, so a caller compiling directly reads as the engine does without
	// composing a pipeline.
	"engine/reader": {module + "/compilers"},
	// What a caller rules about a run's findings, and the findings as rated. It
	// reaches ir alone: the engine applies it, and the renderer reads it.
	"engine/triage": {module + "/ir"},
	// The one renderer of a run's findings, for a person and for a program. It
	// reaches ir and the rated findings: it renders what a run returned and
	// nothing of how the run was composed.
	"engine/report": {module + "/ir", module + "/engine/triage"},
	// The engine's writer: the IR document to a stream or a file, published
	// through the atomic replace beneath it.
	"engine/output": {module + "/ir", module + "/engine/internal/atomicfile"},
	// The atomic replace every file the engine writes goes through. It reaches
	// renameio, which creates, syncs and renames the file, and nothing of the
	// module, so each writer the engine grows can build on it.
	"engine/internal/atomicfile": {"github.com/google/renameio/v2"},
	// The CLI. Beyond the pipeline it reaches its command framework: cobra
	// dispatches the commands and renders help, on pflag's parse. What it prints
	// it asks the engine's renderer and writer for, and it hands the run the
	// triage rules a file holds.
	"cmd/morphic": {module + "/ir", module + "/engine", module + "/engine/cache", module + "/engine/output",
		module + "/engine/report", module + "/engine/triage", "github.com/spf13/cobra", "github.com/spf13/pflag"},
	"cmd/morphic-harness": {module + "/internal/harness", module + "/internal/harness/openapicases"},
	// The census command: tooling outside the pipeline, like the harness command
	// above. It compiles specs through the engine, lists them as the harness does,
	// and counts what their documents set.
	"cmd/morphic-census": {module + "/engine", module + "/internal/census", module + "/internal/harness"},
	// The coverage gate's judge: tooling outside the pipeline, like the harness
	// command above. x/tools/cover parses and merges the profile it judges.
	"cmd/morphic-covergate": {"golang.org/x/tools/cover"},
	// The go vet tool that runs internal/lintrules: tooling outside the pipeline,
	// on unitchecker, the driver go vet speaks to.
	"cmd/morphic-vet":   {module + "/internal/lintrules", "golang.org/x/tools/go/analysis/unitchecker"},
	"internal/testspec": {},
	// Test infrastructure outside the pipeline, like internal/harness above —
	// but stdlib-only, which is what lets a package that starts a goroutine in
	// its tests call it without pulling anything else in.
	"internal/leakcheck": {},
	// Test infrastructure too: the scaling assertions cost tests across the
	// module share, outside the compile pipeline.
	"internal/costtest": {"github.com/stretchr/testify/assert", "github.com/stretchr/testify/require"},
	// Test infrastructure too, and stdlib-only for the same reason: the context
	// decorators a test of cancellation puts a cancel at a chosen check with,
	// which tests across the module import.
	"internal/ctxtest": {},
	// Test infrastructure too: the one way a test starts a child process, which
	// gives a covered child a coverage directory of its own.
	"internal/exectest": {},
	// Test infrastructure too: tests that hold a hand-written list to what a
	// package declares read it type-checked, through go/packages. Two of its
	// testdata packages are imported by others, which is how a test shows a
	// package reaching a type directly and through another import.
	"internal/decls": {
		"golang.org/x/tools/go/packages",
		module + "/internal/decls/testdata/good/fixture",
		module + "/internal/decls/testdata/good/uses",
	},
	// Test infrastructure as well: it describes the JSON shape of the types one
	// root reaches, which it reads type-checked through decls, for the test in
	// package ir that pins that shape to IRVersion, for the census, and for the
	// tests that read the IR's types.
	"internal/jsonshape": {module + "/internal/decls"},
	// Tooling as well: it counts which facts of the IR a set of documents sets.
	// The facts are the JSON shape jsonshape reads from ir's declarations, and
	// ir's own walk reaches what each document holds.
	"internal/census": {module + "/ir", module + "/internal/decls", module + "/internal/jsonshape"},
	// Test infrastructure as well: the one reader of the repository's keyed
	// documents and of the citations made of them, which the tests holding each
	// document to the code share. Standard library only.
	"internal/keydoc": {},
	// The repository's own lint rules: go/analysis analyzers, which read the
	// packages they hold through types and nothing of the module's own.
	"internal/lintrules": {"golang.org/x/tools/go/analysis", "golang.org/x/tools/go/types/typeutil"},
	// What the analyzers refuse, planted in a tree laid out like the module. It
	// reaches what the rules are about: ir's types, the framework, the parser
	// library's reference readings, and its own packages, look-alikes of ir and
	// compile among them.
	"internal/lintrules/testdata/mod": {module + "/ir", module + "/compilers/compile",
		module + "/internal/lintrules/testdata/mod" + subtreeSuffix,
		"github.com/speakeasy-api/openapi/expression", "github.com/speakeasy-api/openapi/references"},
	// Beside that tree, so no rule holds it.
	"internal/lintrules/testdata/outside": {module + "/ir"},
	// What the rules .golangci.yml configures refuse, planted for
	// scripts/lint-planted.sh, and what cmd/morphic-vet refuses, planted for
	// scripts/vet-rules.sh. It reaches the parser library's document, whose
	// version a rule confines, and its own look-alikes of the OpenAPI
	// compiler's packages, laid out as the rule's paths name them.
	"internal/lintrules/testdata/planted": {module + "/ir",
		module + "/internal/lintrules/testdata/planted" + subtreeSuffix, "github.com/speakeasy-api/openapi/openapi"},
	"internal/lintrules/testdata/reach": {module + "/ir"},
}

// exempt names the production packages deliberately outside the layering rules,
// each with the reason it is out. Only tooling under internal/ may be
// (mayBeExempt): a pipeline package left out would be audited by nothing.
//
// Being unkeyed in rules is not by itself a decision — an omission looks
// identical to one — so TestImportGraph_EveryPackageIsRuledOrExempt requires
// every production package to appear in one map or the other. Adding a package
// to neither fails, which is what stops both lists rotting.
var exempt = map[string]string{
	"internal/harness": "test/tooling infrastructure that drives specs through the oracles, " +
		"so it legitimately imports the Layer-3 engine, whose runs it judges",
	"internal/harness/openapicases": "the cases the harness asks of the OpenAPI compiler, " +
		"which it reaches through the engine alone",
}

// unbuilt names the rules entries whose package does not exist yet, each with
// the reason it is ruled already: its directory is missing, or holds only the
// packages that carry their own rules, as emitters holds emitters/typemap.
// Such a rule audits nothing, and so does a misspelt one, so
// TestImportGraph_LayeringHolds skips only these, and
// TestUnbuilt_NamesOnlyRulesWithNoFileToAudit fails on one whose package has
// landed until it is dropped here.
var unbuilt = map[string]string{
	"emitters": "the emitter contract, ruled before its package so that package is audited from " +
		"its first import; until then the directory holds only packages with rules of their own (GitHub #973)",
}

// TestImportGraph_LayeringHolds parses every non-test Go file under each ruled
// directory (imports only) and fails on any import whose path is neither stdlib
// nor covered by that directory's allowlist, and on any allowlist entry no such
// import uses: an entry left behind when a package stops importing something
// keeps admitting it, so the allowlist no longer says what the package reaches.
//
// It stays a test rather than linter configuration (#796): depguard matches raw
// string prefixes and applies every list a file matches at once, so
// nearest-ancestor inheritance cannot be written, and go-arch-lint allows
// components where these entries name packages.
func TestImportGraph_LayeringHolds(t *testing.T) {
	t.Parallel()
	root := irtest.RepoRoot(t)
	for dir, allowed := range rules {
		t.Run(dir, func(t *testing.T) {
			t.Parallel()
			base := filepath.Join(root, dir)
			skip, err := unbuiltSkip(dir, audits(dir, base))
			require.NoError(t, err)
			if skip {
				t.Skipf("package %s does not exist yet: %s", dir, unbuilt[dir])
			}
			violations, unused, err := walkImports(dir, base, allowed)
			require.NoError(t, err)
			for _, v := range violations {
				t.Error(v)
			}
			for _, entry := range unused {
				t.Errorf("%s allows %q, which no production file it audits imports; drop the entry", dir, entry)
			}
		})
	}
}

// audits reports whether the rule dir keys has a file to audit under base, as
// walkImports reads it: nil where a Go file that is no test sits in base, or
// beneath it outside every directory carrying a rule of its own; an error
// wrapping fs.ErrNotExist where none does or base does not exist; and any
// other error as the walk gave it.
func audits(dir, base string) error {
	found := false
	err := filepath.WalkDir(base, func(entryPath string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return skipIfRuled(dir, base, entryPath)
		}
		if isProductionGoFile(d.Name()) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	if err == nil && !found {
		return fmt.Errorf("%s audits no Go file: %w", dir, fs.ErrNotExist)
	}
	return err
}

// TestAudits_TellsARulesPackageFromThePackagesBeneathIt pins what counts as
// built: a rule with a Go file to audit. A directory that is missing, or holds
// only tests and the packages that carry their own rules, as emitters holds
// emitters/typemap, has none.
func TestAudits_TellsARulesPackageFromThePackagesBeneathIt(t *testing.T) {
	t.Parallel()
	require.Contains(t, rules, "emitters/typemap", "the planted tree needs a ruled package beneath emitters")
	base := filepath.Join(t.TempDir(), "emitters")

	require.ErrorIs(t, audits("emitters", base), fs.ErrNotExist, "a missing directory")

	writeImporter(t, filepath.Join(base, "typemap", "table.go"), "fmt")
	writeImporter(t, filepath.Join(base, "contract_test.go"), "fmt")
	require.ErrorIs(t, audits("emitters", base), fs.ErrNotExist, "tests, and a package with its own rule")
	require.NoError(t, audits("emitters/typemap", filepath.Join(base, "typemap")))

	require.NotContains(t, rules, "emitters/stray", "the planted package must carry no rule")
	writeImporter(t, filepath.Join(base, "stray", "stray.go"), "fmt")
	require.NoError(t, audits("emitters", base), "a package beneath with no rule of its own")
	require.NoError(t, os.RemoveAll(filepath.Join(base, "stray")))
	require.ErrorIs(t, audits("emitters", base), fs.ErrNotExist, "the planted package removed")

	writeImporter(t, filepath.Join(base, "contract.go"), "fmt")
	require.NoError(t, audits("emitters", base), "a Go file of its own")
}

// TestAudits_ReturnsAnyOtherWalkErrorAsTheWalkGaveIt holds audits to its
// promise for an error that is no missing file, at each place
// filepath.WalkDir reports one: a base it cannot stat, as one beneath a
// regular file, and a directory it cannot read, the base or one beneath it.
// Each comes back as filepath.WalkDir gave it.
func TestAudits_ReturnsAnyOtherWalkErrorAsTheWalkGaveIt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		base func(t *testing.T) string
	}{
		{"a base beneath a regular file", func(t *testing.T) string {
			regularFile := filepath.Join(t.TempDir(), "regular")
			require.NoError(t, os.WriteFile(regularFile, nil, 0o600))
			return filepath.Join(regularFile, "emitters")
		}},
		{"a base it cannot read", func(t *testing.T) string {
			base := filepath.Join(t.TempDir(), "emitters")
			createUnreadableDirectory(t, base)
			return base
		}},
		{"a directory beneath the base it cannot read", func(t *testing.T) string {
			require.NotContains(t, rules, "emitters/stray", "the unreadable directory must carry no rule")
			base := filepath.Join(t.TempDir(), "emitters")
			createUnreadableDirectory(t, filepath.Join(base, "stray"))
			return base
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base := tc.base(t)
			walkErr := filepath.WalkDir(base, func(_ string, _ fs.DirEntry, err error) error { return err })
			require.Error(t, walkErr)
			require.NotErrorIs(t, walkErr, fs.ErrNotExist, "the walk fails other than on a missing file")
			assert.Equal(t, walkErr, audits("emitters", base),
				"a walk error other than a missing file comes back as the walk gave it")
		})
	}
}

// createUnreadableDirectory creates dir as a directory whose entries cannot be
// read, restoring its mode when the test ends so its temporary directory can
// be removed. It skips the test for root, who reads the directory anyway.
func createUnreadableDirectory(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permission checks, so the walk would read the directory")
	}
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.Chmod(dir, 0))
	t.Cleanup(func() { assert.NoError(t, os.Chmod(dir, 0o700)) })
}

// unbuiltSkip decides a ruled directory from auditErr, what audits answered
// for it: skipped when its rule audits no file and unbuilt names it, audited
// when it has one, and refused otherwise, since a misspelt entry would audit
// nothing.
func unbuiltSkip(dir string, auditErr error) (bool, error) {
	if auditErr == nil {
		return false, nil
	}
	if _, planned := unbuilt[dir]; planned && errors.Is(auditErr, fs.ErrNotExist) {
		return true, nil
	}
	return false, fmt.Errorf("rules names %s, which cannot be audited; fix the entry, "+
		"or name a package not yet built in unbuilt: %w", dir, auditErr)
}

// TestUnbuiltSkip_SkipsOnlyARuleWithNoFileUnbuiltNames pins the decision: a
// rule that audits no file and that unbuilt names is skipped, one auditing a
// file is audited, and any other missing or unreadable rule is refused rather
// than skipped.
func TestUnbuiltSkip_SkipsOnlyARuleWithNoFileUnbuiltNames(t *testing.T) {
	t.Parallel()
	denied := &fs.PathError{Op: "stat", Path: "emitters", Err: fs.ErrPermission}
	for _, tc := range []struct {
		name, dir string
		auditErr  error
		skip      bool
		wantIs    error
	}{
		{"a planned directory, missing", "emitters", fs.ErrNotExist, true, nil},
		{"a planned directory, present", "emitters", nil, false, nil},
		{"a ruled directory, present", "engine", nil, false, nil},
		{"a misspelt directory", "engnie", fs.ErrNotExist, false, fs.ErrNotExist},
		{"a planned directory that cannot be read", "emitters", denied, false, fs.ErrPermission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			skip, err := unbuiltSkip(tc.dir, tc.auditErr)

			assert.Equal(t, tc.skip, skip)
			if tc.wantIs == nil {
				assert.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.wantIs)
			assert.Contains(t, err.Error(), "rules names "+tc.dir)
		})
	}
}

// TestImportGraph_ContractEntryAdmitsNoSiblingCompiler states the rule the
// allowlist exists for, at the matcher rather than through the tree: a compiler
// reaches the contract package and the shared framework package by naming each,
// and no sibling compiler comes with them.
//
// It is asked of the live rules entry, not a fixture, because the hole was in
// how that entry was read: every path here was allowed while the match was a
// segment prefix, so a compiler could import another and the suite stayed green
// (GitHub #57).
func TestImportGraph_ContractEntryAdmitsNoSiblingCompiler(t *testing.T) {
	t.Parallel()
	allowed := rules["compilers/openapi"]
	require.NotEmpty(t, allowed, "rules must still carry the compilers/openapi entry")
	allows := func(ip string) bool { return admit(ip, allowed, make([]bool, len(allowed))) }
	assert.True(t, allows(module+"/compilers"), "the contract package")
	assert.True(t, allows(module+"/compilers/compile"), "the shared framework package")
	assert.True(t, allows(module+"/compilers/openapi/internal/schema"),
		"a subtree entry still admits the packages under it")
	assert.False(t, allows(module+"/compilers/graphql"),
		"a sibling compiler must not ride in on the contract entry")
	assert.False(t, allows(module+"/engine"), "nor a layer above")
}

// TestWalkImports_NestedLookAlikeIsAudited plants the tree the skip decision
// used to miss: a directory whose basename matches a ruled sibling's but whose
// path carries no rule of its own. Skipping it left it audited by nothing at
// all, while TestImportGraph_EveryPackageIsRuledOrExempt still reported it
// covered — its ancestor is ruled (GitHub #57).
//
// Both directories are planted so the fix cannot be "stop skipping": the real
// ir/irtest child must still be skipped for its own rule, or it would be judged
// by ir's empty allowlist and fail for imports it is entitled to.
func TestWalkImports_NestedLookAlikeIsAudited(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeImporter(t, filepath.Join(root, "sub", "irtest", "nested.go"), "github.com/google/go-cmp/cmp")
	writeImporter(t, filepath.Join(root, "irtest", "child.go"), "github.com/google/go-cmp/cmp")

	violations, _, err := walkImports("ir", root, rules["ir"])
	require.NoError(t, err)
	require.Len(t, violations, 1, "exactly the nested look-alike is audited: %v", violations)
	assert.Contains(t, violations[0], filepath.Join("sub", "irtest", "nested.go"))
}

// TestWalkImports_AnInheritingPackageIsNamed plants the package a new compiler
// starts as: a directory under compilers/ with no entry of its own, importing
// the contract package its inherited allowlist forbids. The message must name
// the missing entry, which is the fix, rather than the import alone.
func TestWalkImports_AnInheritingPackageIsNamed(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	writeImporter(t, filepath.Join(base, "newformat", "newformat.go"), module+"/compilers/compile")

	violations, _, err := walkImports("compilers", base, rules["compilers"])
	require.NoError(t, err)
	require.Len(t, violations, 1)
	assert.Contains(t, violations[0], "compilers/newformat has no rules entry of its own")
}

// TestWalkImports_AnUnusedAllowanceIsReported plants a tree that imports one
// allowed entry directly and another both exactly and through its subtree, and
// holds the walk to naming the remaining entry alone. A subtree entry is used
// by any import beneath it, as entryAdmits admits one, and an import two
// entries admit uses both; an entry only an unaudited test file imports is
// still unused.
func TestWalkImports_AnUnusedAllowanceIsReported(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	writeImporter(t, filepath.Join(base, "a.go"), "example.com/used")
	writeImporter(t, filepath.Join(base, "b.go"), "example.com/tree/leaf")
	writeImporter(t, filepath.Join(base, "c_test.go"), "example.com/unused")

	violations, unused, err := walkImports("planted", base, []string{"example.com/used",
		"example.com/tree" + subtreeSuffix, "example.com/tree/leaf", "example.com/unused"})
	require.NoError(t, err)
	assert.Empty(t, violations)
	assert.Equal(t, []string{"example.com/unused"}, unused)
}

// TestOwnEntryRequired_HoldsEveryPackageUnderCompilersAndEmitters pins the
// subtrees the stricter rule covers: each package under compilers/ or
// emitters/, at any depth, and nothing outside them, where nearest-ancestor
// inheritance is deliberate.
func TestOwnEntryRequired_HoldsEveryPackageUnderCompilersAndEmitters(t *testing.T) {
	t.Parallel()
	for dir, want := range map[string]bool{
		"compilers":                       true,
		"compilers/newformat":             true,
		"compilers/openapi/internal/zz":   true,
		"compilers/openapi/internal/a/b":  true,
		"emitters":                        true,
		"emitters/golang":                 true,
		"emitters/golang/goast":           true,
		"compilersx":                      false,
		"emittersx":                       false,
		"engine":                          false,
		"internal/harness":                false,
		"internal/lintrules/testdata/mod": false,
	} {
		assert.Equal(t, want, ownEntryRequired(dir), dir)
	}
}

// TestWalkImports_AnEmitterReachingAboveIrIsRefused plants the package the
// first emitter starts as, under the live emitters entry: a target with no
// entry of its own importing a compiler, the compiler contract and the engine,
// each refused and the missing entry named, and ir, which every emitter
// reaches, admitted (invariant 1).
func TestWalkImports_AnEmitterReachingAboveIrIsRefused(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	refused := []string{module + "/compilers/openapi", module + "/compilers", module + "/engine"}
	for i, imp := range append([]string{module + "/ir"}, refused...) {
		writeImporter(t, filepath.Join(base, "golang", fmt.Sprintf("f%d.go", i)), imp)
	}

	violations, unused, err := walkImports("emitters", base, rules["emitters"])
	require.NoError(t, err)
	assert.Empty(t, unused, "the planted ir import uses the entry")
	require.Len(t, violations, len(refused), "%v", violations)
	for i, imp := range refused {
		assert.Contains(t, violations[i], `"`+imp+`"`)
		assert.Contains(t, violations[i], "emitters/golang has no rules entry of its own")
	}
}

// TestMayBeExempt_AdmitsOnlyInternal pins the predicate: a package under
// internal/, the tooling outside the pipeline, and nothing else.
func TestMayBeExempt_AdmitsOnlyInternal(t *testing.T) {
	t.Parallel()
	for dir, want := range map[string]bool{
		"internal/harness":  true,
		"internal/a/b":      true,
		"internal":          false,
		"internalx/harness": false,
		"emitters/golang":   false,
		"compilers/openapi": false,
		"engine":            false,
		"cmd/morphic":       false,
		"pass":              false,
	} {
		assert.Equal(t, want, mayBeExempt(dir), dir)
	}
}

// mayBeExempt reports whether dir may be named in exempt: a package under
// internal/, test and tooling infrastructure the pipeline never imports.
func mayBeExempt(dir string) bool {
	return strings.HasPrefix(dir, "internal/")
}

// TestUnbuilt_NamesOnlyRulesWithNoFileToAudit holds unbuilt to what it is for:
// each entry names a rules entry with no Go file to audit yet. One whose
// package has landed is audited, so its entry would only hide a later removal.
func TestUnbuilt_NamesOnlyRulesWithNoFileToAudit(t *testing.T) {
	t.Parallel()
	root := irtest.RepoRoot(t)
	for dir := range unbuilt {
		assert.Contains(t, rules, dir, "unbuilt names %s, which has no rules entry", dir)
		err := audits(dir, filepath.Join(root, dir))
		assert.ErrorIs(t, err, fs.ErrNotExist, "%s has a file to audit now; drop it from unbuilt", dir)
	}
}

// writeImporter writes a minimal parseable Go file at file importing imp, so a
// planted tree exercises walkImports without a buildable package.
func writeImporter(t *testing.T, file, imp string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
	src := "package planted\n\nimport _ \"" + imp + "\"\n"
	require.NoError(t, os.WriteFile(file, []byte(src), 0o644))
}

// TestImportGraph_EveryPackageIsRuledOrExempt requires every directory holding
// production Go files to be reached by rules — through itself or an ancestor,
// and under compilers/ and emitters/ through itself (ownEntryRequired) — or
// named in exempt with its reason, which only tooling may be (mayBeExempt): a
// pipeline package left out would be audited by nothing.
//
// A package in neither is audited by nothing, and looks no different from one
// deliberately left out: the layering gate stays green while that package
// imports whatever it likes. Requiring the choice to be recorded is what makes
// the next package added an explicit decision rather than an unrecorded
// omission.
func TestImportGraph_EveryPackageIsRuledOrExempt(t *testing.T) {
	t.Parallel()
	root := irtest.RepoRoot(t)
	pkgs := productionPackages(t, root)
	require.NotEmpty(t, pkgs, "found no production packages to audit")

	for _, dir := range pkgs {
		if _, ok := exempt[dir]; ok {
			assert.False(t, coveredByRule(dir), "%s is both ruled and exempt; pick one", dir)
			continue
		}
		assert.True(t, coveredByRule(dir),
			"%s holds production Go files but no import rule reaches it; "+
				"add it to rules, or name it in exempt with the reason it is out", dir)
		_, own := rules[dir]
		assert.False(t, ownEntryRequired(dir) && !own,
			"%s has no rules entry of its own: a package under compilers/ or emitters/ needs one, since an "+
				"inherited allowlist says nothing about where it sits (for a compiler, CONTRIBUTING.md, Add a "+
				"compiler, step 2)", dir)
	}
	for dir := range exempt {
		assert.Contains(t, pkgs, dir, "exempt names %s, which holds no production Go files", dir)
		assert.True(t, mayBeExempt(dir), "%s is a pipeline package; rule it instead of exempting it", dir)
	}
}

// ownEntryRequired reports whether dir must carry a rules entry of its own
// rather than inherit an ancestor's. Under compilers/ and emitters/ an
// inherited allowlist is never the intended one: a new compiler or target
// would inherit its contract package's, which forbids the shared packages each
// imports, and a package inside one its parent's, which admits every sibling
// the ordering among them exists to keep out.
func ownEntryRequired(dir string) bool {
	for _, layer := range []string{"compilers", "emitters"} {
		if dir == layer || strings.HasPrefix(dir, layer+"/") {
			return true
		}
	}
	return false
}

// coveredByRule reports whether dir or one of its ancestors carries an import
// rule, which is what decides whether walkImports ever reaches it.
func coveredByRule(dir string) bool {
	for d := dir; ; d = path.Dir(d) {
		if _, ok := rules[d]; ok {
			return true
		}
		if d == "." || d == "/" {
			return false
		}
	}
}

// productionPackages returns every repo-relative directory holding at least one
// non-test Go file, deduplicated and in lexical order. Dot-directories are
// skipped whole, so neither .git nor tooling state reaches the audit.
func productionPackages(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !isProductionGoFile(d.Name()) {
			return nil
		}
		rel, relErr := filepath.Rel(root, filepath.Dir(p))
		require.NoError(t, relErr)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	require.NoError(t, err)
	slices.Sort(out)
	return slices.Compact(out)
}

// isProductionGoFile reports whether name is a Go file the layering rules apply
// to. walkImports exempts test files, so the package sweep must exempt them too
// — otherwise a test-only directory would be required to carry a rule that
// governs none of its files.
func isProductionGoFile(name string) bool {
	return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
}

// walkImports traverses base and returns one message per production Go file
// import that allowed does not cover, and the entries of allowed that no such
// import uses. It excludes nested directories that carry their own rule so each
// subtree is checked exactly once under its most specific rule.
//
// It returns both rather than reporting them, so the planted-tree tests above
// can assert what a walk finds instead of only that a real walk is clean. One
// walk answers both, so they cannot disagree about which files they audit.
func walkImports(dir, base string, allowed []string) (violations, unused []string, err error) {
	used := make([]bool, len(allowed))
	err = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return skipIfRuled(dir, base, p)
		}
		if !isProductionGoFile(d.Name()) {
			return nil
		}
		found, ferr := fileViolations(p, inheritedBy(dir, base, filepath.Dir(p)), allowed, used)
		if ferr != nil {
			return ferr
		}
		violations = append(violations, found...)
		return nil
	})
	for i, entry := range allowed {
		if !used[i] {
			unused = append(unused, entry)
		}
	}
	return violations, unused, err
}

// skipIfRuled reports filepath.SkipDir for a directory carrying its own rules
// entry, which walkImports visits under that entry instead.
//
// The entry is looked up by the directory's full path under dir, not by its
// basename: with a basename, *any* directory at any depth sharing a ruled
// sibling's name was skipped — and skipped by a walk that never reached it under
// its own rule either, so nothing audited it (GitHub #57).
func skipIfRuled(dir, base, p string) error {
	if p == base {
		return nil
	}
	rel, err := filepath.Rel(base, p)
	if err != nil {
		return err
	}
	if _, own := rules[path.Join(dir, filepath.ToSlash(rel))]; own {
		return filepath.SkipDir
	}
	return nil
}

// inheritedBy names the rule a file in pkgDir is audited under: dir itself when
// pkgDir is base, the directory dir's entry keys, and otherwise dir with a note
// that the package has no entry of its own. A violation in an inheriting
// package is most often that missing entry rather than a wrong import, and a
// message naming only the ancestor's allowlist sends its reader to the import.
func inheritedBy(dir, base, pkgDir string) string {
	rel, err := filepath.Rel(base, pkgDir)
	if err != nil || rel == "." {
		return dir
	}
	return dir + " (" + path.Join(dir, filepath.ToSlash(rel)) + " has no rules entry of its own and inherits it)"
}

// fileViolations parses one file's import declarations and returns a message for
// each disallowed non-stdlib import, marking in used each entry of allowed that
// admits any of its imports. dir names the rule it is audited under.
func fileViolations(p, dir string, allowed []string, used []bool) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	var violations []string
	for _, imp := range f.Imports {
		ip := strings.Trim(imp.Path.Value, `"`)
		if first, _, _ := strings.Cut(ip, "/"); !strings.Contains(first, ".") {
			continue // stdlib: first path element has no dot
		}
		// An empty allowlist (the "ir" rule) forbids every non-stdlib import.
		if !admit(ip, allowed, used) {
			violations = append(violations,
				fmt.Sprintf("%s imports %q: not allowed for %s (allowed: %v)", p, ip, dir, allowed))
		}
	}
	return violations, nil
}

// admit reports whether allowed covers the import path ip, marking in used
// every entry that does, not only the first: whether an entry counts as used
// must not depend on where the allowlist lists it.
func admit(ip string, allowed []string, used []bool) bool {
	admitted := false
	for i, entry := range allowed {
		if entryAdmits(entry, ip) {
			used[i], admitted = true, true
		}
	}
	return admitted
}

// entryAdmits reports whether one allowlist entry covers the import path ip:
// the entry matches ip exactly, or — written with the subtree suffix — matches
// ip and everything under it. Matching a subtree on segment boundaries is what
// keeps "ir" from admitting "irtest".
func entryAdmits(entry, ip string) bool {
	root, subtree := strings.CutSuffix(entry, subtreeSuffix)
	return ip == root || (subtree && strings.HasPrefix(ip, root+"/"))
}
