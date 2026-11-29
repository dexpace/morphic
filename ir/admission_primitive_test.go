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
// last value in and the first value out, and the near misses of each grammar.
func TestPrimitiveAdmits_JudgesEachKindExactly(t *testing.T) {
	t.Parallel()
	digits35 := "12345678901234567890123456789012345"
	for _, tc := range []struct {
		name string
		kind ir.PrimitiveKind
		v    ir.Value
		want bool
	}{
		{"int8 min", ir.PrimitiveInt8, numberValue("-128"), true},
		{"int8 max", ir.PrimitiveInt8, numberValue("127"), true},
		{"int8 above", ir.PrimitiveInt8, numberValue("128"), false},
		{"int8 below", ir.PrimitiveInt8, numberValue("-129"), false},
		{"int8 fraction", ir.PrimitiveInt8, numberValue("1.5"), false},
		{"int8 integral fraction", ir.PrimitiveInt8, numberValue("5.0"), true},
		{"int16 max", ir.PrimitiveInt16, numberValue("32767"), true},
		{"int16 above", ir.PrimitiveInt16, numberValue("32768"), false},
		{"int32 max", ir.PrimitiveInt32, numberValue("2147483647"), true},
		{"int32 above", ir.PrimitiveInt32, numberValue("2147483648"), false},
		{"int32 below", ir.PrimitiveInt32, numberValue("-2147483649"), false},
		{"int64 max", ir.PrimitiveInt64, numberValue("9223372036854775807"), true},
		{"int64 above", ir.PrimitiveInt64, numberValue("9223372036854775808"), false},
		{"int64 huge exponent", ir.PrimitiveInt64, numberValue("1e1000001"), false},
		{"int64 tiny exponent", ir.PrimitiveInt64, numberValue("1e-1000001"), false},
		{"uint8 max", ir.PrimitiveUint8, numberValue("255"), true},
		{"uint8 above", ir.PrimitiveUint8, numberValue("256"), false},
		{"uint8 negative", ir.PrimitiveUint8, numberValue("-1"), false},
		{"uint16 max", ir.PrimitiveUint16, numberValue("65535"), true},
		{"uint16 above", ir.PrimitiveUint16, numberValue("65536"), false},
		{"uint32 max", ir.PrimitiveUint32, numberValue("4294967295"), true},
		{"uint32 above", ir.PrimitiveUint32, numberValue("4294967296"), false},
		{"uint64 max", ir.PrimitiveUint64, numberValue("18446744073709551615"), true},
		{"uint64 above", ir.PrimitiveUint64, numberValue("18446744073709551616"), false},
		{"integer huge", ir.PrimitiveInteger, numberValue("1e1000001"), true},
		{"integer fraction", ir.PrimitiveInteger, numberValue("0.5"), false},
		{"integer zero", ir.PrimitiveInteger, numberValue("0.0"), true},
		{"integer string", ir.PrimitiveInteger, textValue("1"), false},
		{"number fraction", ir.PrimitiveNumber, numberValue("1.5"), true},
		{"number bool", ir.PrimitiveNumber, ir.Value{Kind: ir.ValueBool}, false},
		{"float any number", ir.PrimitiveFloat, numberValue("1e1000001"), true},
		{"decimal any number", ir.PrimitiveDecimal, numberValue("1e1000001"), true},
		{"float32 in range", ir.PrimitiveFloat32, numberValue("3.4e38"), true},
		{"float32 out of range", ir.PrimitiveFloat32, numberValue("3.5e38"), false},
		{"float32 negative out of range", ir.PrimitiveFloat32, numberValue("-3.5e38"), false},
		{"float32 rounds to max", ir.PrimitiveFloat32, numberValue("3.40282356e38"), true},
		{"float32 huge exponent", ir.PrimitiveFloat32, numberValue("1e1000001"), false},
		{"float32 string", ir.PrimitiveFloat32, textValue("1"), false},
		{"float64 in range", ir.PrimitiveFloat64, numberValue("1.7e308"), true},
		{"float64 out of range", ir.PrimitiveFloat64, numberValue("1.8e308"), false},
		{"decimal128 34 digits", ir.PrimitiveDecimal128, numberValue(digits35[:34]), true},
		{"decimal128 35 digits", ir.PrimitiveDecimal128, numberValue(digits35), false},
		{"decimal128 zero", ir.PrimitiveDecimal128, numberValue("0"), true},
		{"decimal128 top exponent", ir.PrimitiveDecimal128, numberValue("1e6144"), true},
		{"decimal128 above exponent", ir.PrimitiveDecimal128, numberValue("1e6145"), false},
		{"decimal128 lowest exponent", ir.PrimitiveDecimal128, numberValue("1e-6176"), true},
		{"decimal128 below exponent", ir.PrimitiveDecimal128, numberValue("1e-6177"), false},
		{"decimal128 string", ir.PrimitiveDecimal128, textValue("1"), false},
		{"decimal128 34 digits ending at the lowest exponent", ir.PrimitiveDecimal128,
			numberValue("1.234567890123456789012345678901234e-6143"), true},
		{"decimal128 34 digits ending one below it", ir.PrimitiveDecimal128,
			numberValue("1.234567890123456789012345678901234e-6144"), false},
		{"float32 last in", ir.PrimitiveFloat32, numberValue("340282356779733661637539395458142568447"), true},
		{"float32 first out", ir.PrimitiveFloat32, numberValue("340282356779733661637539395458142568448"), false},
		{"float32 negative last in", ir.PrimitiveFloat32, numberValue("-340282356779733661637539395458142568447"), true},
		{"float32 negative first out", ir.PrimitiveFloat32, numberValue("-340282356779733661637539395458142568448"), false},
		{"float64 last in", ir.PrimitiveFloat64, numberValue("179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497791"), true},
		{"float64 first out", ir.PrimitiveFloat64, numberValue("179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497792"), false},
		{"float64 negative last in", ir.PrimitiveFloat64, numberValue("-179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497791"), true},
		{"float64 negative first out", ir.PrimitiveFloat64, numberValue("-179769313486231580793728971405303415079934132710037826936173778980444968292764750946649017977587207096330286416692887910946555547851940402630657488671505820681908902000708383676273854845817711531764475730270069855571366959622842914819860834936475292719074168444365510704342711559699508093042880177904174497792"), false},
		{"float64 zero", ir.PrimitiveFloat64, numberValue("0"), true},
		{"url space", ir.PrimitiveURL, textValue("mailto:a b"), false},
		{"url space in path", ir.PrimitiveURL, textValue("http://x/a b"), false},
		{"url braces", ir.PrimitiveURL, textValue("bytes:{}"), false},
		{"url non ascii", ir.PrimitiveURL, textValue("http://x/é"), false},
		{"url control byte", ir.PrimitiveURL, textValue("http://x/a\x01"), false},
		{"url backslash", ir.PrimitiveURL, textValue("http://x/a\\b"), false},
		{"url percent octet", ir.PrimitiveURL, textValue("http://x/a%20b"), true},
		{"url bad percent octet", ir.PrimitiveURL, textValue("http://x/a%2"), false},
		{"url bad percent digit", ir.PrimitiveURL, textValue("http://x/a%2g"), false},
		{"url delimiters", ir.PrimitiveURL, textValue("a+b-c.d://u@[::1]:1/p?q=1&r=!$'()*,;~_#f"), true},
		{"url second fragment delimiter", ir.PrimitiveURL, textValue("http://x/#a#b"), false},
		{"url bracket in path", ir.PrimitiveURL, textValue("http://x/a[b"), false},
		{"url bracket without authority", ir.PrimitiveURL, textValue("bytes:a]"), false},
		{"url ip literal host", ir.PrimitiveURL, textValue("http://[::1]/"), true},
		{"url bracket ends a reg-name host", ir.PrimitiveURL, textValue("http://x]/"), false},
		{"url bracket ends a host before the port", ir.PrimitiveURL, textValue("http://x]:80/"), false},
		{"url bracket ends a userinfo host", ir.PrimitiveURL, textValue("http://u@x]/"), false},
		{"url bracket inside a reg-name host", ir.PrimitiveURL, textValue("http://a]b/"), false},
		{"url second @ in the authority", ir.PrimitiveURL, textValue("http://a@b@x/"), false},
		{"url second @ before an IP-literal", ir.PrimitiveURL, textValue("http://a@b@[::1]/"), false},
		{"url @ after the authority is a path or query byte", ir.PrimitiveURL, textValue("http://u@x/a@b?c@d"), true},
		{"url @ in a path with no authority", ir.PrimitiveURL, textValue("mailto:a@b@c"), true},
		{"url @ in a query right after the host", ir.PrimitiveURL, textValue("http://u@x?a@b"), true},
		{"url @ in a fragment right after the host", ir.PrimitiveURL, textValue("http://u@x#a@b"), true},
		{"url two closing brackets", ir.PrimitiveURL, textValue("http://[::1]]/"), false},
		{"url text after the literal", ir.PrimitiveURL, textValue("http://[::1]a/"), false},
		{"url opening bracket ends a host", ir.PrimitiveURL, textValue("http://x[/"), false},
		{"url opening bracket in the userinfo", ir.PrimitiveURL, textValue("http://u[@x/"), false},
		{"url ipvfuture host is refused as url.Parse refuses it", ir.PrimitiveURL, textValue("http://[v1.x]/"), false},
		{"url ip literal with a port, path, query and fragment", ir.PrimitiveURL, textValue("http://[::1]:80/a?b#c"), true},
		{"url ip literal with userinfo", ir.PrimitiveURL, textValue("http://u@[::1]/"), true},
		{"url ip literal without a path", ir.PrimitiveURL, textValue("bytes://[::1]"), true},
		{"url ip literal with a zone", ir.PrimitiveURL, textValue("http://[fe80::1%25en0]/"), true},
		{"url query then fragment", ir.PrimitiveURL, textValue("http://x?a#b"), true},
		{"url empty", ir.PrimitiveURL, textValue(""), false},
		{"url no colon", ir.PrimitiveURL, textValue("abc"), false},
		{"url scheme only", ir.PrimitiveURL, textValue("a:"), true},
		{"url bad scheme byte", ir.PrimitiveURL, textValue("a_b:c"), false},
		{"time comma fraction", ir.PrimitiveTime, textValue("23:59:59,5"), false},
		{"time dot fraction", ir.PrimitiveTime, textValue("23:59:59.5"), true},
		{"time empty fraction", ir.PrimitiveTime, textValue("23:59:59."), false},
		{"time with a Z offset", ir.PrimitiveTime, textValue("23:59:59Z"), false},
		{"time with a numeric offset", ir.PrimitiveTime, textValue("23:59:59.5+01:00"), false},
		{"time short", ir.PrimitiveTime, textValue("23:59"), false},
		{"time bad separator", ir.PrimitiveTime, textValue("23-59:59"), false},
		{"time bad digit", ir.PrimitiveTime, textValue("2a:59:59"), false},
		{"time hour 24", ir.PrimitiveTime, textValue("24:00:00"), false},
		{"time minute 60", ir.PrimitiveTime, textValue("23:60:00"), false},
		{"time leap second at any minute", ir.PrimitiveTime, textValue("12:34:60"), true},
		{"time second 61", ir.PrimitiveTime, textValue("23:59:61"), false},
		{"time number", ir.PrimitiveTime, numberValue("1"), false},
		{"datetime", ir.PrimitiveDatetime, textValue("2024-02-29T23:59:59"), true},
		{"datetime dot fraction", ir.PrimitiveDatetime, textValue("2024-02-29T23:59:59.5"), true},
		{"datetime lower case t", ir.PrimitiveDatetime, textValue("2024-02-29t23:59:59"), true},
		{"datetime with a Z offset", ir.PrimitiveDatetime, textValue("2024-02-29T23:59:59Z"), false},
		{"datetime with a numeric offset", ir.PrimitiveDatetime, textValue("2024-02-29T23:59:59+01:00"), false},
		{"datetime space separator", ir.PrimitiveDatetime, textValue("2024-01-01 00:00:00"), false},
		{"datetime short", ir.PrimitiveDatetime, textValue("2024-01-01"), false},
		{"datetime bad calendar", ir.PrimitiveDatetime, textValue("2023-02-29T00:00:00"), false},
		{"datetime hour 24", ir.PrimitiveDatetime, textValue("2024-01-01T24:00:00"), false},
		{"datetime leap second at any minute", ir.PrimitiveDatetime, textValue("2024-01-01T05:29:60"), true},
		{"datetime second 61", ir.PrimitiveDatetime, textValue("2016-12-31T23:59:61"), false},
		{"datetime number", ir.PrimitiveDatetime, numberValue("1"), false},
		{"datetime offset max", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59-23:59"), true},
		{"datetime offset bad digit", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59+0a:00"), false},
		{"datetime offset bad sign", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59*05:00"), false},
		{"datetime offset no colon", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59+0500"), false},
		{"datetime offset empty fraction", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T23:59:59.Z"), false},
		{"datetime offset leap second behind utc", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T15:59:60-08:00"), true},
		{"datetime offset leap second wrong minute", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T23:58:60Z"), false},
		{"datetime offset second 61", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T23:59:61Z"), false},
		{"datetime offset leap second", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T23:59:60Z"), true},
		{"datetime offset leap second wrong hour", ir.PrimitiveDatetimeOffset, textValue("2016-12-31T22:59:60Z"), false},
		{"datetime offset comma fraction", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T00:00:00,5Z"), false},
		{"datetime offset dot fraction", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T00:00:00.5Z"), true},
		{"datetime offset hour 24 offset", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T00:00:00+24:00"), false},
		{"datetime offset minute 60 offset", ir.PrimitiveDatetimeOffset, textValue("2024-01-01T00:00:00+05:60"), false},
		{"datetime offset lower case", ir.PrimitiveDatetimeOffset, textValue("2024-01-01t00:00:00z"), true},
		{"datetime offset lower case t", ir.PrimitiveDatetimeOffset, textValue("2024-01-01t00:00:00Z"), true},
		{"datetime offset space separator", ir.PrimitiveDatetimeOffset, textValue("2024-01-01 00:00:00Z"), false},
		{"datetime offset short", ir.PrimitiveDatetimeOffset, textValue("2024-01-01"), false},
		{"datetime offset bad calendar", ir.PrimitiveDatetimeOffset, textValue("2024-02-30T00:00:00Z"), false},
		{"bool", ir.PrimitiveBool, ir.Value{Kind: ir.ValueBool, Bool: true}, true},
		{"bool number", ir.PrimitiveBool, numberValue("1"), false},
		{"string", ir.PrimitiveString, textValue("x"), true},
		{"string symbol", ir.PrimitiveString, ir.Value{Kind: ir.ValueSymbol, String: "x"}, false},
		{"date", ir.PrimitiveDate, textValue("2024-02-29"), true},
		{"date invalid calendar", ir.PrimitiveDate, textValue("2023-02-29"), false},
		{"date short", ir.PrimitiveDate, textValue("2024-2-9"), false},
		{"time", ir.PrimitiveTime, textValue("23:59:59"), true},
		{"datetime offset", ir.PrimitiveDatetimeOffset, textValue("2024-02-29T23:59:59Z"), true},
		{"datetime offset none", ir.PrimitiveDatetimeOffset, textValue("2024-02-29T23:59:59"), false},
		{"datetime offset hour", ir.PrimitiveDatetimeOffset, textValue("2024-02-29T24:00:00Z"), false},
		{"uuid", ir.PrimitiveUUID, textValue("123e4567-e89b-12d3-a456-426614174000"), true},
		{"uuid upper", ir.PrimitiveUUID, textValue("123E4567-E89B-12D3-A456-426614174000"), true},
		{"uuid short", ir.PrimitiveUUID, textValue("123e4567-e89b-12d3-a456-42661417400"), false},
		{"uuid no dash", ir.PrimitiveUUID, textValue("123e4567xe89b-12d3-a456-426614174000"), false},
		{"uuid non hex", ir.PrimitiveUUID, textValue("123e4567-e89b-12d3-a456-42661417400g"), false},
		{"uuid word", ir.PrimitiveUUID, textValue("hello"), false},
		{"url", ir.PrimitiveURL, textValue("https://example.com/a?b=c"), true},
		{"url mailto", ir.PrimitiveURL, textValue("mailto:a@example.com"), true},
		{"url relative", ir.PrimitiveURL, textValue("/a/b"), false},
		{"url bad", ir.PrimitiveURL, textValue("1http://x"), false},
		{"url number", ir.PrimitiveURL, numberValue("1"), false},
		{"duration", ir.PrimitiveDuration, textValue("P1Y2M3DT4H5M6S"), true},
		{"duration weeks", ir.PrimitiveDuration, textValue("P2W"), true},
		{"duration time only", ir.PrimitiveDuration, textValue("PT5M"), true},
		{"duration skipped designator", ir.PrimitiveDuration, textValue("P1Y3D"), false},
		{"duration date from months", ir.PrimitiveDuration, textValue("P2M3D"), true},
		{"duration out of order", ir.PrimitiveDuration, textValue("P3D2M"), false},
		{"duration empty", ir.PrimitiveDuration, textValue("P"), false},
		{"duration empty time", ir.PrimitiveDuration, textValue("P1DT"), false},
		{"duration bare T", ir.PrimitiveDuration, textValue("PT"), false},
		{"duration no prefix", ir.PrimitiveDuration, textValue("1D"), false},
		{"duration weeks mixed", ir.PrimitiveDuration, textValue("P1W2D"), false},
		{"duration no digits", ir.PrimitiveDuration, textValue("PD"), false},
		{"duration trailing digits", ir.PrimitiveDuration, textValue("P1"), false},
		{"duration repeated", ir.PrimitiveDuration, textValue("P1D1D"), false},
		{"duration unknown", ir.PrimitiveDuration, textValue("P1X"), false},
		{"duration date after time", ir.PrimitiveDuration, textValue("PT1H1D"), false},
		{"date number", ir.PrimitiveDate, numberValue("1"), false},
		{"bytes", ir.PrimitiveBytes, ir.Value{Kind: ir.ValueBytes, Bytes: []byte("x")}, false},
		{"any", ir.PrimitiveAny, ir.Value{Kind: ir.ValueObject}, true},
		{"list against integer", ir.PrimitiveInteger, ir.Value{Kind: ir.ValueList, List: []ir.Value{numberValue("1")}}, false},
		{"unknown kind", ir.PrimitiveKind("nope"), textValue("x"), false},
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
		assert.False(t, ir.PrimitiveAdmits(primitiveKind, numberValue("1e1000001")), "%s", primitiveKind)
		assert.False(t, ir.PrimitiveAdmits(primitiveKind, numberValue("1e99999999999999999999")), "%s", primitiveKind)
	}
	assert.Less(t, time.Since(start), 5*time.Second)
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
