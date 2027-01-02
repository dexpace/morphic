// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable_test

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
)

// TestBind_ReadsIdentifiers pins how a $ref names a schema by an identifier,
// as JSON Schema 2020-12 §8.2 reads one: a plain name its resource declares as
// an $anchor or a $dynamicAnchor, every schema under no $id being in the
// document's resource, as OAS 3.1 reads one, and a URI an $id declares, by
// RFC 3986 and normalized. A relative URI no $id declares names the document
// at the URI the $id above it makes of it, and a name two schemas declare
// names neither.
func TestBind_ReadsIdentifiers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, schemas string
		site, want    jsontext.Pointer
		why           reftable.Reason
	}{
		{"an anchor another component declares", "    A: {$ref: '#a'}\n    B: {$anchor: a}\n",
			"/components/schemas/A", "/components/schemas/B", 0},
		{"an anchor a definition declares", "    A: {$ref: '#a'}\n    B: {$defs: {d: {$anchor: a}}}\n",
			"/components/schemas/A", "/components/schemas/B/$defs/d", 0},
		{"a dynamic anchor, read as an anchor", "    A: {$ref: '#a'}\n    B: {$dynamicAnchor: a}\n",
			"/components/schemas/A", "/components/schemas/B", 0},
		{"an anchor of its own resource", "    B: {$id: 'https://x.test/b', $defs: {d: {$anchor: a}}, " +
			"properties: {p: {$ref: '#a'}}}\n", "/components/schemas/B/properties/p", "/components/schemas/B/$defs/d", 0},
		{"no anchor of another resource", "    A: {$ref: '#a'}\n    B: {$id: 'https://x.test/b', $anchor: a}\n",
			"/components/schemas/A", "", reftable.NoAnchor},
		{"an anchor the resource it names declares", "    A: {$ref: 'https://x.test/b#a'}\n" +
			"    B: {$id: 'https://x.test/b', $defs: {d: {$anchor: a}}}\n", "/components/schemas/A", "/components/schemas/B/$defs/d", 0},
		{"an anchor of the resource an $id writing it starts", "    A: {$ref: 'https://x.test/b#a'}\n" +
			"    B: {$id: 'https://x.test/b', $anchor: a}\n", "/components/schemas/A", "/components/schemas/B", 0},
		{"two anchors of one resource", "    A: {$ref: '#a'}\n    B: {$anchor: a}\n    C: {$dynamicAnchor: a}\n",
			"/components/schemas/A", "", reftable.DuplicateAnchor},
		{"no name an anchor cannot hold", "    A: {$ref: '#a'}\n    B: {$anchor: '1a'}\n", "/components/schemas/A", "", reftable.NoAnchor},
		{"no anchor written in an example", "    A: {$ref: '#a'}\n    B: {example: {$anchor: a}}\n",
			"/components/schemas/A", "", reftable.NoAnchor},
		{"the schema an $id names", "    A: {$ref: 'https://x.test/b'}\n    B: {$id: 'https://x.test/b'}\n",
			"/components/schemas/A", "/components/schemas/B", 0},
		{"a pointer from the root of the resource an $id names", "    A: {$ref: 'https://x.test/b#/properties/p'}\n" +
			"    B: {$id: 'https://x.test/b', properties: {p: {}}}\n", "/components/schemas/A", "/components/schemas/B/properties/p", 0},
		{"a pointer from the root of its own resource", "    B: {$id: 'https://x.test/b', properties: {p: {$ref: '#/$defs/d'}}, " +
			"$defs: {d: {}}}\n", "/components/schemas/B/properties/p", "/components/schemas/B/$defs/d", 0},
		{"the root of its own resource", "    B: {$id: 'https://x.test/b', properties: {p: {$ref: '#'}}}\n",
			"/components/schemas/B/properties/p", "/components/schemas/B", 0},
		{"nothing past the root of its own resource", "    B: {$id: 'https://x.test/b', properties: {p: {$ref: " +
			"'#/components/schemas/C'}}}\n    C: {}\n", "/components/schemas/B/properties/p", "", reftable.NoResourceTarget},
		{"a URI relative to the $id above it", "    B: {$id: 'https://x.test/s/b', properties: {p: {$ref: 'c'}}}\n" +
			"    C: {$id: 'https://x.test/s/c'}\n", "/components/schemas/B/properties/p", "/components/schemas/C", 0},
		{"an absolute path against the $id above it", "    B: {$id: 'https://x.test/s/b', properties: {p: {$ref: '/c'}}}\n" +
			"    C: {$id: 'https://x.test/c'}\n", "/components/schemas/B/properties/p", "/components/schemas/C", 0},
		{"an $id relative to the $id above it", "    A: {$ref: 'https://x.test/s/c'}\n" +
			"    B: {$id: 'https://x.test/s/b', $defs: {c: {$id: c}}}\n", "/components/schemas/A", "/components/schemas/B/$defs/c", 0},
		{"an $id relative to the document", "    A: {$ref: 'b.json'}\n    B: {$id: b.json}\n",
			"/components/schemas/A", "/components/schemas/B", 0},
		{"a document for a relative URI no $id declares", "    B: {$id: 'https://x.test/b', properties: {p: {$ref: 'c'}}}\n",
			"/components/schemas/B/properties/p", "", reftable.ExternalOff},
		{"a document for an absolute URI no $id declares", "    B: {$id: 'https://x.test/b', properties: {p: {$ref: " +
			"'https://x.test/c'}}}\n", "/components/schemas/B/properties/p", "", reftable.ExternalOff},
		{"no URI two $ids declare", "    A: {$ref: 'https://x.test/b'}\n    B: {$id: 'https://x.test/b'}\n" +
			"    C: {$id: 'https://x.test/b'}\n", "/components/schemas/A", "", reftable.DuplicateID},
		{"an $id restating the URI it is in starts nothing", "    A: {$ref: 'https://x.test/b'}\n" +
			"    B: {$id: 'https://x.test/b', $defs: {d: {$id: 'https://x.test/b', $ref: '#/$defs/e'}, e: {}}}\n",
			"/components/schemas/A", "/components/schemas/B", 0},
		{"an $id naming the document is the document's", "    B: {$id: 'sub/b.json', $defs: {d: {$id: '../spec.yaml', " +
			"$ref: '#/components/schemas/C'}}}\n    C: {}\n", "/components/schemas/B/$defs/d", "/components/schemas/C", 0},
		{"no $id with a fragment", "    A: {$ref: 'https://x.test/b'}\n    B: {$id: 'https://x.test/b#f'}\n",
			"/components/schemas/A", "", reftable.ExternalOff},
		{"a URI as RFC 3986 normalizes it", "    A: {$ref: 'https://x.test/a~b%2f/./c'}\n" +
			"    B: {$id: 'HTTPS://X.Test/a%7Eb%2F/c'}\n", "/components/schemas/A", "/components/schemas/B", 0},
		{"a URI no base can name", "    B: {$id: 'https://x.test/b', properties: {p: {$ref: '%zz'}}}\n",
			"/components/schemas/B/properties/p", "", reftable.Unreadable},
		{"an $id of a fragment alone starts nothing", "    B: {$id: '#', $ref: '#/components/schemas/C'}\n    C: {}\n",
			"/components/schemas/B", "/components/schemas/C", 0},
		{"an opaque URI's escapes as RFC 3986 normalizes them", "    A: {$ref: 'urn:x:a~%zz%2f%'}\n" +
			"    B: {$id: 'urn:x:a%7e%zz%2F%'}\n", "/components/schemas/A", "/components/schemas/B", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			referenceSite := entryAt(t, bound(t, head+"components:\n  schemas:\n"+tc.schemas, resolving), tc.site)
			if tc.want == "" {
				assert.Equal(t, tc.why, referenceSite.Hop.Reason, referenceSite.Hop.FailureReason())
				return
			}
			require.Equal(t, reftable.Resolved, referenceSite.Hop.Status, referenceSite.Hop.FailureReason())
			assert.Equal(t, documentPointerAt(tc.want), referenceSite.Hop.Target, "an identifier is placed where its schema is written")
			assert.Equal(t, reftable.Schema, referenceSite.Hop.Role)
		})
	}
}

