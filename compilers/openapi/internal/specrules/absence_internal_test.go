// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import (
	"testing"

	"github.com/stretchr/testify/assert"
	yaml "go.yaml.in/yaml/v3"
)

// TestWritesZero_ReadsOnlyANumberEqualToZero pins what a count floor equal to
// its absence is written as: a number equal to zero in any spelling the YAML
// resolver types as one, and nothing else, neither the text "0", nor a list
// holding 0, nor no node. The parser's model holds a floor of another type as
// a null, so only this reader's own contract reaches the last three.
func TestWritesZero_ReadsOnlyANumberEqualToZero(t *testing.T) {
	t.Parallel()
	scalar := func(tag, value string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value} }
	for name, tc := range map[string]struct {
		node *yaml.Node
		want bool
	}{
		"an integer":          {scalar("!!int", "0"), true},
		"a negative integer":  {scalar("!!int", "-0"), true},
		"a positive integer":  {scalar("!!int", "+0"), true},
		"a hex integer":       {scalar("!!int", "0x0"), true},
		"an octal integer":    {scalar("!!int", "0o0"), true},
		"a float":             {scalar("!!float", "0.0"), true},
		"a negative float":    {scalar("!!float", "-0.0"), true},
		"an exponent":         {scalar("!!float", "0e3"), true},
		"a negative exponent": {scalar("!!float", "0E-3"), true},
		"one":                 {scalar("!!int", "1"), false},
		"a fraction":          {scalar("!!float", "0.5"), false},
		"double dot float":    {scalar("!!float", "0..0"), false},
		"missing exponent":    {scalar("!!float", "0.0e"), false},
		"trailing sign exp":   {scalar("!!float", "0.0e+"), false},
		"double minus":        {scalar("!!float", "--0"), false},
		"plus minus":          {scalar("!!float", "+-0"), false},
		"trailing junk":       {scalar("!!float", "0e3x"), false},
		"infinity":            {scalar("!!float", ".inf"), false},
		"not a number":        {scalar("!!float", ".nan"), false},
		"empty float":         {scalar("!!float", ""), false},
		"binary zero":         {scalar("!!int", "0b0"), false},
		"underscored zero":    {scalar("!!int", "0_0"), false},
		"text":                {scalar("!!str", "0"), false},
		"a list holding 0":    {&yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{scalar("!!int", "0")}}, false},
		"no node":             {nil, false},
	} {
		assert.Equal(t, tc.want, writesZero(tc.node), name)
	}
}
