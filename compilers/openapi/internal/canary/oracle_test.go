// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package canary_test

// The binding oracle (GitHub #914): the compiler binds every $ref itself, a
// schema's and a reference object's (compilers/openapi/internal/reftable), and
// this holds what it binds to what the parser library's resolver, which the
// compiler never asks, resolves the same $ref to. The two agree except where the library is wrong, or where the
// compiler reads a reference by a rule of its own; each such disagreement is
// listed in oracleDisagreements with the reason, and one the list does not
// hold fails.
//
// The library runs in children, since it overflows its stack on a loop of
// $refs (docs/parser-library.md#schema-cycle-overflow). A child that dies at a
// $ref is run again past it, so one loop costs the rest of the document
// nothing.

import (
	"bufio"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/speakeasy-api/openapi/references"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable/typed"
	"github.com/dexpace/morphic/internal/exectest"
	"github.com/dexpace/morphic/internal/harness/openapicases"
)

// update rewrites oracleDisagreements and validationDisagreements from what
// each oracle finds now, keeping each reason a disagreement still has and
// marking a new one unclassified, which fails until a reason is written for it.
var update = flag.Bool("update", false, "rewrite the oracles' disagreement lists from what they find")

const (
	// oracleDisagreements lists every disagreement and its reason.
	oracleDisagreements = "testdata/binding_disagreements.txt"
	// oracleSkipEnv tells a child where to start: a document and a site in
	// it, the one past where the last child died.
	oracleSkipEnv = "MORPHIC_CANARY_ORACLE_SKIP"
	// oracleShards is how many children run at once, each over its share of
	// the documents.
	oracleShards = 8
	// oracleTimeout bounds one child's run over its share.
	oracleTimeout = 2 * time.Minute
	// unclassified is the reason update gives a disagreement it has not seen.
	unclassified = "unclassified"
)

// What the oracle's child prints, each opening a line of its own: the index
// of the document it starts, each $ref site of that document in walk order,
// and the answer for a site once the library has resolved it.
const (
	docMark    = "oracle-doc: "
	siteMark   = "oracle-site: "
	answerMark = "oracle-answer: "
)

// The answers the oracle compares, beyond "resolved L:C", the position of the
// node a chain ends on.
const (
	answerUnresolved = "unresolved"
	answerCyclic     = "cyclic"
	answerOverBudget = "over-budget"
	answerMissing    = "missing"
)