// TestBind_ReadsNoIdentifierTheModelIgnores pins where no identifier is read:
// the fields beside a reference object's $ref, which OpenAPI ignores. One
// written beside a path item's $ref is read, as a mount reads those fields
// (docs/compilers/openapi.md#path-item-ref-fields).
func TestBind_ReadsNoIdentifierTheModelIgnores(t *testing.T) {
	t.Parallel()
	table := bound(t, "openapi: 3.1.0\ninfo: {title: t, version: '1'}\n"+
		"paths:\n  /a:\n    $ref: '#/components/pathItems/I'\n    parameters: [{name: p, in: query, schema: {$anchor: i}}]\n"+
		"components:\n  pathItems:\n    I: {}\n"+
		"  parameters:\n    P: {$ref: '#/components/parameters/Q', schema: {$anchor: p}}\n    Q: {name: q, in: query}\n"+
		"  schemas:\n    A: {$ref: '#p'}\n    B: {$ref: '#i'}\n", resolving)
	assert.Equal(t, reftable.NoAnchor, entryAt(t, table, "/components/schemas/A").Hop.Reason)
	b := entryAt(t, table, "/components/schemas/B")
	require.Equal(t, reftable.Resolved, b.Hop.Status, b.Hop.FailureReason())
	assert.Equal(t, documentPointerAt("/paths/~1a/parameters/0/schema"), b.Hop.Target)
}

