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

// DocumentDigest returns the digest naming doc, which a plan's version hashes
// and a manifest records: the lowercase hexadecimal SHA-256 of doc's canonical
// JSON with its sources and diagnostics left out, which no plan reads, so a
// spec moved or reformatted digests alike. A nil doc is an error; any other is
// the codec's.
func DocumentDigest(doc *ir.Document) (string, error) {
	sum, err := documentSum(doc)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(sum), nil
}

// documentSum is the SHA-256 DocumentDigest writes in hexadecimal, the one
// function that digests a document.
func documentSum(doc *ir.Document) ([]byte, error) {
	if doc == nil {
		return nil, errors.New("digest a document: nil document")
	}
	// A shallow copy: the encoder reads it and nothing writes it.
	read := *doc
	read.Sources, read.Diagnostics = nil, nil
	hasher := sha256.New()
	if err := json.MarshalWrite(hasher, &read, ir.CanonicalOptions()); err != nil {
		return nil, err
	}
	return hasher.Sum(nil), nil
}

// versionOf returns the plan version of doc under policy
// (docs/emitters/plan/overview.md#the-plans-version): the SHA-256, in
// hexadecimal, of doc's digest, its 32 bytes, followed by policy's canonical
// JSON. The digest's fixed length ends it where the policy's bytes begin. It
// fails for a document that does not encode.
func versionOf(doc *ir.Document, policy Policy) (string, error) {
	sum, err := documentSum(doc)
	hasher := sha256.New()
	hasher.Write(sum)
	if err == nil {
		err = json.MarshalWrite(hasher, policy, ir.CanonicalOptions())
	}
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
