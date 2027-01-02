// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package compilerkit_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/ir"
)

// TestNamingHint_KeepsADerivedHint pins the pass-through half: a hint a compiler
// derived from a position is the name, and nothing here rewrites it.
func TestNamingHint_KeepsADerivedHint(t *testing.T) {
	t.Parallel()
	assert.Equal(t, ir.Naming{Hint: "connection_domain"}, compilerkit.NamingHint("connection_domain"))
}

// TestNamingHint_NeutralizesTheContextItWasDerivedFrom is what makes the hint
// channel a name rather than a transcription. A hint is derived from a position
// the source named — a component key, an operationId, a header name, a $ref
// target — so it arrives carrying whatever casing and punctuation that source
// used, and it is the only name an anonymous type has for an emitter to render
// (GitHub #54).
func TestNamingHint_NeutralizesTheContextItWasDerivedFrom(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ hint, want string }{
		{"connectionDomain", "connection_domain"},
		{"OrderBody", "order_body"},
		{"X-Report-List", "x_report_list"},
		{"rollout.state", "rollout_state"},
		{"get /pets/{petId}", "get_pets_pet_id"},
		{"***", "empty"}, // no words to render, so the same minting an empty hint gets
	} {
		assert.Equal(t, ir.Naming{Hint: tc.want}, compilerkit.NamingHint(tc.hint), "hint %q", tc.hint)
	}
}

// TestNamingHint_EmptyHintIsMintedAName is the same defect reached through the
// other channel: a hint derived from a position the source left unnamed comes
// out empty, and passing it through leaves the node nameless just as an empty
// source did.
func TestNamingHint_EmptyHintIsMintedAName(t *testing.T) {
	t.Parallel()
	assert.Equal(t, ir.Naming{Hint: "empty"}, compilerkit.NamingHint(""))
}

// TestNaming_MintedNameIsNeutral holds the minted word to the rule every other
// name in the IR is held to (invariant 4): it must be renderable by an emitter
// that expects neutral words, which means the grammar has to leave it unchanged.
func TestNaming_MintedNameIsNeutral(t *testing.T) {
	t.Parallel()
	minted := compilerkit.NamingHint("").Hint
	assert.Equal(t, minted, ir.CanonicalWords(minted),
		"the minted hint is already what the canonical grammar produces")
}

// TestSubHint_MintsTheEnclosingHint is the case NamingHint alone does not reach:
// a child named after its position inside another. Concatenating onto an empty
// enclosing hint yields "_item", which is non-empty — so the presence rule
// passes it — while being a shape no grammar produces. Minting first is what
// keeps the child agreeing with the node it hangs off.
func TestSubHint_MintsTheEnclosingHint(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "empty_item", compilerkit.SubHint("", "item"))
	assert.Equal(t, "widget_item", compilerkit.SubHint("widget", "item"),
		"an enclosing hint that is really there is untouched")
}

// TestSubHint_NeutralizesBothHalves pins that a composed hint is neutral however
// its two halves were spelled. Either can arrive from a source name — the
// enclosing position's, and the $ref target a union branch takes its role from —
// so neutralizing only the whole would still be a word sequence whichever half
// carried the casing, and neutralizing only the parent would not.
func TestSubHint_NeutralizesBothHalves(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ parent, suffix, want string }{
		{"Combo", "Alt", "combo_alt"},
		{"X-Report", "item", "x_report_item"},
		{"widget", "0", "widget_0"},
		{"widget", "***", "widget_empty"},
	} {
		assert.Equal(t, tc.want, compilerkit.SubHint(tc.parent, tc.suffix), "%q + %q", tc.parent, tc.suffix)
	}
}

// TestSubHint_IsItselfANeutralHint is the composition property the callers rely
// on: a composed hint is fed back in as the parent of the next one, so joining
// two neutral halves has to produce something the grammar leaves alone. A join
// that introduced a boundary — a doubled or trailing separator, a letter run
// against a digit — would compound one level down.
func TestSubHint_IsItselfANeutralHint(t *testing.T) {
	t.Parallel()
	nested := compilerkit.SubHint(compilerkit.SubHint("Combo_A", "2"), "item")
	assert.Equal(t, "combo_a_2_item", nested)
	assert.Equal(t, nested, ir.CanonicalWords(nested), "the grammar leaves a composed hint alone")
}

// TestSubHints_IsAFoldOfSubHint pins SubHints to the SubHint chain it
// shortens, over parents and suffixes that neutralize to nothing, carry case,
// digits and separators, and are already composed, and to the parent alone
// for an empty chain.
func TestSubHints_IsAFoldOfSubHint(t *testing.T) {
	t.Parallel()
	parts := []string{"", "***", "Combo_A", "userID", "2", "item", "x-ext", "empty_item", "HTTPServer2Go"}
	for _, parent := range parts {
		assert.Equal(t, parent, compilerkit.SubHints(parent), "an empty chain leaves the parent as it is")
		for _, a := range parts {
			for _, b := range parts {
				assert.Equal(t, compilerkit.SubHint(compilerkit.SubHint(parent, a), b), compilerkit.SubHints(parent, a, b),
					"%q, %q, %q", parent, a, b)
			}
		}
	}
}

// FuzzSubHints_IsAFoldOfSubHint holds SubHints to the SubHint chain on any
// three parts.
func FuzzSubHints_IsAFoldOfSubHint(f *testing.F) {
	f.Add("Combo_A", "2", "item")
	f.Add("", "***", "éA")
	f.Fuzz(func(t *testing.T, parent, a, b string) {
		want := compilerkit.SubHint(compilerkit.SubHint(compilerkit.SubHint(parent, a), b), a)
		if got := compilerkit.SubHints(parent, a, b, a); got != want {
			t.Fatalf("SubHints(%q, %q, %q, %q) = %q, the chain %q", parent, a, b, a, got, want)
		}
	})
}