// TestBind_ReadsTheSourcesIdentifiersFromAnotherDocument pins whose
// identifiers answer where: the source's answer a $ref another document
// writes, and another document's are not read.
func TestBind_ReadsTheSourcesIdentifiersFromAnotherDocument(t *testing.T) {
	t.Parallel()
	table := bound(t, head+"components:\n  schemas:\n    A: {$ref: 'other.yaml#/S'}\n    B: {$id: 'https://x.test/b'}\n"+
		"    C: {$ref: 'other.yaml#t'}\n", withDocuments(map[string]string{
		"other.yaml": "S: {$ref: 'https://x.test/b'}\nT: {$anchor: t}\n",
	}))
	a := entryAt(t, table, "/components/schemas/A")
	require.Equal(t, reftable.Resolved, a.Chain.Status)
	assert.Equal(t, documentPointerAt("/components/schemas/B"), a.Chain.End)
	assert.Equal(t, reftable.DocumentPointer{Doc: 1, Pointer: "/T"}, entryAt(t, table, "/components/schemas/C").Hop.Target)
}

// TestBind_ReadsAMappingValueNamingNoComponentAsAReference pins which
// discriminator mapping values the table reads: each naming no schema
// component of the source (Config.Components), as a $ref written at the
// discriminator, with a fragment or without, against the resource the
// discriminator is in, and the defaultMapping alike. A value naming a
// component is the lowering's to read by name.
func TestBind_ReadsAMappingValueNamingNoComponentAsAReference(t *testing.T) {
	t.Parallel()
	cfg := resolving
	cfg.Components = []string{"D", "X", "Y"}
	table := bound(t, head+"components:\n  schemas:\n"+
		"    D:\n      $id: 'https://x.test/d'\n"+
		"      discriminator: {propertyName: k, mapping: {x: '#x', y: 'y', n: 'Y'}, defaultMapping: 'y#'}\n"+
		"    X: {$anchor: x}\n    Y: {$id: 'https://x.test/y'}\n", cfg)
	disc := reftable.DocumentPointer{Pointer: "/components/schemas/D/discriminator"}

	mapping, ok := table.Mapping(disc, "#x")
	require.True(t, ok)
	assert.Equal(t, reftable.NoAnchor, mapping.Hop.Reason, "an anchor of the document's resource, read in d's")
	for _, value := range []string{"y", "y#"} {
		mapping, ok := table.Mapping(disc, value)
		require.True(t, ok, "%q names no component, so it is a URI reference", value)
		require.Equal(t, reftable.Resolved, mapping.Hop.Status, value)
		assert.Equal(t, documentPointerAt("/components/schemas/Y"), mapping.Hop.Target, "%q is read against d's resource", value)
	}
	_, ok = table.Mapping(disc, "Y")
	assert.False(t, ok, "a value naming a component is read by name, not by the table")
}

