// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/jsonerror"
)

// DocumentDigest returns the digest naming document, which a plan's version
// hashes and a manifest records: the lowercase hexadecimal SHA-256 of
// document's canonical JSON with its sources and diagnostics left out, which
// no plan reads, so a spec moved or reformatted digests alike. A nil document
// is an error; any other is the codec's.
func DocumentDigest(document *ir.Document) (string, error) {
	if document == nil {
		return "", errors.New("digest the document: nil document")
	}
	sum, err := documentDigestSum(document)
	if err != nil {
		return "", fmt.Errorf("digest the document: encode it as JSON: %w", err)
	}
	return hex.EncodeToString(sum[:]), nil
}

// documentDigestSum returns the raw SHA-256 bytes of document's canonical JSON
// with its sources and diagnostics left out, shared by DocumentDigest and
// versionOf so the plan version hashes the 32 bytes directly. Its error is the
// codec's, for each caller to say what the encoding was for, and document is not
// nil.
func documentDigestSum(document *ir.Document) ([sha256.Size]byte, error) {
	// A shallow copy: the encoder reads it and nothing writes it.
	read := *document
	read.Sources, read.Diagnostics = nil, nil
	hasher := sha256.New()
	if err := json.MarshalWrite(hasher, &read, ir.CanonicalOptions()); err != nil {
		return [sha256.Size]byte{}, jsonerror.Describe(err)
	}
	var sum [sha256.Size]byte
	hasher.Sum(sum[:0])
	return sum, nil
}

// versionOf returns the plan version of document under policy
// (docs/emitters/plan/overview.md#the-plans-version): the SHA-256, in
// hexadecimal, of the 32 bytes document's digest names followed by policy's
// canonical JSON. The digest's fixed length ends it where the policy's bytes
// begin. It fails for a document that does not encode.
func versionOf(document *ir.Document, policy Policy) (string, error) {
	// One error flows through both steps, since only the document's encoding
	// fails: a policy of plain data encodes.
	sum, err := documentDigestSum(document)
	var version [sha256.Size]byte
	if err == nil {
		hasher := sha256.New()
		hasher.Write(sum[:])
		err = json.MarshalWrite(hasher, policy, ir.CanonicalOptions())
		hasher.Sum(version[:0])
	}
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(version[:]), nil
}