// oracleReasons are the reasons a disagreement may give, each saying which
// side reads the reference otherwise, and what decides it.
var oracleReasons = map[string]string{
	"loop": "the library overflows its stack on a loop of $refs, reports a $ref into one unresolved, or " +
		"answers it with nothing and no error (docs/parser-library.md#schema-cycle-overflow); the compiler " +
		"reports the loop",
	"defs-rule": `the library finds a "#/$defs/..." definition by a rule of its own, from the schema a ` +
		"resolution before carried it to, and not from the ancestors of the position it is written at " +
		"(docs/parser-library.md#defs-order); the compiler reads it by the $defs rule " +
		"(docs/compilers/openapi.md#references)",
	"root-defs": "once a chain has reached a schema whose own $defs holds the key, the library reads that, " +
		"not the root's (docs/parser-library.md#root-defs)",
	"percent-defs": `the library looks a "#/$defs/..." pointer up before percent-decoding it, so an escape ` +
		"in it names no definition; RFC 6901 §6 decodes the fragment first",
	"second-hash": "the library reads a fragment holding a second '#' up to it; RFC 3986 §3.5 admits no " +
		"'#' in a fragment, and the compiler reads none",
	"plus":        "the library decodes a '+' in a fragment as a space, which RFC 3986 §2.1 does not (GitHub #911)",
	"empty-token": "the library reads an empty reference token, or a pointer ending in '/', otherwise than RFC 6901 does",
	"through-reference": "the library resolves no schema $ref whose pointer passes a reference object, though " +
		"it reads past one for a reference object's own $ref; the compiler reads both alike " +
		"(docs/compilers/openapi.md#references)",
	"anchor-id": "the compiler reads a plain-name fragment as the $anchor or $dynamicAnchor the resource it " +
		"names declares, or the identifier naming that fragment alone a draft before 2019-09 declares it by, " +
		"and a URI an $id declares as that schema, every schema under no $id being in the " +
		"document's resource, as OAS 3.1 reads one (JSON Schema 2020-12 §8.2, docs/compilers/openapi.md#references); " +
		"the library looks for an anchor only inside the top-level schema it resolves, whatever URI names it, " +
		"reads no $dynamicAnchor as one, and reads a URI an $id declares as a document to fetch",
	"id-base": "the compiler reads a $ref under an $id against the base the $id gives: a fragment's pointer from " +
		"the root of the resource it names, with no fallback, and a relative URI as the URI the $id makes of it, " +
		"never the document beside the source (JSON Schema 2020-12 §8.2.1); under none, a fragment is read in " +
		"the document, so \"#\" " +
		"names its root; the library reads a fragment's pointer from another root: the document's, the " +
		"top-level schema's, or one its $defs rule finds",
	"duplicate-identifier": "two or more schemas declare the $anchor, $dynamicAnchor or $id the reference " +
		"names, which JSON Schema 2020-12 §8.2 forbids, so the compiler reads it as naming none of them; the " +
		"library takes one",
	"alias-position": "the compiler reads a YAML alias where it is written, as the document's JSON places it; " +
		"the library, where its anchor is",
	"duplicate-key": "the compiler reads a key written twice in a mapping as its last occurrence wherever the " +
		"mapping is, as the parser's model reads one; the library's read of raw YAML takes the first " +
		"(docs/parser-library.md#duplicate-key)",
	"cycle": "the library reports a loop of reference objects as circular at the first member it resolves, " +
		"and answers each other with no object and no error; the compiler reports the loop " +
		"(docs/compilers/openapi.md#reference-cycles)",
	"token-range": "the library refuses a pointer token holding a character above U+FFFF " +
		"(docs/parser-library.md#pointer-token-range); RFC 6901 admits any",
	"merge-list": "the library's read of raw YAML passes over a `<<` naming a list of mappings " +
		"(docs/parser-library.md#merge-list-pointer); the compiler merges it as the decoder does",
	"order": "the library reads a pointer through a reference object only once that reference has been " +
		"resolved, so its answer turns on the order references are resolved in; the compiler reads through " +
		"the reference's chain whatever is read first (docs/compilers/openapi.md#references)",
	"beside-path-item-ref": "the library reads a pointer through a path item $ref into the item it names, never " +
		"into the fields written beside the $ref; the compiler reads a field written there " +
		"(docs/compilers/openapi.md#path-item-ref-fields)",
}

// oracleDoc is one document the oracle compiles, under a name naming where
// it came from.
type oracleDoc struct {
	name, spec string
}

// TestBindingOracle_AgreesWithTheLibrary is the oracle. For each $ref site,
// a schema's or a reference object's, the library's walk reaches in each document, it compares the chain end the
// compiler binds with the one the library resolves, and requires every
// disagreement to be listed with its reason, and every listing to be one.
func TestBindingOracle_AgreesWithTheLibrary(t *testing.T) {
	t.Parallel()
	docs := oracleDocs(t)
	binder := make([]map[jsontext.Pointer]string, len(docs))
	var compared []int
	for i, oracleDoc := range docs {
		answers, loaded := binderAnswers(t, oracleDoc.spec)
		if loaded {
			binder[i] = answers
			compared = append(compared, i)
		}
	}
	library := libraryAnswersOf(t, docs, compared)

	found := make([]disagreement, 0, len(compared))
	for _, i := range compared {
		found = append(found, disagreements(docs[i].name, binder[i], library[i])...)
	}
	listed := readDisagreements(t)
	if *update {
		writeDisagreements(t, found, listed)
		return
	}
	checkDisagreements(t, found, listed)
}

