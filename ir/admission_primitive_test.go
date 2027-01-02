// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

func numberValue(text string) ir.Value {
	return ir.Value{Kind: ir.ValueNumber, Number: ir.DecimalLiteral(text)}
}
func textValue(text string) ir.Value { return ir.Value{Kind: ir.ValueString, String: text} }

// TestCheckPrimitiveValue_JudgesEachKindExactly pins the boundary of every
// primitive's judge, the one primitive admission check every reader asks: the
// last value in and the first value out, the near misses of each grammar, and
// unknown for a kind it holds no judge of.
func TestCheckPrimitiveValue_JudgesEachKindExactly(t *testing.T) {
	t.Parallel()
	digits35 := "12345678901234567890123456789012345"
	for _, tc := range []struct {
		name string
		kind ir.PrimitiveKind
		v    ir.Value
		want ir.MatchResult
	}{
		{"int8 min", ir.PrimitiveInt8, numberValue("-128"), ir.MatchValid},
		{"int8 max", ir.PrimitiveInt8, numberValue("127"), ir.MatchValid},
		{"int8 above", ir.PrimitiveInt8, numberValue("128"), ir.MatchInvalid},
		{"int8 below", ir.PrimitiveInt8, numberValue("-129"), ir.MatchInvalid},
		{"int8 fraction", ir.PrimitiveInt8, numberValue("1.5"), ir.MatchInvalid},
		{"int8 integral fraction", ir.PrimitiveInt8, numberValue("5.0"), ir.MatchValid},
		{"int16 max", ir.PrimitiveInt16, numberValue("32767"), ir.MatchValid},
		{"int16 above", ir.PrimitiveInt16, numberValue("32768"), ir.MatchInvalid},
		{"int32 max", ir.PrimitiveInt32, numberValue("2147483647"), ir.MatchValid},
		{"int32 above", ir.PrimitiveInt32, numberValue("2147483648"), ir.MatchInvalid},
		{"int32 below", ir.PrimitiveInt32, numberValue("-2147483649"), ir.MatchInvalid},
		{"int64 max", ir.PrimitiveInt64, numberValue("9223372036854775807"), ir.MatchValid},
		{"int64 above", ir.PrimitiveInt64, numberValue("9223372036854775808"), ir.MatchInvalid},
		{"int64 huge exponent", ir.PrimitiveInt64, numberValue("1e1000001"), ir.MatchInvalid},
		{"int64 tiny exponent", ir.PrimitiveInt64, numberValue("1e-1000001"), ir.MatchInvalid},
		{"uint8 max", ir.PrimitiveUint8, numberValue("255"), ir.MatchValid},
		{"uint8 above", ir.PrimitiveUint8, numberValue("256"), ir.MatchInvalid},
		{"uint8 negative", ir.PrimitiveUint8, numberValue("-1"), ir.MatchInvalid},
		{"uint16 max", ir.PrimitiveUint16, numberValue("65535"), ir.MatchValid},
		{"uint16 above", ir.PrimitiveUint16, numberValue("65536"), ir.MatchInvalid},
		{"uint32 max", ir.PrimitiveUint32, numberValue("4294967295"), ir.MatchValid},
		{"uint32 above", ir.PrimitiveUint32, numberValue("4294967296"), ir.MatchInvalid},
		{"uint64 max", ir.PrimitiveUint64, numberValue("18446744073709551615"), ir.MatchValid},
		{"uint64 above", ir.PrimitiveUint64, numberValue("18446744073709551616"), ir.MatchInvalid},
		{"integer huge", ir.PrimitiveInteger, numberValue("1e1000001"), ir.MatchValid},
		{"integer fraction", ir.PrimitiveInteger, numberValue("0.5"), ir.MatchInvalid},
		{"integer zero", ir.PrimitiveInteger, numberValue("0.0"), ir.MatchValid},
		{"integer string", ir.PrimitiveInteger, textValue("1"), ir.MatchInvalid},
		{"number fraction", ir.PrimitiveNumber, numberValue("1.5"), ir.MatchValid},
		{"number bool", ir.PrimitiveNumber, ir.Value{Kind: ir.ValueBool}, ir.MatchInvalid},
		{"float any number", ir.PrimitiveFloat, numberValue("1e1000001"), ir.MatchValid},
		{"decimal any number", ir.PrimitiveDecimal, numberValue("1e1000001"), ir.MatchValid},
		{"float32 in range", ir.PrimitiveFloat32, numberValue("3.4e38"), ir.MatchValid},
		{"float32 out of range", ir.PrimitiveFloat32, numberValue("3.5e38"), ir.MatchInvalid},
		{"float32 negative out of range", ir.PrimitiveFloat32, numberValue("-3.5e38"), ir.MatchInvalid},
		{"float32 rounds to max", ir.PrimitiveFloat32, numberValue("3.40282356e38"), ir.MatchValid},
		{"float32 huge exponent", ir.PrimitiveFloat32, numberValue("1e1000001"), ir.MatchInvalid},
		{"float32 string", ir.PrimitiveFloat32, textValue("1"), ir.MatchInvalid},
		{"float64 in range", ir.PrimitiveFloat64, numberValue("1.7e308"), ir.MatchValid},
		{"float64 out of range", ir.PrimitiveFloat64, numberValue("1.8e308"), ir.MatchInvalid},
		{"decimal128 34 digits", ir.PrimitiveDecimal128, numberValue(digits35[:34]), ir.MatchValid},
		{"decimal128 35 digits", ir.PrimitiveDecimal128, numberValue(digits35), ir.MatchInvalid},
		{"decimal128 zero", ir.PrimitiveDecimal128, numberValue("0"), ir.MatchValid},
		{"decimal128 top exponent", ir.PrimitiveDecimal128, numberValue("1e6144"), ir.MatchValid},
		{"decimal128 above exponent", ir.PrimitiveDecimal128, numberValue("1e6145"), ir.MatchInvalid},
		{"decimal128 lowest exponent", ir.PrimitiveDecimal128, numberValue("1e-6176"), ir.MatchValid},
		{"decimal128 below exponent", ir.PrimitiveDecimal128, numberValue("1e-6177"), ir.MatchInvalid},
		{"decimal128 string", ir.PrimitiveDecimal128, textValue("1"), ir.MatchInvalid},
		{"decimal128 34 digits ending at the lowest exponent", ir.PrimitiveDecimal128,
			numberValue("1.234567890123456789012345678901234e-6143"), ir.MatchValid},
		{"decimal128 34 digits ending one below it", ir.PrimitiveDecimal128,
			numberValue("1.234567890123456789012345678901234e-6144"), ir.MatchInvalid},
		{"float32 last in", ir.PrimitiveFloat32, numberValue("340282356779733661637539395458142568447"), ir.MatchValid},
		{"float32 first out", ir.PrimitiveFloat32, numberValue("340282356779733661637539395458142568448"), ir.MatchInvalid},
		{"float32 negative last in", ir.PrimitiveFloat32, numberValue("-340282356779733661637539395458142568447"), ir.MatchValid},
		{"float32 negative first out", ir.PrimitiveFloat32, numberValue("-340282356779733661637539395458142568448"), ir.MatchInvalid},
		{"float64 last in", ir.PrimitiveFloat64, numberValue("179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497791"), ir.MatchValid},
		{"float64 first out", ir.PrimitiveFloat64, numberValue("179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497792"), ir.MatchInvalid},
		{"float64 negative last in", ir.PrimitiveFloat64, numberValue("-179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497791"), ir.MatchValid},
		{"float64 negative first out", ir.PrimitiveFloat64, numberValue("-179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497792"), ir.MatchInvalid},
		{"float64 zero", ir.PrimitiveFloat64, numberValue("0"), ir.MatchValid},
		{"url space", ir.PrimitiveURL, textValue("mailto:a b"), ir.MatchInvalid},
		{"url space in path", ir.PrimitiveURL, textValue("http://x/a b"), ir.MatchInvalid},
		{"url braces", ir.PrimitiveURL, textValue("bytes:{}"), ir.MatchInvalid},
		{"url non ascii", ir.PrimitiveURL, textValue("http://x/é"), ir.MatchInvalid},
		{"url control byte", ir.PrimitiveURL, textValue("http://x/a\x01"), ir.MatchInvalid},
		{"url backslash", ir.PrimitiveURL, textValue("http://x/a\\b"), ir.MatchInvalid},
		{"url percent octet", ir.PrimitiveURL, textValue("http://x/a%20b"), ir.MatchValid},
		{"url bad percent octet", ir.PrimitiveURL, textValue("http://x/a%2"), ir.MatchInvalid},
		{"url bad percent digit", ir.PrimitiveURL, textValue("http://x/a%2g"), ir.MatchInvalid},
		{"url delimiters", ir.PrimitiveURL, textValue("a+b-c.d://u@[::1]:1/p?q=1&r=!$'()*,;~_#f"), ir.MatchValid},
		{"url second fragment delimiter", ir.PrimitiveURL, textValue("http://x/#a#b"), ir.MatchInvalid},
		{"url bracket in path", ir.PrimitiveURL, textValue("http://x/a[b"), ir.MatchInvalid},
		{"url bracket without authority", ir.PrimitiveURL, textValue("bytes:a]"), ir.MatchInvalid},
		{"url ip literal host", ir.PrimitiveURL, textValue("http://[::1]/"), ir.MatchValid},
		{"url bracket ends a reg-name host", ir.PrimitiveURL, textValue("http://x]/"), ir.MatchInvalid},
		{"url bracket ends a host before the port", ir.PrimitiveURL, textValue("http://x]:80/"), ir.MatchInvalid},
		{"url bracket ends a userinfo host", ir.PrimitiveURL, textValue("http://u@x]/"), ir.MatchInvalid},
		{"url bracket inside a reg-name host", ir.PrimitiveURL, textValue("http://a]b/"), ir.MatchInvalid},
		{"url second @ in the authority", ir.PrimitiveURL, textValue("http://a@b@x/"), ir.MatchInvalid},
		{"url second @ before an IP-literal", ir.PrimitiveURL, textValue("http://a@b@[::1]/"), ir.MatchInvalid},
		{"url @ after the authority is a path or query byte", ir.PrimitiveURL, textValue("http://u@x/a@b?c@d"), ir.MatchValid},
		{"url @ in a path with no authority", ir.PrimitiveURL, textValue("mailto:a@b@c"), ir.MatchValid},
		{"url @ in a query right after the host", ir.PrimitiveURL, textValue("http://u@x?a@b"), ir.MatchValid},
		{"url @ in a fragment right after the host", ir.PrimitiveURL, textValue("http://u@x#a@b"), ir.MatchValid},
		{"url two closing brackets", ir.PrimitiveURL, textValue("http://[::1]]/"), ir.MatchInvalid},
		{"url text after the literal", ir.PrimitiveURL, textValue("http://[::1]a/"), ir.MatchInvalid},
		{"url opening bracket ends a host", ir.PrimitiveURL, textValue("http://x[/"), ir.MatchInvalid},
		{"url opening bracket in the userinfo", ir.PrimitiveURL, textValue("http://u[@x/"), ir.MatchInvalid},
		{"url ipvfuture host is refused as url.Parse refuses it", ir.PrimitiveURL, textValue("http://[v1.x]/"), ir.MatchInvalid},
		{"url ip literal with a port, path, query and fragment", ir.PrimitiveURL, textValue("http://[::1]:80/a?b#c"), ir.MatchValid},
		{"url ip literal with userinfo", ir.PrimitiveURL, textValue("http://u@[::1]/"), ir.MatchValid},
		{"url ip literal without a path", ir.PrimitiveURL, textValue("bytes://[::1]"), ir.MatchValid},
		{"url ip literal with a zone", ir.PrimitiveURL, textValue("http://[fe80::1%25en0]/"), ir.MatchValid},
		{"url query then fragment", ir.PrimitiveURL, textValue("http://x?a#b"), ir.MatchValid},
		{"url empty", ir.PrimitiveURL, textValue(""), ir.MatchInvalid},
		{"url no colon", ir.PrimitiveURL, textValue("abc"), ir.MatchInvalid},
		{"url scheme only", ir.PrimitiveURL, textValue("a:"), ir.MatchValid},
		{"url bad scheme byte", ir.PrimitiveURL, textValue("a_b:c"), ir.MatchInvalid},
		{"time comma fraction", ir.PrimitiveTime, textValue("23:59:59,5"), ir.MatchInvalid},
		{"time dot fraction", ir.PrimitiveTime, textValue("23:59:59.5"), ir.MatchValid},
		{"time empty fraction", ir.PrimitiveTime, textValue("23:59:59."), ir.MatchInvalid},
		{"time with a Z offset", ir.PrimitiveTime, textValue("23:59:59Z"), ir.MatchInvalid},
		{"time with a numeric offset", ir.PrimitiveTime, textValue("23:59:59.5+01:00"), ir.MatchInvalid},
		{"time short", ir.PrimitiveTime, textValue("23:59"), ir.MatchInvalid},
		{"time bad separator", ir.PrimitiveTime, textValue("23-59:59"), ir.MatchInvalid},
		{"time bad digit", ir.PrimitiveTime, textValue("2a:59:59"), ir.MatchInvalid},
		{"time hour 24", ir.PrimitiveTime, textValue("24:00:00"), ir.MatchInvalid},
		{"time minute 60", ir.PrimitiveTime, textValue("23:60:00"), ir.MatchInvalid},
		{"time leap second at any minute", ir.PrimitiveTime, textValue("12:34:60"), ir.MatchValid},
		{"time second 61", ir.PrimitiveTime, textValue("23:59:61"), ir.MatchInvalid},
		{"time number", ir.PrimitiveTime, numberValue("1"), ir.MatchInvalid},
		{"datetime", ir.PrimitiveDatetime, textValue("2024-02-29T23:59:59"), ir.MatchValid},
		{"datetime dot fraction", ir.PrimitiveDatetime, textValue("2024-02-29T23:59:59.5"), ir.MatchValid},
		{"datetime lower case t", ir.PrimitiveDatetime, textValue("2024-02-29t23:59:59"), ir.MatchValid},
		{"datetime with a Z offset", ir.PrimitiveDatetime, textValue("2024-02-29T23:59:59Z"), ir.MatchInvalid},
		{"datetime with a numeric offset", ir.PrimitiveDatetime, textValue("2024-02-29T23:59:59+01:00"), ir.MatchInvalid},
		{"datetime space separator", ir.PrimitiveDatetime, textValue("2024-01-01 00:00:00"), ir.MatchInvalid},
		{"datetime short", ir.PrimitiveDatetime, textValue("2024-01-01"), ir.MatchInvalid},
		{"datetime bad calendar", ir.PrimitiveDatetime, textValue("2023-02-29T00:00:00"), ir.MatchInvalid},
		{"datetime hour 24", ir.PrimitiveDatetime, textValue("2024-01-01T24:00:00"), ir.MatchInvalid},
		{"datetime leap second at any minute", ir.PrimitiveDatetime, textValue("2024-01-01T05:29:60"), ir.MatchValid},
		{"datetime second 61", ir.PrimitiveDatetime, textValue("2016-12-31T23:59:61"), ir.MatchInvalid},
		{"datetime number", ir.PrimitiveDatetime, numberValue("1"), ir.MatchInvalid},
		{"datetime offset max", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59-23:59"), ir.MatchValid},
		{"datetime offset bad digit", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59+0a:00"), ir.MatchInvalid},
		{"datetime offset bad sign", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59*05:00"), ir.MatchInvalid},
		{"datetime offset no colon", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59+0500"), ir.MatchInvalid},
		{"datetime offset empty fraction", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59.Z"), ir.MatchInvalid},
		{"datetime offset leap second behind utc", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T15:59:60-08:00"), ir.MatchValid},
		{"datetime offset leap second wrong minute", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T23:58:60Z"), ir.MatchInvalid},
		{"datetime offset second 61", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T23:59:61Z"), ir.MatchInvalid},
		{"datetime offset leap second", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T23:59:60Z"), ir.MatchValid},
		{"datetime offset leap second wrong hour", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T22:59:60Z"), ir.MatchInvalid},
		{"datetime offset comma fraction", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T00:00:00,5Z"), ir.MatchInvalid},
		{"datetime offset dot fraction", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T00:00:00.5Z"), ir.MatchValid},
		{"datetime offset hour 24 offset", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T00:00:00+24:00"), ir.MatchInvalid},
		{"datetime offset minute 60 offset", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T00:00:00+05:60"), ir.MatchInvalid},
		{"datetime offset lower case", ir.PrimitiveDatetimeOffset, textValue("2024-01-01t00:00:00z"), ir.MatchValid},
		{"datetime offset lower case t", ir.PrimitiveDatetimeOffset, textValue("2024-01-01t00:00:00Z"), ir.MatchValid},
		{"datetime offset space separator", ir.PrimitiveDatetimeOffset, textValue("2024-01-01 00:00:00Z"), ir.MatchInvalid},
		{"datetime offset short", ir.PrimitiveDatetimeOffset, textValue("2024-01-01"), ir.MatchInvalid},
		{"datetime offset bad calendar", ir.PrimitiveDatetimeOffset, textValue("2024-02-30T00:00:00Z"), ir.MatchInvalid},
		{"bool", ir.PrimitiveBool, ir.Value{Kind: ir.ValueBool, Bool: true}, ir.MatchValid},
		{"bool number", ir.PrimitiveBool, numberValue("1"), ir.MatchInvalid},
		{"string", ir.PrimitiveString, textValue("x"), ir.MatchValid},
		{"string symbol", ir.PrimitiveString, ir.Value{Kind: ir.ValueSymbol, String: "x"}, ir.MatchInvalid},
		{"date", ir.PrimitiveDate, textValue("2024-02-29"), ir.MatchValid},
		{"date invalid calendar", ir.PrimitiveDate, textValue("2023-02-29"), ir.MatchInvalid},
		{"date short", ir.PrimitiveDate, textValue("2024-2-9"), ir.MatchInvalid},
		{"time", ir.PrimitiveTime, textValue("23:59:59"), ir.MatchValid},
		{"datetime offset", ir.PrimitiveDatetimeOffset, textValue("2024-02-29T23:59:59Z"), ir.MatchValid},
		{"datetime offset none", ir.PrimitiveDatetimeOffset, textValue("2024-02-29T23:59:59"), ir.MatchInvalid},
		{"datetime offset hour", ir.PrimitiveDatetimeOffset, textValue("2024-02-29T24:00:00Z"), ir.MatchInvalid},
		{"uuid", ir.PrimitiveUUID, textValue("123e4567-e89b-12d3-a456-426614174000"), ir.MatchValid},
		{"uuid upper", ir.PrimitiveUUID, textValue("123E4567-E89B-12D3-A456-426614174000"), ir.MatchValid},
		{"uuid short", ir.PrimitiveUUID, textValue("123e4567-e89b-12d3-a456-42661417400"), ir.MatchInvalid},
		{"uuid no dash", ir.PrimitiveUUID, textValue("123e4567xe89b-12d3-a456-426614174000"), ir.MatchInvalid},
		{"uuid non hex", ir.PrimitiveUUID, textValue("123e4567-e89b-12d3-a456-42661417400g"), ir.MatchInvalid},
		{"uuid word", ir.PrimitiveUUID, textValue("hello"), ir.MatchInvalid},
		{"url", ir.PrimitiveURL, textValue("https://example.com/a?b=c"), ir.MatchValid},
		{"url mailto", ir.PrimitiveURL, textValue("mailto:a@example.com"), ir.MatchValid},
		{"url relative", ir.PrimitiveURL, textValue("/a/b"), ir.MatchInvalid},
		{"url bad", ir.PrimitiveURL, textValue("1http://x"), ir.MatchInvalid},
		{"url number", ir.PrimitiveURL, numberValue("1"), ir.MatchInvalid},
		{"duration", ir.PrimitiveDuration, textValue("P1Y2M3DT4H5M6S"), ir.MatchValid},
		{"duration weeks", ir.PrimitiveDuration, textValue("P2W"), ir.MatchValid},
		{"duration time only", ir.PrimitiveDuration, textValue("PT5M"), ir.MatchValid},
		{"duration skipped designator", ir.PrimitiveDuration, textValue("P1Y3D"), ir.MatchInvalid},
		{"duration date from months", ir.PrimitiveDuration, textValue("P2M3D"), ir.MatchValid},
		{"duration out of order", ir.PrimitiveDuration, textValue("P3D2M"), ir.MatchInvalid},
		{"duration empty", ir.PrimitiveDuration, textValue("P"), ir.MatchInvalid},
		{"duration empty time", ir.PrimitiveDuration, textValue("P1DT"), ir.MatchInvalid},
		{"duration bare T", ir.PrimitiveDuration, textValue("PT"), ir.MatchInvalid},
		{"duration no prefix", ir.PrimitiveDuration, textValue("1D"), ir.MatchInvalid},
		{"duration weeks mixed", ir.PrimitiveDuration, textValue("P1W2D"), ir.MatchInvalid},
		{"duration no digits", ir.PrimitiveDuration, textValue("PD"), ir.MatchInvalid},
		{"duration trailing digits", ir.PrimitiveDuration, textValue("P1"), ir.MatchInvalid},
		{"duration repeated", ir.PrimitiveDuration, textValue("P1D1D"), ir.MatchInvalid},
		{"duration unknown", ir.PrimitiveDuration, textValue("P1X"), ir.MatchInvalid},
		{"duration date after time", ir.PrimitiveDuration, textValue("PT1H1D"), ir.MatchInvalid},
		{"date number", ir.PrimitiveDate, numberValue("1"), ir.MatchInvalid},
		{"bytes, which no judge reads", ir.PrimitiveBytes, ir.Value{Kind: ir.ValueBytes, Bytes: []byte("x")}, ir.MatchUnknown},
		{"any", ir.PrimitiveAny, ir.Value{Kind: ir.ValueObject}, ir.MatchValid},
		{"list against integer", ir.PrimitiveInteger, ir.Value{Kind: ir.ValueList, List: []ir.Value{numberValue("1")}}, ir.MatchInvalid},
		{"a kind ir does not declare", ir.PrimitiveKind("nope"), textValue("x"), ir.MatchUnknown},
	} {
		assert.Equal(t, tc.want, ir.CheckPrimitiveValue(tc.kind, tc.v), "%s: %s of %v", tc.name, tc.kind, tc.v)
	}
}

// TestCheckPrimitiveValue_ReadsAHugeExponentWithoutMaterializingIt pins that a
// literal no machine type holds is refused promptly rather than built.
func TestCheckPrimitiveValue_ReadsAHugeExponentWithoutMaterializingIt(t *testing.T) {
	t.Parallel()
	start := time.Now()
	for _, primitiveKind := range []ir.PrimitiveKind{ir.PrimitiveInt64, ir.PrimitiveUint64, ir.PrimitiveFloat32, ir.PrimitiveFloat64, ir.PrimitiveDecimal128} {
		assert.Equal(t, ir.MatchInvalid, ir.CheckPrimitiveValue(primitiveKind, numberValue("1e1000001")), "%s", primitiveKind)
		assert.Equal(t, ir.MatchInvalid, ir.CheckPrimitiveValue(primitiveKind, numberValue("1e99999999999999999999")), "%s", primitiveKind)
	}
	assert.Less(t, time.Since(start), 5*time.Second)
}

// TestCheckPrimitiveValue_AnIEEEKindAdmitsTheInfinitiesAndNaN pins the values the
// IEEE 754 kinds alone hold (docs/ir/primitives.md#containment): each binary
// float and decimal128 admits both infinities and NaN, and every other numeric
// kind, and a string, refuses them, as no decimal holds one.
func TestCheckPrimitiveValue_AnIEEEKindAdmitsTheInfinitiesAndNaN(t *testing.T) {
	t.Parallel()
	ieee := []ir.PrimitiveKind{ir.PrimitiveFloat32, ir.PrimitiveFloat64, ir.PrimitiveFloat, ir.PrimitiveDecimal128}
	others := []ir.PrimitiveKind{ir.PrimitiveNumber, ir.PrimitiveDecimal, ir.PrimitiveInteger, ir.PrimitiveInt32, ir.PrimitiveUint64, ir.PrimitiveString}
	for _, valueKind := range []ir.ValueKind{ir.ValueInfinity, ir.ValueNegativeInfinity, ir.ValueNaN} {
		for _, primitiveKind := range ieee {
			assert.Equal(t, ir.MatchValid, ir.CheckPrimitiveValue(primitiveKind, ir.Value{Kind: valueKind}), "%s of %s", primitiveKind, valueKind)
		}
		for _, primitiveKind := range others {
			assert.Equal(t, ir.MatchInvalid, ir.CheckPrimitiveValue(primitiveKind, ir.Value{Kind: valueKind}), "%s of %s", primitiveKind, valueKind)
		}
	}
}

// TestValueChecker_HoldsTheInfinitiesAndNaNToTheBoundsOfAFloat pins
// the reader over a float64 that an alias chain bounds and over one a position
// bounds: each judges an infinity and NaN by the numeric keywords
// (CheckConstraints), and a maximum the chain states no one value of leaves
// what would be a valid answer unknown, an infinity being a value it binds.
func TestValueChecker_HoldsTheInfinitiesAndNaNToTheBoundsOfAFloat(t *testing.T) {
	t.Parallel()
	float64Ref := primitiveRef(ir.PrimitiveFloat64)
	reader := readerOver(admissionTypes(
		&ir.Primitive{ID: float64Ref.Target, PrimitiveKind: ir.PrimitiveFloat64},
		aliasOf("type/positive", float64Ref, &ir.Constraints{Min: new(ir.DecimalLiteral("0"))}),
		aliasOf("type/near", refTo("type/far"), &ir.Constraints{Max: new(ir.DecimalLiteral("5"))}),
		aliasOf("type/far", float64Ref, &ir.Constraints{Max: new(ir.DecimalLiteral("1p4"))}),
	), nil)
	infinity, negativeInfinity, nan := ir.Value{Kind: ir.ValueInfinity}, ir.Value{Kind: ir.ValueNegativeInfinity}, ir.Value{Kind: ir.ValueNaN}
	atMost := &ir.Constraints{Max: new(ir.DecimalLiteral("4"))}

	assert.Equal(t, ir.MatchValid, admitsOf(reader, refTo("type/positive"), infinity), "above the chain's minimum")
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/positive"), negativeInfinity), "below it")
	assert.Equal(t, ir.MatchInvalid, admitsOf(reader, refTo("type/positive"), nan), "NaN against it")
	assert.Equal(t, ir.MatchInvalid, admitsAt(reader, float64Ref, atMost, infinity), "past the position's maximum")
	assert.Equal(t, ir.MatchValid, admitsAt(reader, float64Ref, atMost, negativeInfinity), "within it")
	assert.Equal(t, ir.MatchInvalid, admitsAt(reader, float64Ref, atMost, nan), "NaN against it")
	assert.Equal(t, ir.MatchUnknown, admitsOf(reader, refTo("type/near"), negativeInfinity), "beside a maximum no one value states")
}
