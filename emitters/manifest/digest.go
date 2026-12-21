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
	// hashBufferBytes is how many bytes a Digester gathers before it writes
	// them into the hash, so a file of short lines costs few writes and a run
	// of held line endings of any length allocates nothing.
	hashBufferBytes = 4 << 10
)

// errSummed reports a write to a Digester whose Sum has been taken.
var errSummed = errors.New("written to a digester after its sum was taken")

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
// so a file of any size is digested without being held: it keeps at most a
// byte-order mark's first bytes until they are told apart, a count of the
// line feeds and carriage returns it has not yet placed, and a fixed buffer of
// what the hash is next written. Its zero value is ready to use. Sum ends it:
// a write after Sum fails.
type Digester struct {
	hash hash.Hash
	// start holds the first startBytes bytes while they may yet be a
	// byte-order mark.
	start      [len(utf8BOM)]byte
	startBytes int
	// heldFeeds counts the line feeds read since the last other byte, and
	// heldReturns the carriage returns read after them: the feeds are dropped
	// where the content ends, and the returns where a feed ends their run.
	heldFeeds, heldReturns int
	started, summed        bool
	sum                    string
	// buffer holds the first buffered bytes the hash is next written.
	buffer   [hashBufferBytes]byte
	buffered int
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
	if !d.started {
		p = d.takeStart(p)
	}
	d.place(p)
}

// takeStart moves p's first bytes into start while they may yet be a
// byte-order mark, and returns what follows them. Once they are told apart it
// places them, a whole mark dropped; until then it takes all of p.
func (d *Digester) takeStart(p []byte) []byte {
	taken := copy(d.start[d.startBytes:], p)
	d.startBytes += taken
	start := d.start[:d.startBytes]
	if d.startBytes < len(utf8BOM) && bytes.HasPrefix([]byte(utf8BOM), start) {
		return nil
	}
	d.started = true
	d.place(bytes.TrimPrefix(start, []byte(utf8BOM)))
	return p[taken:]
}

// place hashes p a line at a time, holding each line feed and the carriage
// returns ending a line until a later byte says whether they stay. A return
// inside a line is content, written with it.
func (d *Digester) place(p []byte) {
	for len(p) > 0 {
		next := bytes.IndexByte(p, '\n')
		line := p
		if next >= 0 {
			line = p[:next]
		}
		content := bytes.TrimRight(line, "\r")
		if len(content) > 0 {
			d.release()
			d.emit(content)
		}
		if next < 0 {
			d.heldReturns += len(line) - len(content)
			return
		}
		// A feed ends the run of returns before it, which are dropped.
		d.heldReturns = 0
		d.heldFeeds++
		p = p[next+1:]
	}
}

// release hashes the held feeds and returns, which a byte that is neither
// shows to be content.
func (d *Digester) release() {
	d.emitRepeated('\n', d.heldFeeds)
	d.emitRepeated('\r', d.heldReturns)
	d.heldFeeds, d.heldReturns = 0, 0
}

// emit adds p to what the hash is written, through the buffer, or straight
// into the hash where the buffer is empty and p would fill it.
func (d *Digester) emit(p []byte) {
	if d.buffered == 0 && len(p) >= len(d.buffer) {
		d.hash.Write(p)
		return
	}
	for len(p) > 0 {
		if d.buffered == len(d.buffer) {
			d.flush()
		}
		copied := copy(d.buffer[d.buffered:], p)
		d.buffered += copied
		p = p[copied:]
	}
}

// emitRepeated adds count copies of character to what the hash is written.
func (d *Digester) emitRepeated(character byte, count int) {
	for count > 0 {
		if d.buffered == len(d.buffer) {
			d.flush()
		}
		chunk := d.buffer[d.buffered:min(len(d.buffer), d.buffered+count)]
		for index := range chunk {
			chunk[index] = character
		}
		d.buffered += len(chunk)
		count -= len(chunk)
	}
}

// flush writes the buffer into the hash and empties it.
func (d *Digester) flush() {
	d.hash.Write(d.buffer[:d.buffered])
	d.buffered = 0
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
		d.place(d.start[:d.startBytes])
	}
	if d.heldReturns > 0 {
		d.release()
	}
	d.flush()
	var sum [sha256.Size]byte
	d.summed = true
	d.sum = digestPrefix + hex.EncodeToString(d.hash.Sum(sum[:0]))
	return d.sum
}