// TestBindingOracle_AnswersAlikeInEitherOrder holds the compiler's answers to
// the document rather than its order: every shape declared in both orders
// binds each site to the same end, by pointer, with the same status. None
// overflows, since this runs in the test's own process.
func TestBindingOracle_AnswersAlikeInEitherOrder(t *testing.T) {
	t.Parallel()
	for _, oracleShape := range oracleShapes() {
		if oracleShape.fixed {
			continue
		}
		forward, ok := binderEnds(t, oracleShape.document(false))
		require.True(t, ok, oracleShape.name)
		backward, ok := binderEnds(t, oracleShape.document(true))
		require.True(t, ok, oracleShape.name)
		assert.Equal(t, forward, backward, "%s: the order of the declarations decided an answer", oracleShape.name)
	}
}

// binderAnswers loads spec through the load phase and returns the answer the
// compiler binds each source $ref site to, and false when load refuses spec.
func binderAnswers(t *testing.T, spec string) (map[jsontext.Pointer]string, bool) {
	t.Helper()
	table, ok := loadedTable(t, spec)
	if !ok {
		return nil, false
	}
	view := nodeview.New()
	nodeAt := func(at reftable.DocumentPointer) *yaml.Node {
		path, found := view.DocumentPath(table.Document(at.Doc).Root, at.Pointer)
		if !found {
			return nil
		}
		return path[len(path)-1]
	}
	out := map[jsontext.Pointer]string{}
	for site, chain := range sourceChains(table) {
		out[site] = chainAnswer(chain, nodeAt)
	}
	return out, true
}

// sourceChains returns the chain of each $ref site of the source, a schema's
// or a reference object's, by its pointer: a site read as several kinds of
// reference object, which only raw YAML is, by the first. A $dynamicRef the
// table reads as the $ref it spells is no $ref the library reads.
func sourceChains(table *reftable.ReferenceTargetTable) map[jsontext.Pointer]reftable.Chain {
	out := map[jsontext.Pointer]reftable.Chain{}
	for _, referenceSite := range table.ReferenceSites() {
		if referenceSite.Site.Doc == reftable.Source && referenceSite.Keyword == "$ref" {
			out[referenceSite.Site.Pointer] = referenceSite.Chain
		}
	}
	for _, reference := range table.References() {
		if _, seen := out[reference.Site.Pointer]; reference.Site.Doc == reftable.Source && !seen {
			out[reference.Site.Pointer] = reference.Chain
		}
	}
	return out
}

// binderEnds is binderAnswers by the pointer each chain ends on, which no
// order of the declarations moves.
func binderEnds(t *testing.T, spec string) (map[jsontext.Pointer]string, bool) {
	t.Helper()
	table, ok := loadedTable(t, spec)
	if !ok {
		return nil, false
	}
	out := map[jsontext.Pointer]string{}
	for site, chain := range sourceChains(table) {
		out[site] = fmt.Sprintf("%s %d#%s", chain.Status, chain.End.Doc, chain.End.Pointer)
	}
	return out, true
}

// loadedTable loads spec and returns its binding table, or false when load
// refuses spec.
func loadedTable(t *testing.T, spec string) (*reftable.ReferenceTargetTable, bool) {
	t.Helper()
	doc, _, err := load.Load(t.Context(), 0, compilers.Source{Path: location, Data: []byte(spec)}, load.Options{})
	require.NoError(t, err)
	if doc == nil {
		return nil, false
	}
	table := doc.Bindings.Table()
	require.NotNil(t, table)
	return table, true
}

// chainAnswer is the answer a chain gives: the position of the node it ends
// on, read by nodeAt, or why it ends on none.
func chainAnswer(chain reftable.Chain, nodeAt func(reftable.DocumentPointer) *yaml.Node) string {
	switch chain.Status {
	case reftable.Resolved:
		return nodeAnswer(nodeAt(chain.End))
	case reftable.Cyclic:
		return answerCyclic
	case reftable.OverBudget:
		return answerOverBudget
	default:
		return answerUnresolved
	}
}

// nodeAnswer is "resolved L:C", the line and column node is written at, an
// alias read as its anchor's node.
func nodeAnswer(node *yaml.Node) string {
	if node = nodeview.Deref(node); node == nil {
		return answerUnresolved
	}
	return fmt.Sprintf("resolved %d:%d", node.Line, node.Column)
}

