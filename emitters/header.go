// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/dexpace/morphic/pathfmt"
)

// MaxHeaderBytes is how much of a file's start HeaderPlacement.HasMarker reads.
// It holds a shebang line, of which Linux reads at most 256 bytes, and a
// comment line after it with room to spare. A target whose first line runs
// longer, as minified output may, places its marker first or nowhere.
const MaxHeaderBytes = 1024

// headerConversionMargin is how many bytes a UTF-8 byte-order mark and "\r\n"
// line endings, which a checkout may give a file, add before a generated-by
// line: three of the mark before the first line, and one "\r" ending the first
// line. Generate holds a marker that many bytes inside MaxHeaderBytes, so
// reconciliation, reading MaxHeaderBytes of a file a checkout gave either, still
// finds it.
const headerConversionMargin = len("\uFEFF") + len("\r")

// HasMarker reports whether GeneratedMarker lies wholly on the line p names,
// reading only content[:min(len(content), MaxHeaderBytes)]. The first line is
// the bytes read before the first "\n", or all of them where none is; the
// second is the bytes after that "\n", to the next or to the end of those read,
// so a file of one line has none. HeaderNone, and a value outside the
// placements, is never marked. Generate holds each marker to it with room for a
// byte-order mark and a "\r", and reconciliation calls it on a file not the
// generation's (docs/emitters/contract/emitter.md#the-generated-by-line).
func (p HeaderPlacement) HasMarker(content []byte) bool {
	read := content[:min(len(content), MaxHeaderBytes)]
	switch p {
	case HeaderFirstLine:
		return firstLineHoldsMarker(read)
	case HeaderSecondLine:
		_, afterFirstLine, found := bytes.Cut(read, []byte("\n"))
		return found && firstLineHoldsMarker(afterFirstLine)
	case HeaderNone:
		return false
	default:
		return false
	}
}

// firstLineHoldsMarker reports whether GeneratedMarker lies wholly in the
// bytes of text before its first "\n", or in all of text where it holds none.
func firstLineHoldsMarker(text []byte) bool {
	line, _, _ := bytes.Cut(text, []byte("\n"))
	return bytes.Contains(line, []byte(GeneratedMarker))
}

// checkHeaders returns nil where each of artifacts holds its generated-by
// line where its Header says, and otherwise an error naming the first
// artifact that does not, its path and its Header, and the rule broken
// (docs/emitters/contract/emitter.md#the-generated-by-line).
func checkHeaders(artifacts []Artifact) error {
	for index, artifact := range artifacts {
		if err := checkHeader(artifact.Header, artifact.Content); err != nil {
			return fmt.Errorf("artifact %d path %s: header %s: %w",
				index, pathfmt.Quote(artifact.Path), quoteBounded(string(artifact.Header)), err)
		}
	}
	return nil
}

// checkHeader returns nil where placement is HeaderNone, or names a line of
// content that HasMarker finds holding GeneratedMarker within MaxHeaderBytes
// less headerConversionMargin, and otherwise an error naming the rule broken.
// A value outside the placements is refused before HasMarker is asked, so it
// is never read as one of them.
func checkHeader(placement HeaderPlacement, content []byte) error {
	const checked = MaxHeaderBytes - headerConversionMargin
	switch placement {
	case HeaderNone:
		return nil
	case HeaderFirstLine, HeaderSecondLine:
		if placement.HasMarker(content[:min(len(content), checked)]) {
			return nil
		}
		return fmt.Errorf("the line does not hold %s within the first %d bytes", quoteBounded(GeneratedMarker), checked)
	default:
		return errors.New("is not first_line, second_line or none")
	}
}
