// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package manifest

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
)

const (
	utf8BOM      = "\xef\xbb\xbf"
	digestPrefix = "sha256:"
)

// errWriteAfterSum reports a write to a Digester whose Sum has been taken.
var errWriteAfterSum = errors.New("written to a digester after its sum was taken")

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
// so a file of any size is digested without being held: it keeps the content's
// first bytes until a byte-order mark can be told, a count of the line feeds
// and carriage returns not yet flushed, and a fixed buffer of what the hash is
// next written. Its zero value is ready to use. Sum ends it: a write after Sum
// fails. It is not safe for concurrent use.
type Digester struct {
	hash hash.Hash
	sum  string
	// normalized gathers what the hash is next written, so a file of short
	// lines costs few writes into it. A hash refuses no write, so neither does
	// this, and no error of it is read.
	normalized   bufio.Writer
	prefixLength int
	// pendingLineFeeds counts the line feeds read since the last other byte,
	// and pendingCarriageReturns the carriage returns read after them: the
	// feeds are dropped where the content ends, and the returns where a feed
	// ends their run.
	pendingLineFeeds, pendingCarriageReturns int
	// prefix holds the content's first prefixLength bytes until prefixTaken:
	// until there are as many as a byte-order mark's, or the content ends.
	prefix              [len(utf8BOM)]byte
	prefixTaken, summed bool
}

// Write normalizes p into the digest. It never fails before Sum, and always
// after it.
func (d *Digester) Write(p []byte) (int, error) {
	if d.summed {
		return 0, errWriteAfterSum
	}
	d.write(p)
	return len(p), nil
}

// write normalizes content into the digest of a Digester not yet summed.
func (d *Digester) write(content []byte) {
	d.lazyInit()
	if !d.prefixTaken {
		content = d.takePrefix(content)
	}
	d.writeLines(content)
}

// lazyInit makes the hash of a zero Digester.
func (d *Digester) lazyInit() {
	if d.hash == nil {
		d.hash = sha256.New()
		d.normalized.Reset(d.hash)
	}
}

// takePrefix moves content's first bytes into prefix until it holds as many as
// a byte-order mark, and returns what follows them. Once it does, it writes
// them, a mark dropped; until then it takes all of content.
func (d *Digester) takePrefix(content []byte) []byte {
	taken := copy(d.prefix[d.prefixLength:], content)
	d.prefixLength += taken
	if d.prefixLength < len(utf8BOM) {
		return nil
	}
	d.prefixTaken = true
	d.writeLines(bytes.TrimPrefix(d.prefix[:], []byte(utf8BOM)))
	return content[taken:]
}

// writeLines hashes content a line at a time, buffering each line feed and the
// carriage returns ending a line until a later byte says whether they stay. A
// return inside a line is content, written with it.
func (d *Digester) writeLines(content []byte) {
	for len(content) > 0 {
		next := bytes.IndexByte(content, '\n')
		line := content
		if next >= 0 {
			line = content[:next]
		}
		kept := bytes.TrimRight(line, "\r")
		if len(kept) > 0 {
			d.flushLineEnds()
			d.normalized.Write(kept)
		}
		if next < 0 {
			d.pendingCarriageReturns += len(line) - len(kept)
			return
		}
		// A feed ends the run of returns before it, which are dropped.
		d.pendingCarriageReturns = 0
		d.pendingLineFeeds++
		content = content[next+1:]
	}
}

// flushLineEnds hashes the pending line feeds and carriage returns, which a
// byte that is neither shows to be content.
func (d *Digester) flushLineEnds() {
	for range d.pendingLineFeeds {
		d.normalized.WriteByte('\n')
	}
	for range d.pendingCarriageReturns {
		d.normalized.WriteByte('\r')
	}
	d.pendingLineFeeds, d.pendingCarriageReturns = 0, 0
}

// Sum returns "sha256:" and the lowercase hex digest of what was written,
// normalized. Trailing line feeds are dropped, and carriage returns no feed
// ends are kept with the feeds before them. It ends the Digester, and a later
// call returns the same sum.
func (d *Digester) Sum() string {
	if d.summed {
		return d.sum
	}
	d.lazyInit()
	if !d.prefixTaken {
		// Fewer bytes than a byte-order mark holds are content, as a mark cut
		// short is.
		d.writeLines(d.prefix[:d.prefixLength])
	}
	if d.pendingCarriageReturns > 0 {
		d.flushLineEnds()
	}
	d.normalized.Flush()
	var sum [sha256.Size]byte
	d.summed = true
	d.sum = digestPrefix + hex.EncodeToString(d.hash.Sum(sum[:0]))
	return d.sum
}
