// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
)

// digestOf returns document's digest, requiring it to be one.
func digestOf(t *testing.T, document *ir.Document) string {
	t.Helper()
	digest, err := plan.DocumentDigest(document)
	require.NoError(t, err)
	require.Len(t, digest, 64, "a SHA-256 in hexadecimal")
	return digest
}

func TestDocumentDigest_LeavesOutSourcesAndDiagnostics(t *testing.T) {
	t.Parallel()
	reference := digestOf(t, widgetDoc())

	moved := widgetDoc()
	moved.Sources = []ir.SourceInfo{{Path: "moved/widgets.yaml"}, {Path: "overlay.yaml"}}
	moved.Diagnostics = []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityWarning, "test/other", "reworded", ir.Provenance{})}
	assert.Equal(t, reference, digestOf(t, moved), "a spec moved or reformatted digests alike")

	renamed := widgetDoc()
	renamed.Types["type/widget"].Common().Name = ir.NamingFor("gadget")
	assert.NotEqual(t, reference, digestOf(t, renamed), "a type renamed moves the digest")
}

func TestDocumentDigest_IsTheSHA256OfTheDocumentsCanonicalJSON(t *testing.T) {
	t.Parallel()
	stripped := widgetDoc()
	stripped.Sources, stripped.Diagnostics = nil, nil
	encoded, err := json.Marshal(stripped)
	require.NoError(t, err)
	sum := sha256.Sum256(encoded)

	assert.Equal(t, hex.EncodeToString(sum[:]), digestOf(t, widgetDoc()))
}

func TestDocumentDigest_IsWhatThePlansDigestHashes(t *testing.T) {
	t.Parallel()
	policy, err := plan.DefaultPolicy(1)
	require.NoError(t, err)
	document := widgetDoc()
	digest, err := hex.DecodeString(digestOf(t, document))
	require.NoError(t, err)
	require.Len(t, digest, sha256.Size)
	policyJSON, err := json.Marshal(policy, ir.CanonicalOptions())
	require.NoError(t, err)
	want := sha256.Sum256(append(digest, policyJSON...))

	assert.Equal(t, hex.EncodeToString(want[:]), build(t, document, policy).Digest,
		"the digest hashes the document digest's 32 bytes, then the policy's canonical JSON")
}

func TestDocumentDigest_WritesNotItsDocument(t *testing.T) {
	t.Parallel()
	document := widgetDoc()
	digestOf(t, document)
	assert.Empty(t, cmp.Diff(widgetDoc(), document), "digesting wrote the document (-want +got)")
}

func TestDocumentDigest_RefusesWhatHasNoDigest(t *testing.T) {
	t.Parallel()
	digest, err := plan.DocumentDigest(nil)
	require.EqualError(t, err, "digest the document: nil document")
	assert.Empty(t, digest)

	unencodable := widgetDoc()
	unencodable.Name = "not UTF-8: \xff"
	digest, err = plan.DocumentDigest(unencodable)
	require.ErrorContains(t, err, `digest the document: encode it as JSON: "/name": invalid JSON after byte `,
		"the codec's error, worded alike in every process, and no file's: the JSON is what the document encodes to")
	assert.Empty(t, digest)
}
