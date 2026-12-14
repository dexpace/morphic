// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass_test

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

const memberBoundsCode = "pass/enum-member-outside-bounds"

// boundedEnum is valueDoc holding the enum type/x of valueType listing values,
// held to constraints.
func boundedEnum(valueType ir.PrimitiveKind, constraints *ir.Constraints, values ...ir.Value) *ir.Document {
	doc := valueDoc()
	enum := &ir.Enum{ID: "type/x", ValueType: valueType, Closed: true, Constraints: constraints, Provenance: provAt("type/x")}
	for i, value := range values {
		enum.Members = append(enum.Members, ir.EnumMember{ID: ir.EnumMemberID("enum-member/x/" + strconv.Itoa(i)), Value: value})
	}
	doc.Types["type/x"] = enum
	return doc
}

// TestValidate_AMemberItsEnumsBoundsRefuseIsNamed holds
// pass/enum-member-outside-bounds to one warning per enum, at the enum, naming
// each member its own bounds refuse with each refusing bound and written limit
// formatted as an English series and an actionable next step. A member only an
// unsupported pattern may refuse is not named, and an enum every member of
// which its bounds refuse, or none, draws nothing.
func TestValidate_AMemberItsEnumsBoundsRefuseIsNamed(t *testing.T) {
	t.Parallel()
	const suffix = "; drop the refused members or widen the enum bounds"
	maxThree := &ir.Constraints{MaxLength: new(int64(3))}
	bytesOf := func(text string) ir.Value { return ir.Value{Kind: ir.ValueBytes, Bytes: []byte(text)} }
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		// message is the refusing-members clause of the one finding, "" for none.
		message string
	}{
		{"one member past a length", boundedEnum(ir.PrimitiveString, maxThree, *text("a"), *text("abcd")),
			`"abcd" by its maxLength of 3`},
		{"every member past a length", boundedEnum(ir.PrimitiveString, maxThree, *text("abcd"), *text("abcde")), ""},
		{"no member past a length", boundedEnum(ir.PrimitiveString, maxThree, *text("a"), *text("abc")), ""},
		{"no bounds", boundedEnum(ir.PrimitiveString, nil, *text("a"), *text("abcd")), ""},
		{"a member only an unsupported pattern may refuse", boundedEnum(ir.PrimitiveString, &ir.Constraints{Pattern: "^(?!b)"}, *text("a"), *text("b")), ""},
		{"a member refused by a supported pattern", boundedEnum(ir.PrimitiveString, &ir.Constraints{Pattern: "^a"}, *text("ab"), *text("bb")),
			`"bb" by its pattern of "^a"`},
		{"a length beside an unsupported pattern", boundedEnum(ir.PrimitiveString, &ir.Constraints{Pattern: "^(?!b)", MaxLength: new(int64(3))},
			*text("a"), *text("abcd")), `"abcd" by its maxLength of 3`},
		{"a member under a minimum length", boundedEnum(ir.PrimitiveString, &ir.Constraints{MinLength: new(int64(2))},
			*text("a"), *text("ab"), *text("b")), `"a" by its minLength of 2; "b" by its minLength of 2`},
		{"numbers past each numeric bound", boundedEnum(ir.PrimitiveInteger, withMultiple(numeric("1", "0", "100", "101"), "2"),
			*number("2"), *number("200"), *number("7"), *number("-2")),
			"200 by its max of 100 and exclusiveMax of 101; 7 by its multipleOf of 2; -2 by its min of 1 and exclusiveMin of 0"},
		{"a number past three bounds uses English series punctuation", boundedEnum(ir.PrimitiveInteger, withMultiple(numeric("10", "10", "", ""), "5"),
			*number("15"), *number("7")),
			"7 by its min of 10, exclusiveMin of 10 and multipleOf of 5"},
		{"bytes past a length", boundedEnum(ir.PrimitiveBytes, maxThree, bytesOf("ab"), bytesOf("abcd")),
			`bytes:YWJjZA by its maxLength of 3`},
		{"more than five refused members are summarized", boundedEnum(ir.PrimitiveString, maxThree,
			*text("ok"), *text("aaaa"), *text("bbbb"), *text("cccc"), *text("dddd"), *text("eeee"), *text("ffff"), *text("gggg")),
			`"aaaa" by its maxLength of 3; "bbbb" by its maxLength of 3; "cccc" by its maxLength of 3; "dddd" by its maxLength of 3; "eeee" by its maxLength of 3; and 2 more`},
		{"open enum whose every listed member is refused still warns", func() *ir.Document {
			doc := boundedEnum(ir.PrimitiveString, maxThree, *text("abcd"), *text("abcde"))
			doc.Types["type/x"].(*ir.Enum).Closed = false
			return doc
		}(), `"abcd" by its maxLength of 3; "abcde" by its maxLength of 3`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := found(t, tc.doc, memberBoundsCode)
			if tc.message == "" {
				assert.Empty(t, got)
				return
			}
			assert.Empty(t, cmp.Diff([]finding{{"type/x", "enum lists members its own bounds refuse, so no instance is one of them: " + tc.message + suffix}},
				got, cmp.AllowUnexported(finding{})), "member-bounds finding (-want +got)")
		})
	}
}

