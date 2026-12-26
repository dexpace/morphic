// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package manifest_test

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
)

func TestDigest_IsBlindToWhatACheckoutChanges(t *testing.T) {
	t.Parallel()
	const (
		wantLines = "sha256:7e18f737311b2dc3b2f269dd78396b0351f14fb66efa879f768cb23181883c78"
		wantEmpty = "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	)

	rows := []struct {
		name    string
		content string
		want    string
	}{
		{name: "base lines", content: "a\nb", want: wantLines},
		{name: "trailing LF", content: "a\nb\n", want: wantLines},
		{name: "CRLF with trailing CRLF", content: "a\r\nb\r\n", want: wantLines},
		{name: "leading BOM", content: "\ufeffa\nb", want: wantLines},
		{name: "multiple trailing LF", content: "a\nb\n\n", want: wantLines},
		{name: "CRLF without trailing newline", content: "a\r\nb", want: wantLines},
		{name: "BOM and multiple trailing CRLF", content: "\ufeffa\r\nb\r\n\r\n", want: wantLines},
		{name: "empty", content: "", want: wantEmpty},
		{name: "single LF", content: "\n", want: wantEmpty},
		{name: "single CRLF", content: "\r\n", want: wantEmpty},
		{name: "BOM only", content: "\ufeff", want: wantEmpty},
		{name: "BOM and LF", content: "\ufeff\n", want: wantEmpty},
		{name: "CR before CRLF", content: "a\r\r\nb", want: wantLines},
		{name: "CRs before CRLF and a trailing CR before CRLF", content: "a\r\r\r\nb\r\r\n", want: wantLines},
		{name: "LF and a trailing CR before CRLF", content: "a\nb\r\r\n", want: wantLines},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, row.want, manifest.Digest([]byte(row.content)), "content %q", row.content)
		})
	}
}

func TestDigest_SeesWhatAnEditChanges(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name     string
		content  string
		unedited string
	}{
		{name: "added leading space on second line", content: "a\n b"},
		{name: "lone CR", content: "a\rb"},
		{name: "double BOM", content: "\ufeff\ufeffa\nb"},
		{name: "interior blank line", content: "a\n\nb"},
		{name: "leading space", content: " a\nb"},
		{name: "trailing space", content: "a\nb "},
		{name: "trailing CR", content: "a\nb\r"},
		{name: "trailing CR alone", content: "a\r", unedited: "a"},
		{name: "CR after LF", content: "a\n\rb"},
		{name: "leading LF", content: "\na\nb"},
		{name: "space before LF", content: "a \nb"},
		{name: "tab before LF", content: "a\t\nb"},
		{name: "trailing BOM", content: "a\nb\ufeff"},
		{name: "BOM inside content", content: "a\n\ufeffb"},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			unedited := row.unedited
			if unedited == "" {
				unedited = "a\nb"
			}
			assert.NotEqual(t, manifest.Digest([]byte(unedited)), manifest.Digest([]byte(row.content)),
				"content %q against %q", row.content, unedited)
		})
	}
}

// TestDigest_KeepsAStrictPrefixOfABOM holds the bytes of a byte-order mark
// cut short to content: only the whole mark is dropped, so a file of its
// first byte or two digests as those bytes, never as an empty file.
func TestDigest_KeepsAStrictPrefixOfABOM(t *testing.T) {
	t.Parallel()
	for content, want := range map[string]string{
		"\xef":     "sha256:4d4d75d742863ab9656f3d5f76dff8589c3922e95a24ea6812157ffe4aaa3b6b",
		"\xef\xbb": "sha256:f257f0501a5e137710e26f1c35ddd32ce2b5752f20274a648cb6d0347849a5a9",
	} {
		assert.Equal(t, want, manifest.Digest([]byte(content)), "%q", content)
		var digester manifest.Digester
		_, err := digester.Write([]byte(content))
		require.NoError(t, err)
		assert.Equal(t, want, digester.Sum(), "%q streamed", content)
	}
}

// TestDigest_IsBlindToEveryCheckoutOfShortContent holds every string of up to
// seven bytes of a, CR and LF to the SHA-256 of its canonical spelling, to
// digesting as that spelling does, and as itself with a CR inserted before, or
// removed from before, any LF.
func TestDigest_IsBlindToEveryCheckoutOfShortContent(t *testing.T) {
	t.Parallel()
	const maxLength = 7
	alphabet := []byte("a\r\n")
	carriageReturnsBeforeLineFeed := regexp.MustCompile("\r+\n")
	canonical := func(content string) string {
		return strings.TrimRight(carriageReturnsBeforeLineFeed.ReplaceAllString(content, "\n"), "\n")
	}

	checked := 0
	for length := 0; length <= maxLength; length++ {
		combinations := 1
		for range length {
			combinations *= len(alphabet)
		}
		for combination := range combinations {
			content := make([]byte, length)
			for position, remaining := 0, combination; position < length; position++ {
				content[position] = alphabet[remaining%len(alphabet)]
				remaining /= len(alphabet)
			}
			checked++
			checkCheckoutBlindness(t, string(content), canonical(string(content)))
		}
	}
	assert.Equal(t, 3280, checked, "strings of up to %d bytes of a, CR and LF", maxLength)
}

