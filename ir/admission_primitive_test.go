// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

func numberValue(s string) ir.Value { return ir.Value{Kind: ir.ValueNumber, Number: ir.BigVal(s)} }
func textValue(s string) ir.Value   { return ir.Value{Kind: ir.ValueString, String: s} }

// TestPrimitiveAdmits_JudgesEachKindExactly pins the boundary of every
// primitive's judge, the one primitive admission check every reader asks: the
// last value in and the first value out, the near misses of each grammar, and
// unknown for a kind it holds no judge of.
func TestPrimitiveAdmits_JudgesEachKindExactly(t *testing.T) {
	t.Parallel()
	digits35 := "12345678901234567890123456789012345"
	for _, tc := range []struct {
		name string
		kind ir.PrimitiveKind
		v    ir.Value
		want ir.Admission
	}{
		{"int8 min", ir.PrimitiveInt8, numberValue("-128"), ir.AdmitsYes},
		{"int8 max", ir.PrimitiveInt8, numberValue("127"), ir.AdmitsYes},
		{"int8 above", ir.PrimitiveInt8, numberValue("128"), ir.AdmitsNo},
		{"int8 below", ir.PrimitiveInt8, numberValue("-129"), ir.AdmitsNo},
		{"int8 fraction", ir.PrimitiveInt8, numberValue("1.5"), ir.AdmitsNo},
		{"int8 integral fraction", ir.PrimitiveInt8, numberValue("5.0"), ir.AdmitsYes},
		{"int16 max", ir.PrimitiveInt16, numberValue("32767"), ir.AdmitsYes},
		{"int16 above", ir.PrimitiveInt16, numberValue("32768"), ir.AdmitsNo},
		{"int32 max", ir.PrimitiveInt32, numberValue("2147483647"), ir.AdmitsYes},
		{"int32 above", ir.PrimitiveInt32, numberValue("2147483648"), ir.AdmitsNo},
		{"int32 below", ir.PrimitiveInt32, numberValue("-2147483649"), ir.AdmitsNo},
		{"int64 max", ir.PrimitiveInt64, numberValue("9223372036854775807"), ir.AdmitsYes},
		{"int64 above", ir.PrimitiveInt64, numberValue("9223372036854775808"), ir.AdmitsNo},
		{"int64 huge exponent", ir.PrimitiveInt64, numberValue("1e1000001"), ir.AdmitsNo},
		{"int64 tiny exponent", ir.PrimitiveInt64, numberValue("1e-1000001"), ir.AdmitsNo},
		{"uint8 max", ir.PrimitiveUint8, numberValue("255"), ir.AdmitsYes},
		{"uint8 above", ir.PrimitiveUint8, numberValue("256"), ir.AdmitsNo},
		{"uint8 negative", ir.PrimitiveUint8, numberValue("-1"), ir.AdmitsNo},
		{"uint16 max", ir.PrimitiveUint16, numberValue("65535"), ir.AdmitsYes},
		{"uint16 above", ir.PrimitiveUint16, numberValue("65536"), ir.AdmitsNo},
		{"uint32 max", ir.PrimitiveUint32, numberValue("4294967295"), ir.AdmitsYes},
		{"uint32 above", ir.PrimitiveUint32, numberValue("4294967296"), ir.AdmitsNo},
		{"uint64 max", ir.PrimitiveUint64, numberValue("18446744073709551615"), ir.AdmitsYes},
		{"uint64 above", ir.PrimitiveUint64, numberValue("18446744073709551616"), ir.AdmitsNo},
		{"integer huge", ir.PrimitiveInteger, numberValue("1e1000001"), ir.AdmitsYes},
		{"integer fraction", ir.PrimitiveInteger, numberValue("0.5"), ir.AdmitsNo},
		{"integer zero", ir.PrimitiveInteger, numberValue("0.0"), ir.AdmitsYes},
		{"integer string", ir.PrimitiveInteger, textValue("1"), ir.AdmitsNo},
		{"number fraction", ir.PrimitiveNumber, numberValue("1.5"), ir.AdmitsYes},
		{"number bool", ir.PrimitiveNumber, ir.Value{Kind: ir.ValueBool}, ir.AdmitsNo},
		{"float any number", ir.PrimitiveFloat, numberValue("1e1000001"), ir.AdmitsYes},
		{"decimal any number", ir.PrimitiveDecimal, numberValue("1e1000001"), ir.AdmitsYes},
		{"float32 in range", ir.PrimitiveFloat32, numberValue("3.4e38"), ir.AdmitsYes},
		{"float32 out of range", ir.PrimitiveFloat32, numberValue("3.5e38"), ir.AdmitsNo},
		{"float32 negative out of range", ir.PrimitiveFloat32, numberValue("-3.5e38"), ir.AdmitsNo},
		{"float32 rounds to max", ir.PrimitiveFloat32, numberValue("3.40282356e38"), ir.AdmitsYes},
		{"float32 huge exponent", ir.PrimitiveFloat32, numberValue("1e1000001"), ir.AdmitsNo},
		{"float32 string", ir.PrimitiveFloat32, textValue("1"), ir.AdmitsNo},
		{"float64 in range", ir.PrimitiveFloat64, numberValue("1.7e308"), ir.AdmitsYes},
		{"float64 out of range", ir.PrimitiveFloat64, numberValue("1.8e308"), ir.AdmitsNo},
		{"decimal128 34 digits", ir.PrimitiveDecimal128, numberValue(digits35[:34]), ir.AdmitsYes},
		{"decimal128 35 digits", ir.PrimitiveDecimal128, numberValue(digits35), ir.AdmitsNo},
		{"decimal128 zero", ir.PrimitiveDecimal128, numberValue("0"), ir.AdmitsYes},
		{"decimal128 top exponent", ir.PrimitiveDecimal128, numberValue("1e6144"), ir.AdmitsYes},
		{"decimal128 above exponent", ir.PrimitiveDecimal128, numberValue("1e6145"), ir.AdmitsNo},
		{"decimal128 lowest exponent", ir.PrimitiveDecimal128, numberValue("1e-6176"), ir.AdmitsYes},
		{"decimal128 below exponent", ir.PrimitiveDecimal128, numberValue("1e-6177"), ir.AdmitsNo},
		{"decimal128 string", ir.PrimitiveDecimal128, textValue("1"), ir.AdmitsNo},
		{"decimal128 34 digits ending at the lowest exponent", ir.PrimitiveDecimal128,
			numberValue("1.234567890123456789012345678901234e-6143"), ir.AdmitsYes},
		{"decimal128 34 digits ending one below it", ir.PrimitiveDecimal128,
			numberValue("1.234567890123456789012345678901234e-6144"), ir.AdmitsNo},
		{"float32 last in", ir.PrimitiveFloat32, numberValue("340282356779733661637539395458142568447"), ir.AdmitsYes},
		{"float32 first out", ir.PrimitiveFloat32, numberValue("340282356779733661637539395458142568448"), ir.AdmitsNo},
		{"float32 negative last in", ir.PrimitiveFloat32, numberValue("-340282356779733661637539395458142568447"), ir.AdmitsYes},
		{"float32 negative first out", ir.PrimitiveFloat32, numberValue("-340282356779733661637539395458142568448"), ir.AdmitsNo},
		{"float64 last in", ir.PrimitiveFloat64, numberValue("179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497791"), ir.AdmitsYes},
		{"float64 first out", ir.PrimitiveFloat64, numberValue("179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497792"), ir.AdmitsNo},
		{"float64 negative last in", ir.PrimitiveFloat64, numberValue("-179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497791"), ir.AdmitsYes},
		{"float64 negative first out", ir.PrimitiveFloat64, numberValue("-179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497792"), ir.AdmitsNo},
		{"float64 zero", ir.PrimitiveFloat64, numberValue("0"), ir.AdmitsYes},
		{"url space", ir.PrimitiveURL, textValue("mailto:a b"), ir.AdmitsNo},
		{"url space in path", ir.PrimitiveURL, textValue("http://x/a b"), ir.AdmitsNo},
		{"url braces", ir.PrimitiveURL, textValue("bytes:{}"), ir.AdmitsNo},
		{"url non ascii", ir.PrimitiveURL, textValue("http://x/é"), ir.AdmitsNo},
		{"url control byte", ir.PrimitiveURL, textValue("http://x/a\x01"), ir.AdmitsNo},
		{"url backslash", ir.PrimitiveURL, textValue("http://x/a\\b"), ir.AdmitsNo},
		{"url percent octet", ir.PrimitiveURL, textValue("http://x/a%20b"), ir.AdmitsYes},
		{"url bad percent octet", ir.PrimitiveURL, textValue("http://x/a%2"), ir.AdmitsNo},
		{"url bad percent digit", ir.PrimitiveURL, textValue("http://x/a%2g"), ir.AdmitsNo},
		{"url delimiters", ir.PrimitiveURL, textValue("a+b-c.d://u@[::1]:1/p?q=1&r=!$'()*,;~_#f"), ir.AdmitsYes},
		{"url second fragment delimiter", ir.PrimitiveURL, textValue("http://x/#a#b"), ir.AdmitsNo},
		{"url bracket in path", ir.PrimitiveURL, textValue("http://x/a[b"), ir.AdmitsNo},
		{"url bracket without authority", ir.PrimitiveURL, textValue("bytes:a]"), ir.AdmitsNo},
		{"url ip literal host", ir.PrimitiveURL, textValue("http://[::1]/"), ir.AdmitsYes},
		{"url bracket ends a reg-name host", ir.PrimitiveURL, textValue("http://x]/"), ir.AdmitsNo},
		{"url bracket ends a host before the port", ir.PrimitiveURL, textValue("http://x]:80/"), ir.AdmitsNo},
		{"url bracket ends a userinfo host", ir.PrimitiveURL, textValue("http://u@x]/"), ir.AdmitsNo},
		{"url bracket inside a reg-name host", ir.PrimitiveURL, textValue("http://a]b/"), ir.AdmitsNo},
		{"url second @ in the authority", ir.PrimitiveURL, textValue("http://a@b@x/"), ir.AdmitsNo},
		{"url second @ before an IP-literal", ir.PrimitiveURL, textValue("http://a@b@[::1]/"), ir.AdmitsNo},
		{"url @ after the authority is a path or query byte", ir.PrimitiveURL, textValue("http://u@x/a@b?c@d"), ir.AdmitsYes},
		{"url @ in a path with no authority", ir.PrimitiveURL, textValue("mailto:a@b@c"), ir.AdmitsYes},
		{"url @ in a query right after the host", ir.PrimitiveURL, textValue("http://u@x?a@b"), ir.AdmitsYes},
		{"url @ in a fragment right after the host", ir.PrimitiveURL, textValue("http://u@x#a@b"), ir.AdmitsYes},
		{"url two closing brackets", ir.PrimitiveURL, textValue("http://[::1]]/"), ir.AdmitsNo},
		{"url text after the literal", ir.PrimitiveURL, textValue("http://[::1]a/"), ir.AdmitsNo},
		{"url opening bracket ends a host", ir.PrimitiveURL, textValue("http://x[/"), ir.AdmitsNo},
		{"url opening bracket in the userinfo", ir.PrimitiveURL, textValue("http://u[@x/"), ir.AdmitsNo},
		{"url ipvfuture host is refused as url.Parse refuses it", ir.PrimitiveURL, textValue("http://[v1.x]/"), ir.AdmitsNo},
		{"url ip literal with a port, path, query and fragment", ir.PrimitiveURL, textValue("http://[::1]:80/a?b#c"), ir.AdmitsYes},
		{"url ip literal with userinfo", ir.PrimitiveURL, textValue("http://u@[::1]/"), ir.AdmitsYes},
		{"url ip literal without a path", ir.PrimitiveURL, textValue("bytes://[::1]"), ir.AdmitsYes},
		{"url ip literal with a zone", ir.PrimitiveURL, textValue("http://[fe80::1%25en0]/"), ir.AdmitsYes},
		{"url query then fragment", ir.PrimitiveURL, textValue("http://x?a#b"), ir.AdmitsYes},
		{"url empty", ir.PrimitiveURL, textValue(""), ir.AdmitsNo},
		{"url no colon", ir.PrimitiveURL, textValue("abc"), ir.AdmitsNo},
		{"url scheme only", ir.PrimitiveURL, textValue("a:"), ir.AdmitsYes},
		{"url bad scheme byte", ir.PrimitiveURL, textValue("a_b:c"), ir.AdmitsNo},
		{"time comma fraction", ir.PrimitiveTime, textValue("23:59:59,5"), ir.AdmitsNo},
		{"time dot fraction", ir.PrimitiveTime, textValue("23:59:59.5"), ir.AdmitsYes},
		{"time empty fraction", ir.PrimitiveTime, textValue("23:59:59."), ir.AdmitsNo},
		{"time with a Z offset", ir.PrimitiveTime, textValue("23:59:59Z"), ir.AdmitsNo},
		{"time with a numeric offset", ir.PrimitiveTime, textValue("23:59:59.5+01:00"), ir.AdmitsNo},
		{"time short", ir.PrimitiveTime, textValue("23:59"), ir.AdmitsNo},
		{"time bad separator", ir.PrimitiveTime, textValue("23-59:59"), ir.AdmitsNo},
		{"time bad digit", ir.PrimitiveTime, textValue("2a:59:59"), ir.AdmitsNo},
		{"time hour 24", ir.PrimitiveTime, textValue("24:00:00"), ir.AdmitsNo},
		{"time minute 60", ir.PrimitiveTime, textValue("23:60:00"), ir.AdmitsNo},
		{"time leap second at any minute", ir.PrimitiveTime, textValue("12:34:60"), ir.AdmitsYes},
		{"time second 61", ir.PrimitiveTime, textValue("23:59:61"), ir.AdmitsNo},
		{"time number", ir.PrimitiveTime, numberValue("1"), ir.AdmitsNo},
		{"datetime", ir.PrimitiveDatetime, textValue("2024-02-29T23:59:59"), ir.AdmitsYes},
		{"datetime dot fraction", ir.PrimitiveDatetime, textValue("2024-02-29T23:59:59.5"), ir.AdmitsYes},
		{"datetime lower case t", ir.PrimitiveDatetime, textValue("2024-02-29t23:59:59"), ir.AdmitsYes},
		{"datetime with a Z offset", ir.PrimitiveDatetime, textValue("2024-02-29T23:59:59Z"), ir.AdmitsNo},
		{"datetime with a numeric offset", ir.PrimitiveDatetime, textValue("2024-02-29T23:59:59+01:00"), ir.AdmitsNo},
		{"datetime space separator", ir.PrimitiveDatetime, textValue("2024-01-01 00:00:00"), ir.AdmitsNo},
		{"datetime short", ir.PrimitiveDatetime, textValue("2024-01-01"), ir.AdmitsNo},
		{"datetime bad calendar", ir.PrimitiveDatetime, textValue("2023-02-29T00:00:00"), ir.AdmitsNo},
		{"datetime hour 24", ir.PrimitiveDatetime, textValue("2024-01-01T24:00:00"), ir.AdmitsNo},
		{"datetime leap second at any minute", ir.PrimitiveDatetime, textValue("2024-01-01T05:29:60"), ir.AdmitsYes},
		{"datetime second 61", ir.PrimitiveDatetime, textValue("2016-12-31T23:59:61"), ir.AdmitsNo},
		{"datetime number", ir.PrimitiveDatetime, numberValue("1"), ir.AdmitsNo},
		{"datetime offset max", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59-23:59"), ir.AdmitsYes},
		{"datetime offset bad digit", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59+0a:00"), ir.AdmitsNo},
		{"datetime offset bad sign", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59*05:00"), ir.AdmitsNo},
		{"datetime offset no colon", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59+0500"), ir.AdmitsNo},
		{"datetime offset empty fraction", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59.Z"), ir.AdmitsNo},
		{"datetime offset leap second behind utc", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T15:59:60-08:00"), ir.AdmitsYes},
		{"datetime offset leap second wrong minute", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T23:58:60Z"), ir.AdmitsNo},
		{"datetime offset second 61", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T23:59:61Z"), ir.AdmitsNo},
		{"datetime offset leap second", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T23:59:60Z"), ir.AdmitsYes},
		{"datetime offset leap second wrong hour", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T22:59:60Z"), ir.AdmitsNo},
		{"datetime offset comma fraction", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T00:00:00,5Z"), ir.AdmitsNo},
		{"datetime offset dot fraction", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T00:00:00.5Z"), ir.AdmitsYes},
		{"datetime offset hour 24 offset", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T00:00:00+24:00"), ir.AdmitsNo},
		{"datetime offset minute 60 offset", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T00:00:00+05:60"), ir.AdmitsNo},
		{"datetime offset lower case", ir.PrimitiveDatetimeOffset, textValue("2024-01-01t00:00:00z"), ir.AdmitsYes},
		{"datetime offset lower case t", ir.PrimitiveDatetimeOffset, textValue("2024-01-01t00:00:00Z"), ir.AdmitsYes},
		{"datetime offset space separator", ir.PrimitiveDatetimeOffset, textValue("2024-01-01 00:00:00Z"), ir.AdmitsNo},
		{"datetime offset short", ir.PrimitiveDatetimeOffset, textValue("2024-01-01"), ir.AdmitsNo},
		{"datetime offset bad calendar", ir.PrimitiveDatetimeOffset, textValue("2024-02-30T00:00:00Z"), ir.AdmitsNo},
		{"bool", ir.PrimitiveBool, ir.Value{Kind: ir.ValueBool, Bool: true}, ir.AdmitsYes},
		{"bool number", ir.PrimitiveBool, numberValue("1"), ir.AdmitsNo},
		{"string", ir.PrimitiveString, textValue("x"), ir.AdmitsYes},
		{"string symbol", ir.PrimitiveString, ir.Value{Kind: ir.ValueSymbol, String: "x"}, ir.AdmitsNo},
		{"date", ir.PrimitiveDate, textValue("2024-02-29"), ir.AdmitsYes},
		{"date invalid calendar", ir.PrimitiveDate, textValue("2023-02-29"), ir.AdmitsNo},
		{"date short", ir.PrimitiveDate, textValue("2024-2-9"), ir.AdmitsNo},
		{"time", ir.PrimitiveTime, textValue("23:59:59"), ir.AdmitsYes},
		{"datetime offset", ir.PrimitiveDatetimeOffset, textValue("2024-02-29T23:59:59Z"), ir.AdmitsYes},
		{"datetime offset none", ir.PrimitiveDatetimeOffset, textValue("2024-02-29T23:59:59"), ir.AdmitsNo},
		{"datetime offset hour", ir.PrimitiveDatetimeOffset, textValue("2024-02-29T24:00:00Z"), ir.AdmitsNo},
		{"uuid", ir.PrimitiveUUID, textValue("123e4567-e89b-12d3-a456-426614174000"), ir.AdmitsYes},
		{"uuid upper", ir.PrimitiveUUID, textValue("123E4567-E89B-12D3-A456-426614174000"), ir.AdmitsYes},
		{"uuid short", ir.PrimitiveUUID, textValue("123e4567-e89b-12d3-a456-42661417400"), ir.AdmitsNo},
		{"uuid no dash", ir.PrimitiveUUID, textValue("123e4567xe89b-12d3-a456-426614174000"), ir.AdmitsNo},
		{"uuid non hex", ir.PrimitiveUUID, textValue("123e4567-e89b-12d3-a456-42661417400g"), ir.AdmitsNo},
		{"uuid word", ir.PrimitiveUUID, textValue("hello"), ir.AdmitsNo},
		{"url", ir.PrimitiveURL, textValue("https://example.com/a?b=c"), ir.AdmitsYes},
		{"url mailto", ir.PrimitiveURL, textValue("mailto:a@example.com"), ir.AdmitsYes},
		{"url relative", ir.PrimitiveURL, textValue("/a/b"), ir.AdmitsNo},
		{"url bad", ir.PrimitiveURL, textValue("1http://x"), ir.AdmitsNo},
		{"url number", ir.PrimitiveURL, numberValue("1"), ir.AdmitsNo},
		{"duration", ir.PrimitiveDuration, textValue("P1Y2M3DT4H5M6S"), ir.AdmitsYes},
		{"duration weeks", ir.PrimitiveDuration, textValue("P2W"), ir.AdmitsYes},
		{"duration time only", ir.PrimitiveDuration, textValue("PT5M"), ir.AdmitsYes},
		{"duration skipped designator", ir.PrimitiveDuration, textValue("P1Y3D"), ir.AdmitsNo},
		{"duration date from months", ir.PrimitiveDuration, textValue("P2M3D"), ir.AdmitsYes},
		{"duration out of order", ir.PrimitiveDuration, textValue("P3D2M"), ir.AdmitsNo},
		{"duration empty", ir.PrimitiveDuration, textValue("P"), ir.AdmitsNo},
		{"duration empty time", ir.PrimitiveDuration, textValue("P1DT"), ir.AdmitsNo},
		{"duration bare T", ir.PrimitiveDuration, textValue("PT"), ir.AdmitsNo},
		{"duration no prefix", ir.PrimitiveDuration, textValue("1D"), ir.AdmitsNo},
		{"duration weeks mixed", ir.PrimitiveDuration, textValue("P1W2D"), ir.AdmitsNo},
		{"duration no digits", ir.PrimitiveDuration, textValue("PD"), ir.AdmitsNo},
		{"duration trailing digits", ir.PrimitiveDuration, textValue("P1"), ir.AdmitsNo},
		{"duration repeated", ir.PrimitiveDuration, textValue("P1D1D"), ir.AdmitsNo},
		{"duration unknown", ir.PrimitiveDuration, textValue("P1X"), ir.AdmitsNo},
		{"duration date after time", ir.PrimitiveDuration, textValue("PT1H1D"), ir.AdmitsNo},
		{"date number", ir.PrimitiveDate, numberValue("1"), ir.AdmitsNo},
		{"bytes, which no judge reads", ir.PrimitiveBytes, ir.Value{Kind: ir.ValueBytes, Bytes: []byte("x")}, ir.AdmitsUnknown},
		{"any", ir.PrimitiveAny, ir.Value{Kind: ir.ValueObject}, ir.AdmitsYes},
		{"list against integer", ir.PrimitiveInteger, ir.Value{Kind: ir.ValueList, List: []ir.Value{numberValue("1")}}, ir.AdmitsNo},
		{"a kind ir does not declare", ir.PrimitiveKind("nope"), textValue("x"), ir.AdmitsUnknown},
	} {
		assert.Equal(t, tc.want, ir.PrimitiveAdmits(tc.kind, tc.v), "%s: %s of %v", tc.name, tc.kind, tc.v)
	}
}

// TestPrimitiveAdmits_ReadsAHugeExponentWithoutMaterializingIt pins that a
// literal no machine type holds is refused promptly rather than built.
func TestPrimitiveAdmits_ReadsAHugeExponentWithoutMaterializingIt(t *testing.T) {
	t.Parallel()
	start := time.Now()
	for _, primitiveKind := range []ir.PrimitiveKind{ir.PrimitiveInt64, ir.PrimitiveUint64, ir.PrimitiveFloat32, ir.PrimitiveFloat64, ir.PrimitiveDecimal128} {
		assert.Equal(t, ir.AdmitsNo, ir.PrimitiveAdmits(primitiveKind, numberValue("1e1000001")), "%s", primitiveKind)
		assert.Equal(t, ir.AdmitsNo, ir.PrimitiveAdmits(primitiveKind, numberValue("1e99999999999999999999")), "%s", primitiveKind)
	}
	assert.Less(t, time.Since(start), 5*time.Second)
}

// TestPrimitiveAdmits_AnIEEEKindAdmitsTheInfinitiesAndNaN pins the values the
// IEEE 754 kinds alone hold (docs/ir/primitives.md#containment): each binary
// float and decimal128 admits both infinities and NaN, and every other numeric
// kind, and a string, refuses them, as no decimal holds one.
func TestPrimitiveAdmits_AnIEEEKindAdmitsTheInfinitiesAndNaN(t *testing.T) {
	t.Parallel()
	ieee := []ir.PrimitiveKind{ir.PrimitiveFloat32, ir.PrimitiveFloat64, ir.PrimitiveFloat, ir.PrimitiveDecimal128}
	others := []ir.PrimitiveKind{ir.PrimitiveNumber, ir.PrimitiveDecimal, ir.PrimitiveInteger, ir.PrimitiveInt32, ir.PrimitiveUint64, ir.PrimitiveString}
	for _, valueKind := range []ir.ValueKind{ir.ValueInfinity, ir.ValueNegativeInfinity, ir.ValueNaN} {
		for _, primitiveKind := range ieee {
			assert.Equal(t, ir.AdmitsYes, ir.PrimitiveAdmits(primitiveKind, ir.Value{Kind: valueKind}), "%s of %s", primitiveKind, valueKind)
		}
		for _, primitiveKind := range others {
			assert.Equal(t, ir.AdmitsNo, ir.PrimitiveAdmits(primitiveKind, ir.Value{Kind: valueKind}), "%s of %s", primitiveKind, valueKind)
		}
	}
}

// TestValueAdmissionReader_AdmitsTheInfinitiesAndNaNAtAFloat pins the reader
// over a list of float64, whose elements may be infinite or NaN, against a
// list of numbers, which no decimal can be.
func TestValueAdmissionReader_AdmitsTheInfinitiesAndNaNAtAFloat(t *testing.T) {
	t.Parallel()
	float64Ref, numberRef := primitiveRef(ir.PrimitiveFloat64), primitiveRef(ir.PrimitiveNumber)
	reader := readerOver(admissionTypes(
		&ir.Primitive{ID: float64Ref.Target, PrimitiveKind: ir.PrimitiveFloat64},
		&ir.Primitive{ID: numberRef.Target, PrimitiveKind: ir.PrimitiveNumber},
		&ir.List{ID: "type/floats", ElementType: float64Ref},
		&ir.List{ID: "type/numbers", ElementType: numberRef},
	), nil)
	nonFinite := listValueOf(ir.Value{Kind: ir.ValueInfinity}, ir.Value{Kind: ir.ValueNegativeInfinity}, ir.Value{Kind: ir.ValueNaN})

	assert.Equal(t, ir.AdmitsYes, reader.Admits(refTo("type/floats"), nonFinite))
	assert.Equal(t, ir.AdmitsYes, reader.Admits(float64Ref, ir.Value{Kind: ir.ValueNaN}))
	assert.Equal(t, ir.AdmitsNo, reader.Admits(refTo("type/numbers"), nonFinite))
}

// TestValueAdmissionReader_HoldsTheInfinitiesAndNaNToTheBoundsOfAFloat pins
// the reader over a float64 that an alias chain bounds and over one a position
// bounds: each judges an infinity and NaN by the numeric keywords
// (ConstraintsAdmit), and a maximum the chain states no one value of leaves
// what would be a yes unknown, an infinity being a value it binds.
func TestValueAdmissionReader_HoldsTheInfinitiesAndNaNToTheBoundsOfAFloat(t *testing.T) {
	t.Parallel()
	float64Ref := primitiveRef(ir.PrimitiveFloat64)
	reader := readerOver(admissionTypes(
		&ir.Primitive{ID: float64Ref.Target, PrimitiveKind: ir.PrimitiveFloat64},
		aliasOf("type/positive", float64Ref, &ir.Constraints{Min: new(ir.BigVal("0"))}),
		aliasOf("type/near", refTo("type/far"), &ir.Constraints{Max: new(ir.BigVal("5"))}),
		aliasOf("type/far", float64Ref, &ir.Constraints{Max: new(ir.BigVal("1p4"))}),
	), nil)
	infinity, negativeInfinity, nan := ir.Value{Kind: ir.ValueInfinity}, ir.Value{Kind: ir.ValueNegativeInfinity}, ir.Value{Kind: ir.ValueNaN}
	atMost := &ir.Constraints{Max: new(ir.BigVal("4"))}

	assert.Equal(t, ir.AdmitsYes, reader.Admits(refTo("type/positive"), infinity), "above the chain's minimum")
	assert.Equal(t, ir.AdmitsNo, reader.Admits(refTo("type/positive"), negativeInfinity), "below it")
	assert.Equal(t, ir.AdmitsNo, reader.Admits(refTo("type/positive"), nan), "NaN against it")
	assert.Equal(t, ir.AdmitsNo, reader.AdmitsAtPosition(float64Ref, atMost, infinity), "past the position's maximum")
	assert.Equal(t, ir.AdmitsYes, reader.AdmitsAtPosition(float64Ref, atMost, negativeInfinity), "within it")
	assert.Equal(t, ir.AdmitsNo, reader.AdmitsAtPosition(float64Ref, atMost, nan), "NaN against it")
	assert.Equal(t, ir.AdmitsUnknown, reader.Admits(refTo("type/near"), negativeInfinity), "beside a maximum no one value states")
}

// TestParsesRFC3339_ReadsEachProduction pins the four RFC 3339 §5.6
// productions the IR's time primitives and a held time format read: a
// partial-time and a local date-time carry no offset, a full-time and a
// date-time carry one, and each refuses what the other spelling of its clock
// writes. A second of 60 is a leap second, admitted with an offset only where
// the time in UTC is 23:59 (§5.7).
func TestParsesRFC3339_ReadsEachProduction(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		text string
		form ir.RFC3339Form
		want bool
	}{
		{"a partial-time", "23:59:59", ir.RFC3339PartialTime, true},
		{"a partial-time with a fraction", "23:59:59.5", ir.RFC3339PartialTime, true},
		{"a partial-time with an offset", "23:59:59Z", ir.RFC3339PartialTime, false},
		{"a partial-time leap second at any minute", "12:34:60", ir.RFC3339PartialTime, true},
		{"a partial-time with a comma fraction", "23:59:59,5", ir.RFC3339PartialTime, false},
		{"a partial-time at hour 24", "24:00:00", ir.RFC3339PartialTime, false},
		{"a full-time with a Z offset", "23:59:59Z", ir.RFC3339FullTime, true},
		{"a full-time with a lower case z", "23:59:59z", ir.RFC3339FullTime, true},
		{"a full-time with the widest offset", "23:59:59-23:59", ir.RFC3339FullTime, true},
		{"a full-time with no offset", "23:59:59", ir.RFC3339FullTime, false},
		{"a full-time offset with no colon", "23:59:59+0500", ir.RFC3339FullTime, false},
		{"a full-time offset hour of 24", "23:59:59+24:00", ir.RFC3339FullTime, false},
		{"a full-time offset with a letter", "23:59:59+0a:30", ir.RFC3339FullTime, false},
		{"a full-time leap second behind UTC", "15:59:60-08:00", ir.RFC3339FullTime, true},
		{"a full-time leap second at the wrong minute", "23:58:60Z", ir.RFC3339FullTime, false},
		{"a local date-time", "2024-02-29T23:59:59", ir.RFC3339LocalDateTime, true},
		{"a local date-time with a lower case t", "2024-02-29t23:59:59", ir.RFC3339LocalDateTime, true},
		{"a local date-time with an offset", "2024-02-29T23:59:59Z", ir.RFC3339LocalDateTime, false},
		{"a local date-time off the calendar", "2023-02-29T00:00:00", ir.RFC3339LocalDateTime, false},
		{"a local date-time with a space", "2024-01-01 00:00:00", ir.RFC3339LocalDateTime, false},
		{"a date-time", "2024-01-01T00:00:00.5Z", ir.RFC3339DateTime, true},
		{"a date-time in lower case", "2024-01-01t00:00:00z", ir.RFC3339DateTime, true},
		{"a date-time with no offset", "2024-01-01T00:00:00", ir.RFC3339DateTime, false},
		{"a date-time leap second", "2016-12-31T23:59:60Z", ir.RFC3339DateTime, true},
		{"a date-time leap second at the wrong hour", "2016-12-31T22:59:60Z", ir.RFC3339DateTime, false},
		{"a date-time with a comma fraction", "2024-01-01T00:00:00,5Z", ir.RFC3339DateTime, false},
		{"a date alone", "2024-01-01", ir.RFC3339DateTime, false},
		{"an empty text", "", ir.RFC3339FullTime, false},
	} {
		assert.Equal(t, tc.want, ir.ParsesRFC3339(tc.text, tc.form), "%s: %q", tc.name, tc.text)
	}
}
