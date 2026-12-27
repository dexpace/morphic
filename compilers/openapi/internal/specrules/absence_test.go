// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"
)

// valueOf parses source, one YAML value, into its node.
func valueOf(t *testing.T, source string) *yaml.Node {
	t.Helper()
	var document yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(source), &document))
	require.Len(t, document.Content, 1)
	return document.Content[0]
}

// TestSchemaRules_ReadEachKeyAsTheLoweringDoes pins the reading of a key's
// value every reader of a schema's keys shares: a value its keyword equates
// with its absence, in a dialect defining the keyword, is not read, nor a null
// of a keyword holding no instance; a null of const, default or example, or of
// a key the rows do not define, is a value (docs/compilers/openapi.md#null-keywords).
func TestSchemaRules_ReadEachKeyAsTheLoweringDoes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		version, dialect, name, value string
		equatesToAbsence, read        bool
	}{
		{"3.1.0", "", "uniqueItems", "false", true, false},
		{"3.1.0", "", "uniqueItems", "true", false, true},
		{"3.1.0", "", "readOnly", "false", true, false},
		{"3.1.0", "", "minLength", "0", true, false},
		{"3.1.0", "", "minLength", "-0", true, false},
		{"3.1.0", "", "minLength", "0.0", true, false},
		{"3.1.0", "", "minLength", "-0.0", true, false},
		{"3.1.0", "", "minLength", "0e3", true, false},
		{"3.1.0", "", "minLength", "!!float 0..0", false, true},
		{"3.1.0", "", "minLength", "!!float 0.0e", false, true},
		{"3.1.0", "", "minLength", "!!float --0", false, true},
		{"3.1.0", "", "minLength", "1", false, true},
		{"3.1.0", "", "required", "[]", true, false},
		{"3.1.0", draft04, "required", "[]", false, true},
		{"3.1.0", "", "pattern", "''", true, false},
		{"3.1.0", "", "pattern", "a", false, true},
		{"3.0.3", "", "exclusiveMinimum", "false", true, false},
		{"3.1.0", "", "exclusiveMinimum", "false", false, true},
		{"3.0.3", "", "nullable", "false", true, false},
		{"3.1.0", "", "format", "''", false, true},
		{"3.1.0", "", "maxLength", "null", false, false},
		{"3.1.0", "", "default", "null", false, true},
		{"3.1.0", "", "const", "null", false, true},
		{"3.0.3", "", "example", "null", false, true},
		{"3.1.0", "", "x-a", "null", false, true},
		{"3.0.3", "", "uniqueItems", "!!str false", false, true},
	} {
		rules, value := rulesOf(tc.version, tc.dialect), valueOf(t, tc.value)
		assert.Equal(t, tc.equatesToAbsence, rules.IsNoOpKeywordValue(tc.name, value), "%s %s: %s: %s", tc.version, tc.dialect, tc.name, tc.value)
		assert.Equal(t, tc.read, rules.ReadsValue(tc.name, value), "%s %s: %s: %s", tc.version, tc.dialect, tc.name, tc.value)
	}
}