// TestBind_LocatesAnAbsoluteURIUnderAnID pins that an absolute URI written
// under an $id, which no $id declares, names the document Config.Locate
// places, and is unreadable where it places none.
func TestBind_LocatesAnAbsoluteURIUnderAnID(t *testing.T) {
	t.Parallel()
	cfg := resolving
	cfg.Locate = func(uri, base string) (string, bool) {
		if uri == "https://x.test/nowhere" {
			return "", false
		}
		return resolving.Locate(uri, base)
	}
	table := bound(t, head+"components:\n  schemas:\n"+
		"    B: {$id: 'https://x.test/b', properties: {p: {$ref: 'https://x.test/nowhere'}}}\n", cfg)
	referenceSite := entryAt(t, table, "/components/schemas/B/properties/p")
	assert.Equal(t, reftable.Unreadable, referenceSite.Hop.Reason)
	assert.Equal(t, "the document it names could not be read: it names no document a reference can", referenceSite.Hop.FailureReason())
}

// TestBind_NamesTheDocumentByItsNormalizedURI pins that an $id naming the
// source's own URI, spelled otherwise, names the document's resource, and
// that a name no URI parses names none.
func TestBind_NamesTheDocumentByItsNormalizedURI(t *testing.T) {
	t.Parallel()
	cfg := resolving
	cfg.Self = "https://x.test/Spec.yaml"
	table := bound(t, head+"components:\n  schemas:\n"+
		"    B: {$id: 'https://x.test/b', $defs: {d: {$id: 'HTTPS://X.TEST/Spec.yaml', $ref: '#/components/schemas/C'}}}\n"+
		"    C: {}\n", cfg)
	assert.Equal(t, documentPointerAt("/components/schemas/C"), entryAt(t, table, "/components/schemas/B/$defs/d").Hop.Target)

	table = bound(t, head+"components:\n  schemas:\n    A: {$ref: 'other.yaml#/X'}\n", reftable.Config{Self: "/spec%zz.yaml"})
	assert.Equal(t, reftable.ExternalOff, entryAt(t, table, "/components/schemas/A").Hop.Reason)
}

// TestBind_ReadsARelativeURIUnderAnIDWhereTheIDPlacesIt pins the document a
// relative URI no $id declares names under an $id: the one at the URI the $id
// makes of it by RFC 3986, never the one beside the source, and read as that
// URI rather than placed by Config.Locate, which here reads a path against a
// URL as a local one, as the load phase's does (GitHub #936). A relative $id
// places its base as a $ref places a document.
func TestBind_ReadsARelativeURIUnderAnIDWhereTheIDPlacesIt(t *testing.T) {
	t.Parallel()
	var opened []string
	cfg := withDocuments(map[string]string{
		"https://x.test/s/c.yaml": "C: {type: string}\n", "https://x.test/c.yaml": "C: {type: integer}\n",
		"/dir/c.yaml": "C: {type: boolean}\n", "/dir/schemas/tag.json": "T: {type: string}\n",
	})
	open := cfg.Open
	cfg.Open = func(name, from string) (*yaml.Node, error) { opened = append(opened, name); return open(name, from) }
	cfg.Self = "/dir/spec.yaml"
	cfg.Locate = func(uri, base string) (string, bool) {
		if strings.HasPrefix(uri, "/") {
			return uri, true
		}
		return resolving.Locate(uri, base)
	}
	table := bound(t, head+"components:\n  schemas:\n"+
		"    B: {$id: 'https://x.test/s/b', properties: {p: {$ref: 'c.yaml#/C'}, q: {$ref: '/c.yaml#/C'}}}\n"+
		"    R: {$id: 'schemas/pet.json', properties: {t: {$ref: 'tag.json#/T'}}}\n", cfg)

	for site, want := range map[jsontext.Pointer]string{
		"/components/schemas/B/properties/p": "https://x.test/s/c.yaml",
		"/components/schemas/B/properties/q": "https://x.test/c.yaml",
		"/components/schemas/R/properties/t": "/dir/schemas/tag.json",
	} {
		referenceSite := entryAt(t, table, site)
		require.Equal(t, reftable.Resolved, referenceSite.Hop.Status, "%s: %s", site, referenceSite.Hop.FailureReason())
		assert.Equal(t, want, table.Document(referenceSite.Hop.Target.Doc).Name, site)
	}
	assert.NotContains(t, opened, "/dir/c.yaml", "never the document beside the source")
	assert.NotContains(t, opened, "/c.yaml", "never the path Locate makes of an absolute path against a URL")
}