// TestValidate_AnEnumEveryMemberOfWhichItsBoundsRefuseDrawsNoMemberFinding
// holds the one-finding rule beside the bounds check: an enum whose bounds
// cross draws pass/bounds-admit-no-value alone, open or closed, the bounds
// being the cause, whether they refuse every member or, a symbol member being
// text no length is read of, some of them.
func TestValidate_AnEnumEveryMemberOfWhichItsBoundsRefuseDrawsNoMemberFinding(t *testing.T) {
	t.Parallel()
	symbol := ir.Value{Kind: ir.ValueSymbol, String: "a"}
	for _, members := range [][]ir.Value{{*text("a"), *text("bb")}, {*text("a"), symbol}} {
		for _, closed := range []bool{false, true} {
			doc := boundedEnum(ir.PrimitiveString, lengths(3, 1), members...)
			enum, ok := doc.Types["type/x"].(*ir.Enum)
			require.True(t, ok)
			enum.Closed = closed
			assert.Empty(t, found(t, doc, memberBoundsCode), "closed: %t, members %v", closed, members)
			assert.Len(t, found(t, doc, boundsCode), 1, "closed: %t, members %v", closed, members)
		}
	}
	unbounded := boundedEnum(ir.PrimitiveString, &ir.Constraints{MaxLength: new(int64(1))}, *text("bb"), symbol)
	assert.Empty(t, cmp.Diff([]finding{{"type/x",
		`enum lists members its own bounds refuse, so no instance is one of them: "bb" by its maxLength of 1; drop the refused members or widen the enum bounds`}},
		found(t, unbounded, memberBoundsCode), cmp.AllowUnexported(finding{})),
		"uncrossed, the symbol is admitted and the string named (-want +got)")
}

// TestMemberBounds_NameEveryBoundIrRefusesAMemberBy holds the bounds the
// finding names to what ir refuses a member by, read off ir.Constraints
// rather than listed: each count or number field, set alone to a limit that
// leaves one candidate member admitted and refuses another
// (ir.ConstraintsAdmit), draws the finding naming that field by its JSON
// member and written limit.
func TestMemberBounds_NameEveryBoundIrRefusesAMemberBy(t *testing.T) {
	t.Parallel()
	numbers := []ir.Value{*number("1"), *number("5"), *number("20")}
	texts := []ir.Value{*text("a"), *text("abcde"), *text("abcdefghijklmnopqrst")}
	named := map[string]bool{}
	constraintsType := reflect.TypeFor[ir.Constraints]()
	for field := range constraintsType.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		for _, limit := range []string{"2", "10"} {
			alone, set := settingAlone(t, field, limit)
			if !set {
				continue
			}
			for _, candidates := range [][]ir.Value{numbers, texts} {
				refused, admitted := splitByBounds(alone, candidates)
				if refused == nil || admitted == nil {
					continue
				}
				valueType := ir.PrimitiveNumber
				if candidates[0].Kind == ir.ValueString {
					valueType = ir.PrimitiveString
				}
				got := found(t, boundedEnum(valueType, alone, append([]ir.Value{*admitted}, refused...)...), memberBoundsCode)
				if assert.Len(t, got, 1, "%s %s", name, limit) {
					assert.Contains(t, got[0].message, " by its "+name+" of "+limit, "%s %s names the field and limit", name, limit)
				}
				named[name] = true
			}
		}
	}
	for _, name := range []string{"min", "exclusiveMin", "max", "exclusiveMax", "multipleOf", "minLength", "maxLength"} {
		assert.True(t, named[name], "%s refuses a candidate member", name)
	}
}

// settingAlone returns the Constraints setting field, a number or a count, to
// limit and nothing else, and false for a field of any other type.
func settingAlone(t *testing.T, field reflect.StructField, limit string) (*ir.Constraints, bool) {
	t.Helper()
	alone := &ir.Constraints{}
	target := reflect.ValueOf(alone).Elem().FieldByIndex(field.Index)
	switch field.Type {
	case reflect.TypeFor[*ir.BigVal]():
		target.Set(reflect.ValueOf(new(ir.BigVal(limit))))
	case reflect.TypeFor[*int64]():
		count, err := strconv.ParseInt(limit, 10, 64)
		require.NoError(t, err)
		target.Set(reflect.ValueOf(new(count)))
	default:
		return nil, false
	}
	return alone, true
}

// splitByBounds returns the candidates bounds refuses, and one it admits, nil
// where there is none of either.
func splitByBounds(bounds *ir.Constraints, candidates []ir.Value) ([]ir.Value, *ir.Value) {
	var refused []ir.Value
	var admitted *ir.Value
	for i := range candidates {
		// A bound ir does not read answers unknown, and lands in neither.
		admission := ir.ConstraintsAdmit(bounds, candidates[i])
		if admission == ir.AdmitsNo {
			refused = append(refused, candidates[i])
		}
		if admission == ir.AdmitsYes {
			admitted = &candidates[i]
		}
	}
	return refused, admitted
}