// libraryAnswers is the oracle's child: over the JSON list of documents it
// is given, from where oracleSkipEnv says, it prints each document's index,
// its $ref sites in the library's walk order, then each site's answer as the
// library resolves them in that order, external references off.
func libraryAnswers(ctx context.Context, input []byte) string {
	var specs []string
	if err := json.Unmarshal(input, &specs); err != nil {
		return "input: " + err.Error()
	}
	startDoc, startSite := parseSkip(os.Getenv(oracleSkipEnv))
	for i := startDoc; i < len(specs); i++ {
		skip := 0
		if i == startDoc {
			skip = startSite
		}
		answerDocument(ctx, i, specs[i], skip)
	}
	return "done"
}

// answerDocument prints what libraryAnswers prints for one document, the
// first skip sites left unresolved.
func answerDocument(ctx context.Context, index int, spec string, skip int) {
	fmt.Printf("%s%d\n", docMark, index)
	doc, _, err := soa.Unmarshal(ctx, strings.NewReader(spec))
	if err != nil || doc == nil {
		return
	}
	sites, at := walkSites(ctx, doc)
	for _, pointer := range sites {
		fmt.Printf("%s%s\n", siteMark, pointer)
	}
	opts := references.ResolveOptions{TargetLocation: location, RootDocument: doc, DisableExternalRefs: true}
	for _, pointer := range sites[min(skip, len(sites)):] {
		answer, detail := libraryAnswer(ctx, at[pointer], opts)
		fmt.Printf("%s%s\t%s\t%q\n", answerMark, pointer, answer, detail)
	}
}

// objectReference is a reference object as the library's wrappers of every
// kind answer for one.
type objectReference interface {
	IsReference() bool
	IsResolved() bool
	Resolve(ctx context.Context, opts soa.ResolveOptions) ([]error, error)
	GetRootNode() *yaml.Node
}

// walkSites returns the pointer of each schema and reference object the
// library's walk of doc reaches that writes a $ref, in walk order, each once,
// and the model there: a schema or an objectReference.
func walkSites(ctx context.Context, doc *soa.OpenAPI) ([]jsontext.Pointer, map[jsontext.Pointer]any) {
	var sites []jsontext.Pointer
	at := map[jsontext.Pointer]any{}
	for item := range soa.Walk(ctx, doc) {
		// Match returns only what its matcher does, and this one never fails.
		_ = item.Match(soa.Matcher{Any: func(model any) error {
			pointer := typed.PositionOf(reftable.DocumentPointer{}, item.Location).Pointer
			w, ok := model.(interface{ IsReference() bool })
			if _, seen := at[pointer]; ok && w.IsReference() && !seen {
				sites, at[pointer] = append(sites, pointer), model
			}
			return nil
		}})
	}
	return sites, at
}

// libraryAnswer resolves model, a schema or an objectReference, as the library
// does and answers as chainAnswer does: the node its chain ends on, a loop the
// library names as one, or none, with the error the library gave, if any.
func libraryAnswer(ctx context.Context, model any, opts references.ResolveOptions) (string, string) {
	var err error
	var end func() *yaml.Node
	switch m := model.(type) {
	case *oas3.JSONSchema[oas3.Referenceable]:
		if !m.IsResolved() {
			_, err = m.Resolve(ctx, opts)
		}
		end = func() *yaml.Node {
			if s := m.GetResolvedSchema(); s != nil {
				return s.GetCore().GetRootNode()
			}
			return nil
		}
	case objectReference:
		if !m.IsResolved() {
			_, err = m.Resolve(ctx, opts)
		}
		end = m.GetRootNode
	default:
		return answerUnresolved, fmt.Sprintf("a site of no reference type: %T", model)
	}
	if err != nil {
		if strings.Contains(err.Error(), "circular reference") {
			return answerCyclic, err.Error()
		}
		return answerUnresolved, err.Error()
	}
	if node := end(); node != nil {
		return nodeAnswer(node), ""
	}
	return answerUnresolved, "no object and no error"
}

