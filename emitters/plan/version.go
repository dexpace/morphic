// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"

	"github.com/dexpace/morphic/ir"
)

// DocumentDigest returns the digest naming document, which a plan's version
// hashes and a manifest records: the lowercase hexadecimal SHA-256 of
// document's canonical JSON with its sources and diagnostics left out, which
// no plan reads, so a spec moved or reformatted digests alike. A nil document
// is an error; any other is the codec's.
func DocumentDigest(document *ir.Document) (string, error) {
	if document == nil {
		return "", errors.New("digest a document: nil document")
	}
	// A shallow copy: the encoder reads it and nothing writes it.
	read := *document
	read.Sources, read.Diagnostics = nil, nil
	hasher := sha256.New()
	if err := json.MarshalWrite(hasher, &read, ir.CanonicalOptions()); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// versionOf returns the plan version of document under policy
// (docs/emitters/plan/overview.md#the-plans-version): the SHA-256, in
// hexadecimal, of the 32 bytes document's digest names followed by policy's
// canonical JSON. The digest's fixed length ends it where the policy's bytes
// begin. It fails for a document that does not encode.
func versionOf(document *ir.Document, policy Policy) (string, error) {
	// One error flows through every step, since only the document's encoding
	// fails: the digest's hexadecimal decodes, and a policy of plain data
	// encodes.
	digest, err := DocumentDigest(document)
	hasher := sha256.New()
	if err == nil {
		var sum []byte
		sum, err = hex.DecodeString(digest)
		hasher.Write(sum)
	}
	if err == nil {
		err = json.MarshalWrite(hasher, policy, ir.CanonicalOptions())
	}
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
