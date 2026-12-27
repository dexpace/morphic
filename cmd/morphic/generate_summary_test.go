// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/testspec"
	"github.com/dexpace/morphic/pathfmt"
)

// TestGenerate_SaysARootItLeftAsItWas holds the summary of a root whose plan
// drew an error, rated below --fail-on so the run passes, to a line of its
// own: it writes, prunes and keeps nothing, and its owner's edit, reported a
// warning, is no count of an applied plan, so a reader must not take it for a
// root already up to date.
func TestGenerate_SaysARootItLeftAsItWas(t *testing.T) {
	generation := map[string]string{"index.ts": "export {};\n"}
	registering(t, writingTarget("go", goFiles), changingTarget("ts", &generation))
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	project, directory := projectWith(t, "go", "ts")
	code, _, stderr := generate(t.Context(), spec, "--project", project)
	require.Equal(t, 0, code, stderr)

	tsRoot := filepath.Join(directory, "sdk", "ts")
	require.NoError(t, os.WriteFile(filepath.Join(tsRoot, "index.ts"), []byte("my own index\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(tsRoot, "extra.ts"), []byte("my own extra\n"), 0o644))
	generation = map[string]string{"index.ts": "export {};\n", "extra.ts": "export const x = 1;\n"}

	code, _, stderr = generate(t.Context(), spec, "--project", project, "--fail-on", "none")
	require.Equal(t, 0, code, stderr)
	assert.Contains(t, stderr, "engine/file-edited")
	assert.Contains(t, stderr, "engine/artifact-would-overwrite")
	assert.Contains(t, stderr, fmt.Sprintf("ts: skipped (error reported), output root unchanged, under %s\n", pathfmt.Quote(tsRoot)))
	assert.NotContains(t, stderr, "ts: 0 written", "a refused root reads apart from one up to date")
	assert.Contains(t, stderr, fmt.Sprintf("go: 0 written, 0 pruned, 0 preserved (modified), under %s\n",
		pathfmt.Quote(filepath.Join(directory, "sdk", "go"))))
}

// TestGenerate_QuotesTheRootItSummarizes holds the summary line to one line
// whatever its root holds: a root written absolute with a line feed and an
// escape, which the project admits, is quoted as the findings quote it.
func TestGenerate_QuotesTheRootItSummarizes(t *testing.T) {
	registering(t, writingTarget("go", goFiles))
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	directory, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	root := filepath.Join(directory, "x\x1b[2Jy\nz")
	raw, err := json.Marshal(map[string]any{"version": 1, "planPolicy": map[string]any{"version": 1},
		"targets": map[string]any{"go": map[string]any{"output": root, "options": map[string]any{}}}})
	require.NoError(t, err)
	project := filepath.Join(directory, "morphic.json")
	require.NoError(t, os.WriteFile(project, raw, 0o644))

	code, _, stderr := generate(t.Context(), spec, "--project", project)
	require.Equal(t, 0, code, stderr)
	want := fmt.Sprintf("go: 2 written, 0 pruned, 0 preserved (modified), under %s\n", pathfmt.Quote(root))
	assert.True(t, strings.HasSuffix(stderr, want), "the summary is one quoted line:\n%q", stderr)
	assert.NotContains(t, stderr, "\x1b", "no control sequence reaches the terminal")
}