// parseSkip reads oracleSkipEnv's "document:site", or none.
func parseSkip(s string) (int, int) {
	d, site, ok := strings.Cut(s, ":")
	if !ok {
		return 0, 0
	}
	doc, errDoc := strconv.Atoi(d)
	at, errSite := strconv.Atoi(site)
	if errDoc != nil || errSite != nil {
		return 0, 0
	}
	return doc, at
}

// libraryAnswersOf runs the documents of docs at indices through children,
// oracleShards at once, and returns each one's answers by site, in the
// library's walk order.
func libraryAnswersOf(t *testing.T, docs []oracleDoc, indices []int) map[int][]siteAnswer {
	t.Helper()
	out := map[int][]siteAnswer{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for shard := range oracleShards {
		var mine []int
		for k := shard; k < len(indices); k += oracleShards {
			mine = append(mine, indices[k])
		}
		wg.Go(func() {
			got := runShard(t, docs, mine)
			mu.Lock()
			defer mu.Unlock()
			maps.Copy(out, got)
		})
	}
	wg.Wait()
	return out
}

// siteAnswer is what the library answered for one site, and the error it
// gave, if any.
type siteAnswer struct {
	site           jsontext.Pointer
	answer, detail string
}

// shardRun is what one shard's children have printed so far, by the shard's
// own index of each document.
type shardRun struct {
	sites   map[int][]jsontext.Pointer
	answers map[int]map[jsontext.Pointer]siteAnswer
	last    int
}

// runShard runs the documents at indices through one child after another,
// each starting past the site the last one died at, until one returns.
func runShard(t *testing.T, docs []oracleDoc, indices []int) map[int][]siteAnswer {
	t.Helper()
	specs := make([]string, len(indices))
	for k, i := range indices {
		specs[k] = docs[i].spec
	}
	input, err := json.Marshal(specs)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "shard.json")
	require.NoError(t, os.WriteFile(path, input, 0o600))

	run := shardRun{sites: map[int][]jsontext.Pointer{}, answers: map[int]map[jsontext.Pointer]siteAnswer{}, last: -1}
	skip := "0:0"
	for range maxChildren(specs) {
		result := runOracleChild(t, path, skip)
		run.read(result.output)
		if result.outcome == returned {
			break
		}
		next, ok := run.died(string(result.outcome))
		require.True(t, ok, "a child died before it reached a document:\n%.2000s", result.output)
		skip = next
	}
	out := map[int][]siteAnswer{}
	for k, i := range indices {
		for _, pointer := range run.sites[k] {
			out[i] = append(out[i], run.answers[k][pointer])
		}
	}
	return out
}

// maxChildren bounds the children one shard runs: one more than every site
// its documents could die at, counted as a site per line.
func maxChildren(specs []string) int {
	n := 1
	for _, s := range specs {
		n += strings.Count(s, "\n") + 1
	}
	return n
}

// runOracleChild runs the oracle's child over the documents at path, from
// skip, and reads how it ended.
func runOracleChild(t *testing.T, path, skip string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), oracleTimeout)
	defer cancel()
	env := []string{childEnv + "=binding-oracle", inputEnv + "=" + path, oracleSkipEnv + "=" + skip}
	cmd := exectest.Command(ctx, t, env, os.Args[0])
	out, err := cmd.CombinedOutput()
	code := 0
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		code = exit.ExitCode()
	} else if err != nil {
		require.NoError(t, ctx.Err(), "the child did not finish within %s", oracleTimeout)
		require.NoError(t, err, "the child did not start")
	}
	resultValue, ok := classify(string(out), code, ctx.Err() != nil)
	require.True(t, ok, "the oracle's child ended in a way no outcome names (%v):\n%.2000s", err, out)
	return resultValue
}