// TestBind_RefusesAReadUnderAnIDAsItsSpellingsWould pins Config.Refuse for a
// read under an $id: it judges the $ref as written while only relative-path
// $ids moved its base, and otherwise the URI the read resolves to, so no $id
// makes a refused location of a relative $ref, while one the refusal admits,
// an https URL under an absolute path's $id, is read. A relative $id under a
// source named by an absolute path keeps a relative $ref relative.
func TestBind_RefusesAReadUnderAnIDAsItsSpellingsWould(t *testing.T) {
	t.Parallel()
	cfg := withDocuments(map[string]string{"/dir/schemas/tag.json": "T: {}\n", "https://x.test/e.yaml": "E: {}\n"})
	cfg.Self, cfg.Locate = "/dir/spec.yaml", resolving.Locate
	var refused []string
	cfg.Refuse = func(uri string) error {
		if strings.HasPrefix(uri, "/") || strings.HasPrefix(uri, "urn:") {
			refused = append(refused, uri)
			return errors.New("refused " + uri)
		}
		return nil
	}
	table := bound(t, head+"components:\n  schemas:\n"+
		"    A: {$id: '/srv/a.json', properties: {p: {$ref: 'b.json#/B'}}}\n"+
		"    U: {$id: 'urn:x:a', properties: {p: {$ref: 'b#/B'}}}\n"+
		"    N: {$id: '/srv/n.json', $defs: {d: {$id: 'https://x.test/d', properties: {p: {$ref: 'e.yaml#/E'}}}}}\n"+
		"    M: {$id: '/srv/m/a.json', $defs: {d: {$id: 'sub/b.json', properties: {p: {$ref: 'c.json#/C'}}}}}\n"+
		"    R: {$id: 'schemas/pet.json', properties: {t: {$ref: 'tag.json#/T'}}}\n", cfg)

	for site, want := range map[jsontext.Pointer]string{
		"/components/schemas/A/properties/p":         "refused /srv/b.json",
		"/components/schemas/M/$defs/d/properties/p": "refused /srv/m/sub/c.json",
		"/components/schemas/U/properties/p":         "refused urn:",
	} {
		why := entryAt(t, table, site).Hop.FailureReason()
		assert.True(t, strings.HasPrefix(why, "the document it names could not be read: "+want), "%s: %s", site, why)
	}
	for _, site := range []jsontext.Pointer{"/components/schemas/N/$defs/d/properties/p", "/components/schemas/R/properties/t"} {
		referenceSite := entryAt(t, table, site)
		assert.Equal(t, reftable.Resolved, referenceSite.Hop.Status, "%s: %s", site, referenceSite.Hop.FailureReason())
	}
	assert.NotContains(t, refused, "/dir/schemas/tag.json", "a relative $id keeps a relative $ref relative")
}

// TestReachable pins which documents a reference may read, by where the
// document writing it was read from: one read over http or https, its scheme
// in any case, reads only another so read, and any other reads any.
func TestReachable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		from, target string
		want         bool
	}{
		{"https://h/a.yaml", "https://h/b.yaml", true},
		{"HTTP://h/a.yaml", "http://other/b.yaml", true},
		{"https://h/a.yaml", "file:///etc/passwd", false},
		{"https://h/a.yaml", "/etc/passwd", false},
		{"https://h/a.yaml", `C:\x.yaml`, false},
		{"https://h/a.yaml", "urn:example:x", false},
		{"https://h/a.yaml", "b.yaml", false},
		{"/dir/a.yaml", "file:///etc/passwd", true},
		{"/dir/a.yaml", "https://h/b.yaml", true},
		{"file:///dir/a.yaml", "/etc/passwd", true},
		{"a.yaml", "b.yaml", true},
	} {
		assert.Equal(t, tc.want, reftable.Reachable(tc.from, tc.target), "%s -> %s", tc.from, tc.target)
	}
}

