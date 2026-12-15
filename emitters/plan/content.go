// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// contentClass is a class of media types one [Policy.ContentRanking] entry
// ranks together (docs/emitters/plan/responses.md#one-choice).
type contentClass string

// The classes a ranking entry may name.
const (
	// classJSON is application/json and every media type ending +json.
	classJSON contentClass = "json"
	// classForm is application/x-www-form-urlencoded.
	classForm contentClass = "form"
	// classMultipart is every multipart/ media type.
	classMultipart contentClass = "multipart"
	// classBinary is application/octet-stream.
	classBinary contentClass = "binary"
)

const (
	// asciiWhitespace is the ASCII whitespace strings.TrimSpace trims, so a
	// media type of ASCII alone has the normal form the compiler reads.
	asciiWhitespace = "\t\n\v\f\r "
	// maxQuoted bounds the bytes of a ranking entry a finding quotes.
	maxQuoted = 64
)

// contentRanking is a [Policy.ContentRanking] as the election reads it: each
// valid entry's rank, its place among the valid entries, by its normal form
// for a media type and by its class for a class. Its zero value ranks
// nothing.
type contentRanking struct {
	mediaTypes map[string]int
	classes    map[contentClass]int
	// length counts the valid entries: the rank of a media type none ranks.
	length int
}

// readRanking returns entries as the election reads them, and an error
// emitters/plan/policy-invalid, in entry order, for each entry it leaves out:
// one that is neither a class nor a media type in normal form, and one whose
// normal form repeats an earlier valid entry's.
func readRanking(entries []string) (contentRanking, []ir.Diagnostic) {
	if len(entries) == 0 {
		return contentRanking{}, nil
	}
	ranking := contentRanking{mediaTypes: map[string]int{}, classes: map[contentClass]int{}}
	seen := make(map[string]int, len(entries))
	var findings []ir.Diagnostic
	for index, entry := range entries {
		normal := normalMediaType(entry)
		class, isClass := classNamed(normal)
		if !isClass && !isMediaType(normal) {
			findings = append(findings, policyInvalid(index, entry, "is neither a content class nor a media type"))
			continue
		}
		if earlier, repeated := seen[normal]; repeated {
			findings = append(findings, policyInvalid(index, entry, fmt.Sprintf("repeats entry %d", earlier)))
			continue
		}
		seen[normal] = index
		if isClass {
			ranking.classes[class] = ranking.length
		} else {
			ranking.mediaTypes[normal] = ranking.length
		}
		ranking.length++
	}
	return ranking, findings
}

// ownRanking returns a copy of entries for a plan to hold, nil where entries
// is empty, which ranks nothing as nil does, so the plan decodes to what
// encoded it.
func ownRanking(entries []string) []string {
	if len(entries) == 0 {
		return nil
	}
	return slices.Clone(entries)
}

// policyInvalid reports the ranking entry at index, which the plan leaves out
// because it is as why says.
func policyInvalid(index int, entry, why string) ir.Diagnostic {
	return ir.NewDiagnostic(ir.SeverityError, codePolicyInvalid,
		fmt.Sprintf("ContentRanking entry %d, %s, %s, so the plan ranks contents as if it were left out",
			index, quoteBounded(entry), why),
		ir.Provenance{Source: ir.NoSource})
}

// quoteBounded returns text quoted as Go quotes a string, cut to its first
// [maxQuoted] bytes and marked where it was cut.
func quoteBounded(text string) string {
	if len(text) <= maxQuoted {
		return strconv.Quote(text)
	}
	return strconv.Quote(text[:maxQuoted]) + "…"
}

// elect returns the content of contents r elects
// (docs/emitters/plan/responses.md#one-choice), an element of contents
// itself, or nil where contents is empty: the one of least rank, then of the
// smaller MediaType as written, compared as bytes, then the earliest. One
// content is elected unranked.
func (r contentRanking) elect(contents []ir.Content) *ir.Content {
	switch len(contents) {
	case 0:
		return nil
	case 1:
		return &contents[0]
	}
	elected, electedRank := 0, r.rank(contents[0].MediaType)
	for index := 1; index < len(contents); index++ {
		rank := r.rank(contents[index].MediaType)
		if rank < electedRank || rank == electedRank && contents[index].MediaType < contents[elected].MediaType {
			elected, electedRank = index, rank
		}
	}
	return &contents[elected]
}

// rank returns the rank of mediaType: an entry's naming its normal form, else
// the least of the entries naming a class that admits it, else r.length. A
// media type's own entry decides before a class entry, whatever their order.
func (r contentRanking) rank(mediaType string) int {
	normal := normalMediaType(mediaType)
	if rank, named := r.mediaTypes[normal]; named {
		return rank
	}
	least := r.length
	for _, class := range classesAdmitting(normal) {
		if rank, ranked := r.classes[class]; ranked {
			least = min(least, rank)
		}
	}
	return least
}

// classesAdmitting returns the classes admitting normal, a media type in
// normal form: none, one, or both json and multipart, as a multipart/…+json
// media type is.
func classesAdmitting(normal string) []contentClass {
	var classes []contentClass
	if normal == "application/json" || strings.HasSuffix(normal, "+json") {
		classes = append(classes, classJSON)
	}
	if normal == "application/x-www-form-urlencoded" {
		classes = append(classes, classForm)
	}
	if strings.HasPrefix(normal, "multipart/") {
		classes = append(classes, classMultipart)
	}
	if normal == "application/octet-stream" {
		classes = append(classes, classBinary)
	}
	return classes
}

// classNamed returns the class normal names, and false where it names none.
func classNamed(normal string) (contentClass, bool) {
	switch class := contentClass(normal); class {
	case classJSON, classForm, classMultipart, classBinary:
		return class, true
	}
	return "", false
}

// isMediaType reports whether normal, a ranking entry in normal form, reads
// as a media type: exactly one "/", with text on both sides.
func isMediaType(normal string) bool {
	kind, subtype, found := strings.Cut(normal, "/")
	return found && kind != "" && subtype != "" && !strings.Contains(subtype, "/")
}

// normalMediaType returns mediaType's normal form: the text before its first
// ";", with leading and trailing ASCII whitespace removed, in ASCII lower
// case. Every other byte is kept, so no two keys differing outside ASCII
// share a form.
func normalMediaType(mediaType string) string {
	mediaType, _, _ = strings.Cut(mediaType, ";")
	lowered := []byte(strings.Trim(mediaType, asciiWhitespace))
	for index, letter := range lowered {
		if 'A' <= letter && letter <= 'Z' {
			lowered[index] = letter + ('a' - 'A')
		}
	}
	return string(lowered)
}
