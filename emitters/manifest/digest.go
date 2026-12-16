// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package manifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
)

const (
	utf8BOM      = "\xef\xbb\xbf"
	digestPrefix = "sha256:"
	// heldBatchBytes is how many held line endings one write into the hash
	// carries, from a batch the Digester keeps, so a run of any length is
	// hashed without allocating.
	heldBatchBytes = 64
)

// errSummed reports a write to a Digester whose Sum has been taken.
var errSummed = errors.New("manifest: digester: written after its sum was taken")

// Digest returns "sha256:" followed by the lowercase hex SHA-256 of content
// after stripping at most one leading UTF-8 byte-order mark, dropping every CR
// in a run that ends at a LF, and then dropping trailing LF bytes
// (docs/emitters/write-integrate.md). It writes content through a [Digester],
// so the rule has one implementation.
//
// A CR no LF follows is kept as content. Keep regions are not excluded yet;
// region normalization lands with merging (GitHub #2263).
func Digest(content []byte) string {
	var digester Digester
	digester.write(content)
	return digester.Sum()
}

// Digester applies Digest's normalization to bytes as they stream through it,
// so a file of any size is digested without being held: it keeps only the
// byte-order mark's first bytes until they are told apart and the line feeds
// and carriage returns it has not yet placed. Its zero value is ready to use.
// Sum ends it: a write after Sum fails.
type Digester struct {
	hash hash.Hash
	// start holds the first bytes while they may yet be a byte-order mark.
	start []byte
	// heldFeeds counts the line feeds read since the last other byte, and
	// heldReturns the carriage returns read after them: the feeds are dropped
	// where the content ends, and the returns where a feed ends their run.
	heldFeeds, heldReturns int
	started, summed        bool
	sum                    string
	// batch holds the held line endings one write hashes.
	batch [heldBatchBytes]byte
}

// Write normalizes p into the digest. It never fails before Sum, and always
// after it.
func (d *Digester) Write(p []byte) (int, error) {
	if d.summed {
		return 0, errSummed
	}
	d.write(p)
	return len(p), nil
}

// write normalizes p into the digest of a Digester not yet summed.
func (d *Digester) write(p []byte) {
	if d.hash == nil {
		d.hash = sha256.New()
	}
	if d.started {
		d.place(p)
		return
	}
	d.start = append(d.start, p...)
	if len(d.start) < len(utf8BOM) && bytes.HasPrefix([]byte(utf8BOM), d.start) {
		return
	}
	d.started = true
	d.place(bytes.TrimPrefix(d.start, []byte(utf8BOM)))
	d.start = nil
}

// place hashes p, holding each line feed and carriage return until a later
// byte says whether it stays.
func (d *Digester) place(p []byte) {
	for len(p) > 0 {
		next := bytes.IndexAny(p, "\r\n")
		if next < 0 {
			d.release()
			d.hash.Write(p)
			return
		}
		if next > 0 {
			d.release()
			d.hash.Write(p[:next])
		}
		if p[next] == '\n' {
			// A feed ends the run of returns before it, which are dropped.
			d.heldReturns = 0
			d.heldFeeds++
		} else {
			d.heldReturns++
		}
		p = p[next+1:]
	}
}

// release hashes the held feeds and returns, which a byte that is neither
// shows to be content.
func (d *Digester) release() {
	d.writeRepeated('\n', d.heldFeeds)
	d.writeRepeated('\r', d.heldReturns)
	d.heldFeeds, d.heldReturns = 0, 0
}

// writeRepeated hashes count copies of character, a batch at a time.
func (d *Digester) writeRepeated(character byte, count int) {
	if count == 0 {
		return
	}
	batch := d.batch[:min(count, heldBatchBytes)]
	for index := range batch {
		batch[index] = character
	}
	for ; count > len(batch); count -= len(batch) {
		d.hash.Write(batch)
	}
	d.hash.Write(batch[:count])
}

// Sum returns "sha256:" and the lowercase hex digest of what was written,
// normalized. Trailing line feeds are dropped, and carriage returns no feed
// ends are kept with the feeds before them. It ends the Digester, and a later
// call returns the same sum.
func (d *Digester) Sum() string {
	if d.summed {
		return d.sum
	}
	if d.hash == nil {
		d.hash = sha256.New()
	}
	if !d.started {
		// Fewer bytes than a byte-order mark holds, each a prefix of it: they
		// are content, as a mark cut short is.
		d.place(d.start)
	}
	if d.heldReturns > 0 {
		d.release()
	}
	d.summed = true
	d.sum = digestPrefix + hex.EncodeToString(d.hash.Sum(nil))
	return d.sum
}