func checkCheckoutBlindness(t *testing.T, content, canonical string) {
	t.Helper()
	want := manifest.Digest([]byte(content))
	canonicalSum := sha256.Sum256([]byte(canonical))
	assert.Equal(t, "sha256:"+hex.EncodeToString(canonicalSum[:]), want, "%q digested as %q", content, canonical)
	assert.Equal(t, want, manifest.Digest([]byte(canonical)), "%q against its canonical spelling %q", content, canonical)
	for position := range len(content) {
		if content[position] != '\n' {
			continue
		}
		inserted := content[:position] + "\r" + content[position:]
		assert.Equal(t, want, manifest.Digest([]byte(inserted)), "%q against %q", content, inserted)
		if position > 0 && content[position-1] == '\r' {
			removed := content[:position-1] + content[position:]
			assert.Equal(t, want, manifest.Digest([]byte(removed)), "%q against %q", content, removed)
		}
	}
}

// TestDigester_MatchesDigestAtEverySplit holds a Digester written in two parts,
// cut at every byte, to Digest of the whole, so its held byte-order mark, line
// feeds and carriage returns cross a write as they cross nothing in one.
func TestDigester_MatchesDigestAtEverySplit(t *testing.T) {
	t.Parallel()
	for _, content := range []string{
		"", "\ufeff", "\xef", "\xef\xbb", "\xef\xbbx", "\ufeff\ufeffa", "\ufeff\r\n",
		"a\r", "a\r\r", "a\n\r", "\r\r\na\r\r\r\n", "a\r\nb\r\n\r\n", "a\n\n\n",
		"a\n\rb", "\n\r\n\r", "a\rb\r\n", "\r", "\n", "\r\n", "x\n\r\r\ny\r",
	} {
		want := manifest.Digest([]byte(content))
		for split := range len(content) + 1 {
			var digester manifest.Digester
			for _, part := range []string{content[:split], content[split:]} {
				written, err := digester.Write([]byte(part))
				require.NoError(t, err)
				require.Equal(t, len(part), written)
			}
			assert.Equal(t, want, digester.Sum(), "%q split at %d", content, split)
		}
	}
}

// TestDigester_HashesALongRunOfHeldBytes holds a run of carriage returns, and a
// run of line feeds a byte follows, longer than one batch of held bytes, to the
// digest of the same bytes spelled out.
func TestDigester_HashesALongRunOfHeldBytes(t *testing.T) {
	t.Parallel()
	for _, content := range []string{
		"a" + strings.Repeat("\r", 10000),
		"a" + strings.Repeat("\n", 10000) + "b",
	} {
		var digester manifest.Digester
		for start := 0; start < len(content); start += 7 {
			_, err := digester.Write([]byte(content[start:min(start+7, len(content))]))
			require.NoError(t, err)
		}
		sum := sha256.Sum256([]byte(content))
		assert.Equal(t, "sha256:"+hex.EncodeToString(sum[:]), digester.Sum(), "%d bytes", len(content))
	}
}

// TestDigester_HashesContentPastItsBuffer holds lines longer than the bytes a
// Digester gathers before it writes the hash, written whole and in parts of
// every size around that bound, to the digest of the normalized bytes spelled
// out, so neither a line written straight into the hash nor a full buffer
// reorders what the hash reads.
func TestDigester_HashesContentPastItsBuffer(t *testing.T) {
	t.Parallel()
	long, longer := strings.Repeat("x", 5000), strings.Repeat("y", 3000)+strings.Repeat("z", 2000)
	content := "\ufeff" + long + "\r\n" + longer + "\r\r\n" + long + "\n\n\n"
	normalized := sha256.Sum256([]byte(long + "\n" + longer + "\n" + long))
	want := "sha256:" + hex.EncodeToString(normalized[:])
	assert.Equal(t, want, manifest.Digest([]byte(content)))
	for _, size := range []int{1, 4095, 4096, 4097, 6000} {
		var digester manifest.Digester
		for start := 0; start < len(content); start += size {
			_, err := digester.Write([]byte(content[start:min(start+size, len(content))]))
			require.NoError(t, err)
		}
		assert.Equal(t, want, digester.Sum(), "written %d bytes at a time", size)
	}
}

// TestDigester_EndsAtItsSum holds a Digester to the sum it took: a later Sum
// returns it again, and a write after it fails and changes nothing.
func TestDigester_EndsAtItsSum(t *testing.T) {
	t.Parallel()
	// Bytes held back until the content ends are placed once: a carriage
	// return no feed followed, and too few first bytes to tell a mark by.
	for _, content := range []string{"a\r", "\xef", "ab"} {
		var digester manifest.Digester
		_, err := digester.Write([]byte(content))
		require.NoError(t, err)
		sum := digester.Sum()
		assert.Equal(t, manifest.Digest([]byte(content)), sum, "%q", content)

		written, err := digester.Write([]byte("b"))
		require.Error(t, err)
		assert.Zero(t, written)
		assert.Equal(t, sum, digester.Sum(), "%q", content)
	}

	var unwritten manifest.Digester
	assert.Equal(t, manifest.Digest(nil), unwritten.Sum(), "the zero Digester digests nothing")
}

// TestDigest_AllocatesAlikeWhateverItsLines holds the digest of content to as
// many allocations at ten lines as at ten thousand: a batch of held line
// endings made afresh at each line grows with them. Not parallel: the count
// is the process's.
func TestDigest_AllocatesAlikeWhateverItsLines(t *testing.T) {
	few := []byte(strings.Repeat("line\r\n", 10))
	many := []byte(strings.Repeat("line\r\n", 10000))
	fewAllocations := testing.AllocsPerRun(10, func() { manifest.Digest(few) })
	manyAllocations := testing.AllocsPerRun(10, func() { manifest.Digest(many) })
	assert.Equal(t, fewAllocations, manyAllocations, "allocations at 10 lines and at 10,000")
}