// TestBind_AReferenceInANetworkDocumentReadsOnlyTheNetwork pins the binder's
// own judgement of a reference written in a document read over the network:
// one naming a file, as written or through an $id above it, is refused
// unread, before it is placed or read, a mapping value's too, and the
// source named back by its own location is refused alike; one on the network
// is read, and an identifier the document declares is no location, so it is
// never refused.
func TestBind_AReferenceInANetworkDocumentReadsOnlyTheNetwork(t *testing.T) {
	t.Parallel()
	cfg := withDocuments(map[string]string{"/dir/secret.yaml": "X: {}\n", "https://h/b.yaml": "B: {}\n"})
	var located []string
	cfg.Self, cfg.Locate = "https://h/spec.yaml", func(uri, base string) (string, bool) {
		located = append(located, uri)
		return resolving.Locate(uri, base)
	}
	open := cfg.Open
	var opened []string
	cfg.Open = func(name, from string) (*yaml.Node, error) {
		opened = append(opened, name)
		return open(name, from)
	}
	table := bound(t, head+"components:\n  schemas:\n"+
		"    F: {$ref: 'file:///dir/secret.yaml#/X'}\n"+
		"    I: {$id: 'file:///dir/', properties: {p: {$ref: 'secret.yaml#/X'}}}\n"+
		"    M: {oneOf: [{type: object}], discriminator: {propertyName: k, mapping: {a: 'file:///dir/secret.yaml#/X'}}}\n"+
		"    S: {$ref: 'https://h/spec.yaml#/components/schemas/B'}\n"+
		"    N: {$ref: 'b.yaml#/B'}\n"+
		"    U: {$id: 'urn:x:u', type: string}\n"+
		"    V: {$ref: 'urn:x:u'}\n"+
		"    B: {type: string}\n", cfg)

	for _, site := range []jsontext.Pointer{"/components/schemas/F", "/components/schemas/I/properties/p"} {
		assert.Equal(t, "the document it names could not be read: "+reftable.OffNetwork, entryAt(t, table, site).Hop.FailureReason(), site)
	}
	mapping, ok := table.Mapping(documentPointerAt("/components/schemas/M/discriminator"), "file:///dir/secret.yaml#/X")
	require.True(t, ok)
	assert.Equal(t, "the document it names could not be read: "+reftable.OffNetwork, mapping.Hop.FailureReason())
	for _, site := range []jsontext.Pointer{"/components/schemas/S", "/components/schemas/N", "/components/schemas/V"} {
		referenceSite := entryAt(t, table, site)
		assert.Equal(t, reftable.Resolved, referenceSite.Hop.Status, "%s: %s", site, referenceSite.Hop.FailureReason())
	}
	assert.Equal(t, []string{"https://h/b.yaml"}, opened, "nothing local is opened")
	assert.NotContains(t, located, "file:///dir/secret.yaml", "nor placed, which may ask the reader")

	back := withDocuments(map[string]string{"https://h/b.yaml": "B: {$ref: 'file:///dir/spec.yaml#/components/schemas/T'}\n"})
	back.Self, back.Locate = "file:///dir/spec.yaml", resolving.Locate
	table = bound(t, head+"components:\n  schemas:\n    A: {$ref: 'https://h/b.yaml#/B'}\n    T: {type: string}\n", back)
	referenceSite, ok := table.SchemaRefAt(reftable.DocumentPointer{Doc: 1, Pointer: "/B"})
	require.True(t, ok)
	assert.Equal(t, "the document it names could not be read: "+reftable.OffNetwork, referenceSite.Hop.FailureReason(),
		"the source, named back from the network by its own location")
}
