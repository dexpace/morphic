// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestEncoding_EncodesWhereItNamesAScheme pins what makes a value encoded: an
// encoding naming a scheme, whatever else it states, and not one stating only
// what the value holds, a media type or a decoded shape, nor none at all.
func TestEncoding_EncodesWhereItNamesAScheme(t *testing.T) {
	t.Parallel()
	wire := &ir.TypeRef{Target: "type/string"}
	for _, tc := range []struct {
		name     string
		encoding *ir.Encoding
		want     bool
	}{
		{"no encoding", nil, false},
		{"an empty encoding", &ir.Encoding{}, false},
		{"a media type alone", &ir.Encoding{MediaType: "application/json"}, false},
		{"a decoded shape alone", &ir.Encoding{Schema: &ir.TypeRef{Target: "type/m"}}, false},
		{"a wire type with no scheme", &ir.Encoding{WireType: wire}, false},
		{"a scheme", &ir.Encoding{Name: "base64"}, true},
		{"a scheme beside a media type", &ir.Encoding{Name: "base64", MediaType: "image/png", WireType: wire}, true},
	} {
		assert.Equal(t, tc.want, tc.encoding.Encodes(), tc.name)
	}
}