// read takes in what a child printed.
func (s *shardRun) read(out string) {
	lines := bufio.NewScanner(strings.NewReader(out))
	lines.Buffer(make([]byte, 0, 1<<16), 1<<24)
	for lines.Scan() {
		line := lines.Text()
		switch {
		case strings.HasPrefix(line, docMark):
			s.last, _ = strconv.Atoi(strings.TrimPrefix(line, docMark))
			s.sites[s.last] = nil
			if s.answers[s.last] == nil {
				s.answers[s.last] = map[jsontext.Pointer]siteAnswer{}
			}
		case strings.HasPrefix(line, siteMark):
			s.sites[s.last] = append(s.sites[s.last], jsontext.Pointer(strings.TrimPrefix(line, siteMark)))
		case strings.HasPrefix(line, answerMark):
			fields := strings.SplitN(strings.TrimPrefix(line, answerMark), "\t", 3)
			a := siteAnswer{site: jsontext.Pointer(fields[0])}
			if len(fields) == 3 {
				a.answer = fields[1]
				a.detail, _ = strconv.Unquote(fields[2])
			}
			s.answers[s.last][a.site] = a
		}
	}
}

// died records how the child ended at the first site of the last document it
// started that it had no answer for, and returns where the next child starts.
// It is false when the child died before it started any document.
func (s *shardRun) died(how string) (string, bool) {
	if s.last < 0 {
		return "", false
	}
	for k, site := range s.sites[s.last] {
		if _, answered := s.answers[s.last][site]; !answered {
			s.answers[s.last][site] = siteAnswer{site: site, answer: how}
			return fmt.Sprintf("%d:%d", s.last, k+1), true
		}
	}
	return fmt.Sprintf("%d:0", s.last+1), true
}

// disagreement is a site the compiler and the library answer differently,
// with the error the library gave, which no listing records.
type disagreement struct {
	doc, site, binder, library, detail string
}

// key identifies a disagreement whatever its reason.
func (d disagreement) key() string {
	return strings.Join([]string{d.doc, d.site, d.binder, d.library}, "\t")
}

// disagreements returns each site of doc the two answer differently. A site
// only the compiler reads, in raw YAML the library's walk does not reach, is
// none. Answers are compared by kind, and two ends at different positions as
// "resolved" against "resolved elsewhere".
func disagreements(doc string, binder map[jsontext.Pointer]string, library []siteAnswer) []disagreement {
	var out []disagreement
	for _, a := range library {
		b, ok := binder[a.site]
		if !ok {
			b = answerMissing
		}
		if b == a.answer {
			continue
		}
		disagreementValue := disagreement{doc: doc, site: string(a.site), binder: kindOf(b), library: kindOf(a.answer), detail: a.detail}
		if disagreementValue.binder == disagreementValue.library {
			disagreementValue.library += " elsewhere"
		}
		out = append(out, disagreementValue)
	}
	return out
}

// kindOf is an answer without the position it resolved at.
func kindOf(answer string) string {
	kind, _, _ := strings.Cut(answer, " ")
	return kind
}

// readDisagreements reads oracleDisagreements: one disagreement a line, its
// fields tab-separated, and the reason last.
func readDisagreements(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile(oracleDisagreements)
	if errors.Is(err, fs.ErrNotExist) && *update {
		return map[string]string{}
	}
	require.NoError(t, err, "read %s (run with -update to create it)", oracleDisagreements)
	out := map[string]string{}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimRight(line, "\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		require.Len(t, fields, 5, "%s: %q is not a document, a site, two answers and a reason", oracleDisagreements, line)
		disagreementValue := disagreement{doc: fields[0], site: fields[1], binder: fields[2], library: fields[3]}
		_, dup := out[disagreementValue.key()]
		require.False(t, dup, "%s lists %q twice", oracleDisagreements, line)
		out[disagreementValue.key()] = fields[4]
	}
	return out
}

// checkDisagreements requires every disagreement found to be listed, with a
// reason oracleReasons names, and every one listed to be found.
func checkDisagreements(t *testing.T, found []disagreement, listed map[string]string) {
	t.Helper()
	seen := map[string]bool{}
	for _, disagreement := range found {
		seen[disagreement.key()] = true
		reason, ok := listed[disagreement.key()]
		if !assert.True(t, ok, "a disagreement %s does not list: %s (the library: %q)", oracleDisagreements, disagreement.key(), disagreement.detail) {
			continue
		}
		assert.Contains(t, oracleReasons, reason, "%s gives a reason oracleReasons does not name: %s", disagreement.key(), reason)
	}
	for key := range listed {
		assert.True(t, seen[key], "%s lists a disagreement the oracle no longer finds: %s", oracleDisagreements, key)
	}
}

// oracleHeader opens oracleDisagreements.
const oracleHeader = `# Generated by:
#   go test ./compilers/openapi/internal/canary -run TestBindingOracle_AgreesWithTheLibrary -update
#
# Each site where the $ref the compiler binds, a schema's or a reference
# object's, ends on another node, or fails otherwise, than the parser library's
# resolver: document, site, the compiler's answer, the library's, and the
# reason, a key of oracleReasons. Regenerating keeps each reason a
# disagreement still has and marks a new one unclassified, which fails until a
# reason is written for it.
`

// writeDisagreements writes oracleDisagreements from what was found, each
// keeping the reason listed for it.
func writeDisagreements(t *testing.T, found []disagreement, listed map[string]string) {
	t.Helper()
	var b strings.Builder
	b.WriteString(oracleHeader)
	for _, disagreement := range found {
		reason, ok := listed[disagreement.key()]
		if !ok {
			reason = unclassified
		}
		b.WriteString(disagreement.key() + "\t" + reason + "\n")
	}
	require.NoError(t, os.MkdirAll(filepath.Dir(oracleDisagreements), 0o755))
	require.NoError(t, os.WriteFile(oracleDisagreements, []byte(b.String()), 0o644))
}

// oracleDocs returns every document the oracle compiles: each shape in each
// order it is declared in, each Test Suite group writing a reference, each
// fixture of the repository's corpus, and the documents the grammar of
// reachdocs_test.go generates (GitHub #916).
func oracleDocs(t *testing.T) []oracleDoc {
	t.Helper()
	var docs []oracleDoc
	for _, oracleShape := range oracleShapes() {
		docs = append(docs, oracleDoc{name: "shape/" + oracleShape.name, spec: oracleShape.document(false)})
		if !oracleShape.fixed {
			docs = append(docs, oracleDoc{name: "shape/" + oracleShape.name + "/reversed", spec: oracleShape.document(true)})
		}
	}
	docs = append(docs, suiteDocs(t)...)
	docs = append(docs, fixtureDocs(t)...)
	for i, spec := range genReachFuzzDocs() {
		docs = append(docs, oracleDoc{name: fmt.Sprintf("generated/%03d", i), spec: spec})
	}
	return docs
}

// suiteDocs wraps each JSON Schema Test Suite group of 2020-12 whose schema
// writes a reference as the component T of a document of its own, named by
// the group (openapicases.SuiteGroups).
func suiteDocs(t *testing.T) []oracleDoc {
	t.Helper()
	groups, err := openapicases.SuiteGroups()
	require.NoError(t, err)
	var docs []oracleDoc
	for _, group := range groups {
		if !strings.Contains(string(group.Schema), `"$ref"`) {
			continue
		}
		docs = append(docs, oracleDoc{name: "suite/" + group.Name,
			spec: head + "components:\n  schemas:\n    T: " + string(group.Schema) + "\n"})
	}
	require.NotEmpty(t, docs, "no group of the suite writes a reference")
	return docs
}

// fixtureRoots are the corpus directories whose specs the oracle reads.
var fixtureRoots = []string{"testdata/openapi", "testdata/conformance", "testdata/golden"}

// fixtureDocs returns each YAML spec of the repository's corpus.
func fixtureDocs(t *testing.T) []oracleDoc {
	t.Helper()
	var docs []oracleDoc
	for _, root := range fixtureRoots {
		dir := filepath.Join(repoRoot, root)
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(path) != ".yaml" {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			docs = append(docs, oracleDoc{name: "fixture/" + filepath.ToSlash(rel), spec: string(data)})
			return nil
		})
		require.NoError(t, err)
	}
	slices.SortFunc(docs, func(a, b oracleDoc) int { return strings.Compare(a.name, b.name) })
	require.NotEmpty(t, docs)
	return docs
}
