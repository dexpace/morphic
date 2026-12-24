// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/emittertest"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/internal/testspec"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathquote"
)

// generatedHeader opens every file a fake target here writes.
const generatedHeader = "// " + emitters.GeneratedMarker + ". DO NOT EDIT.\n"

// artifactsOf returns each of files, a path to its body, as an artifact
// marked on its first line.
func artifactsOf(files map[string]string) emitters.EmitterOutput {
	var output emitters.EmitterOutput
	for _, path := range slices.Sorted(maps.Keys(files)) {
		output.Artifacts = append(output.Artifacts, emitters.Artifact{
			Path: path, Content: []byte(generatedHeader + files[path]), Header: emitters.HeaderFirstLine,
		})
	}
	return output
}

// writingTarget returns a stable target keyed key generating each of files.
func writingTarget(key emitters.TargetKey, files map[string]string) emitters.Emitter {
	return changingTarget(key, &files)
}

// changingTarget returns a stable target keyed key generating what files
// holds when it runs, so a test changes it between runs.
func changingTarget(key emitters.TargetKey, files *map[string]string) emitters.Emitter {
	return emittertest.Fake{Key: key, Generate: func(context.Context, emitters.EmitterInput) emitters.EmitterOutput {
		return artifactsOf(*files)
	}}.Emitter()
}

// registering makes every engine the CLI builds for the rest of the test
// register targets. It swaps newEngine, so a test calling it is not parallel.
func registering(t *testing.T, targets ...emitters.Emitter) {
	t.Helper()
	original := newEngine
	t.Cleanup(func() { newEngine = original })
	newEngine = func(flagged ...engine.Option) (*engine.Engine, error) {
		return engine.New(append(flagged, engine.WithEmitters(targets...))...)
	}
}

// projectWith writes a project file configuring each key at sdk/<key>, in a
// directory of the test's own with its links resolved, and returns the file
// and that directory.
func projectWith(t *testing.T, keys ...emitters.TargetKey) (path, directory string) {
	t.Helper()
	directory, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	targets := make(map[string]any, len(keys))
	for _, key := range keys {
		targets[string(key)] = map[string]any{"output": "sdk/" + string(key), "options": map[string]any{}}
	}
	raw, err := json.Marshal(map[string]any{"version": 1, "plan": map[string]any{"version": 1}, "targets": targets})
	require.NoError(t, err)
	path = filepath.Join(directory, "morphic.json")
	require.NoError(t, os.WriteFile(path, raw, 0o644))
	return path, directory
}

// generate runs the CLI's generate under ctx with arguments after the spec and
// returns its exit code, stdout and stderr.
func generate(ctx context.Context, spec string, arguments ...string) (code int, stdout, stderr string) {
	var stdoutBuffer, stderrBuffer bytes.Buffer
	code = run(ctx, append([]string{"generate", spec}, arguments...), &stdoutBuffer, &stderrBuffer)
	return code, stdoutBuffer.String(), stderrBuffer.String()
}

// tree returns every file under root, by its slash-separated path, at its
// content, or nil where root does not exist.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	if _, err := os.Lstat(root); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	files := map[string]string{}
	require.NoError(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		relative, relativeErr := filepath.Rel(root, path)
		files[filepath.ToSlash(relative)] = string(content)
		return errors.Join(err, relativeErr)
	}))
	return files
}

// generatedTree asserts that root holds manifest.FileName, without comparing
// its content, and each file in files prefixed with generatedHeader.
func generatedTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	got := tree(t, root)
	require.Contains(t, got, manifest.FileName, "the root holds its manifest")
	delete(got, manifest.FileName)
	want := make(map[string]string, len(files))
	for path, body := range files {
		want[path] = generatedHeader + body
	}
	assert.Equal(t, want, got, root)
}

var (
	goFiles = map[string]string{"client.go": "package sdk\n", "models/pet.go": "package models\n"}
	tsFiles = map[string]string{"index.ts": "export {};\n"}
)

func TestGenerate_WritesEachTargetUnderItsRoot(t *testing.T) {
	registering(t, writingTarget("go", goFiles), writingTarget("ts", tsFiles))
	spec := writeFile(t, "spec.yaml", testspec.Tiny)
	project, directory := projectWith(t, "go", "ts")

	code, stdout, stderr := generate(t.Context(), spec, "--project", project)
	require.Equal(t, 0, code, stderr)
	assert.Empty(t, stdout, "generate writes no IR")
	generatedTree(t, filepath.Join(directory, "sdk", "go"), goFiles)
	generatedTree(t, filepath.Join(directory, "sdk", "ts"), tsFiles)
}

func TestGenerate_ASecondRunWritesNothing(t *testing.T) {
	registering(t, writingTarget("go", goFiles), writingTarget("ts", tsFiles))
	spec := writeFile(t, "spec.yaml", testspec.Tiny)
	project, directory := projectWith(t, "go", "ts")
	code, _, stderr := generate(t.Context(), spec, "--project", project)
	require.Equal(t, 0, code, stderr)

	// Every entry is dated in the past, so a write the second run makes, of
	// any bytes, moves its time.
	past := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	sdk := filepath.Join(directory, "sdk")
	require.NoError(t, filepath.WalkDir(sdk, func(path string, _ fs.DirEntry, err error) error {
		return errors.Join(err, os.Chtimes(path, past, past))
	}))

	code, _, stderr = generate(t.Context(), spec, "--project", project)
	require.Equal(t, 0, code, stderr)
	assert.Contains(t, stderr, "go: 0 written, 0 pruned, 0 kept, under ")
	require.NoError(t, filepath.WalkDir(sdk, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err == nil {
			assert.True(t, info.ModTime().Equal(past), "%s was touched", path)
		}
		return err
	}))
}

func TestGenerate_WritesNoTargetsFilesWhenOneFails(t *testing.T) {
	registering(t, writingTarget("go", goFiles), writingTarget("ts", tsFiles))
	spec := writeFile(t, "spec.yaml", testspec.Tiny)
	for _, named := range [][]string{{"go", "ts"}, {"ts", "go"}} {
		t.Run(strings.Join(named, ","), func(t *testing.T) {
			project, directory := projectWith(t, "go", "ts")
			owned := filepath.Join(directory, "sdk", "ts", "index.ts")
			require.NoError(t, os.MkdirAll(filepath.Dir(owned), 0o755))
			require.NoError(t, os.WriteFile(owned, []byte("my own index\n"), 0o644))

			code, _, stderr := generate(t.Context(), spec, "--project", project, "--target", named[0], "--target", named[1])
			assert.Equal(t, exitFindings, code, stderr)
			assert.Contains(t, stderr, "engine/artifact-would-overwrite")
			assert.NotContains(t, stderr, " written, ", "no summary for a run that writes nothing")
			assert.Nil(t, tree(t, filepath.Join(directory, "sdk", "go")), "the other root is left as it was")
			assert.Equal(t, map[string]string{"index.ts": "my own index\n"}, tree(t, filepath.Join(directory, "sdk", "ts")))
		})
	}
}

// errOptionsRefused is what a target refusing its options returns.
var errOptionsRefused = errors.New("the options name no setting this target knows")

// TestGenerate_RefusesTheInvocation holds each refusal of the invocation to
// exit 2 with the spec unread: the spec named does not exist, so a refusal
// that came after reading it would name it.
func TestGenerate_RefusesTheInvocation(t *testing.T) {
	refusing := emittertest.Fake{Key: "picky", Configure: func([]byte) (emitters.Configuration, []ir.Diagnostic, error) {
		return emitters.Configuration{}, nil, errOptionsRefused
	}}.Emitter()
	registering(t, writingTarget("go", goFiles), writingTarget("ts", tsFiles), refusing)
	spec := filepath.Join(t.TempDir(), "absent.yaml")
	configured, _ := projectWith(t, "go", "picky")
	empty, _ := projectWith(t)
	broken := writeFile(t, "broken.json", `{"version":1,"targets":{}}`)
	for _, tc := range []struct {
		name      string
		arguments []string
		want      string
	}{
		{"no project", nil, "generate requires --project"},
		{"a missing project file", []string{"--project", filepath.Join(t.TempDir(), "none.json")}, "read project file"},
		{"a project file the rules refuse", []string{"--project", broken}, `no "plan" member`},
		{"a project configuring no target", []string{"--project", empty}, "configures no target, and no --target names one"},
		{"a key no target has", []string{"--project", configured, "--target", "rust"}, `the targets are "go", "picky", "ts"`},
		{"a key named twice", []string{"--project", configured, "--target", "go", "--target", "go"}, `"go" is named twice`},
		{"a key the project does not configure", []string{"--project", configured, "--target", "ts"},
			`target "ts": the project configures no such target`},
		{"options a target refuses", []string{"--project", configured, "--target", "picky"}, errOptionsRefused.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := generate(t.Context(), spec, tc.arguments...)
			assert.Equal(t, exitFailure, code, stderr)
			assert.Empty(t, stdout)
			assert.Contains(t, stderr, tc.want)
			assert.NotContains(t, stderr, "absent.yaml", "refused before the spec is read")
		})
	}
}

func TestGenerate_NamesEveryConfiguredTargetWhenNoneIsGiven(t *testing.T) {
	registering(t, writingTarget("go", goFiles), writingTarget("ts", tsFiles))
	spec := writeFile(t, "spec.yaml", testspec.Tiny)

	project, directory := projectWith(t, "go", "ts")
	code, _, stderr := generate(t.Context(), spec, "--project", project)
	require.Equal(t, 0, code, stderr)
	generatedTree(t, filepath.Join(directory, "sdk", "go"), goFiles)
	generatedTree(t, filepath.Join(directory, "sdk", "ts"), tsFiles)

	project, directory = projectWith(t, "go", "ts")
	code, _, stderr = generate(t.Context(), spec, "--project", project, "--target", "ts")
	require.Equal(t, 0, code, stderr)
	assert.Nil(t, tree(t, filepath.Join(directory, "sdk", "go")), "a target --target does not name is not run")
	generatedTree(t, filepath.Join(directory, "sdk", "ts"), tsFiles)
}

// TestGenerate_ReportsWhatItWrote holds the summary line, one per target in
// key order after the findings, to what each root's plan did: a file kept as
// its owner's counted kept, and a temporary file an interrupted write recorded,
// pruned, counted nowhere. The JSON report is all JSON writes to stderr.
func TestGenerate_ReportsWhatItWrote(t *testing.T) {
	generation := map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "c\n", "e.go": "e\n"}
	registering(t, changingTarget("go", &generation), writingTarget("ts", tsFiles))
	spec := writeFile(t, "spec.yaml", testspec.Tiny)
	project, directory := projectWith(t, "go", "ts")
	goRoot, tsRoot := filepath.Join(directory, "sdk", "go"), filepath.Join(directory, "sdk", "ts")

	code, _, stderr := generate(t.Context(), spec, "--project", project)
	require.Equal(t, 0, code, stderr)
	assert.True(t, strings.HasSuffix(stderr, fmt.Sprintf("go: 4 written, 0 pruned, 0 kept, under %s\nts: 1 written, 0 pruned, 0 kept, under %s\n",
		pathquote.Quote(goRoot), pathquote.Quote(tsRoot))), "one line per target, in key order, after the findings:\n%s", stderr)

	require.NoError(t, os.WriteFile(filepath.Join(goRoot, "b.go"), []byte("b, edited by its owner\n"), 0o644))
	recordInterruptedWrite(t, goRoot, "a.go", ".a.go0")
	generation = map[string]string{"a.go": "a2\n", "d.go": "d\n"}

	code, _, stderr = generate(t.Context(), spec, "--project", project)
	require.Equal(t, 0, code, stderr)
	assert.Contains(t, stderr, "engine/file-edited")
	assert.Contains(t, stderr, fmt.Sprintf("go: 2 written, 2 pruned, 1 kept, under %s\n", pathquote.Quote(goRoot)),
		"c.go and e.go are pruned, b.go kept, and the recorded temporary file counted nowhere")
	assert.NoFileExists(t, filepath.Join(goRoot, ".a.go0"), "the recorded temporary file is pruned all the same")

	code, _, stderr = generate(t.Context(), spec, "--project", project, "--diagnostics-format", "json")
	require.Equal(t, 0, code, stderr)
	var report map[string]any
	require.NoError(t, json.Unmarshal([]byte(stderr), &report), "the JSON report is the one thing written:\n%s", stderr)
	assert.NotContains(t, stderr, " written, ")
}

// recordInterruptedWrite leaves at root what a write of path interrupted
// after making its temporary file leaves: a file at that name, and a pending
// manifest recording it beside the digest path holds.
func recordInterruptedWrite(t *testing.T, root, path, temporary string) {
	t.Helper()
	held, err := os.ReadFile(filepath.Join(root, path))
	require.NoError(t, err)
	pending, err := manifest.EncodePending(manifest.Pending{
		Schema: manifest.Schema, Target: "go", Known: map[string][]string{path: {manifest.Digest(held)}},
		TemporaryFiles: []string{temporary},
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, manifest.PendingName), pending, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, temporary), []byte("half a wri"), 0o644))
}

// TestGenerate_ReportsAFailedApply holds a root that cannot be written to exit
// 2 naming it, the roots before it written and its summary line among theirs.
// The root lies where no directory can be made, which planning reads as an
// absent root, and so as a first generation.
func TestGenerate_ReportsAFailedApply(t *testing.T) {
	registering(t, writingTarget("a", tsFiles), writingTarget("b", tsFiles))
	spec := writeFile(t, "spec.yaml", testspec.Tiny)
	directory, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	unwritable := "/proc/morphic-generate-test/b"
	raw, err := json.Marshal(map[string]any{"version": 1, "plan": map[string]any{"version": 1}, "targets": map[string]any{
		"a": map[string]any{"output": "sdk/a", "options": map[string]any{}},
		"b": map[string]any{"output": unwritable, "options": map[string]any{}},
	}})
	require.NoError(t, err)
	project := filepath.Join(directory, "morphic.json")
	require.NoError(t, os.WriteFile(project, raw, 0o644))

	code, _, stderr := generate(t.Context(), spec, "--project", project)
	assert.Equal(t, exitFailure, code, stderr)
	assert.Contains(t, stderr, fmt.Sprintf(`morphic: apply "b" under %q: `, unwritable))
	assert.Contains(t, stderr, "a: 1 written, 0 pruned, 0 kept, under ")
	generatedTree(t, filepath.Join(directory, "sdk", "a"), tsFiles)
}

// TestGenerate_StopsAtASignalAndTheNextRunHeals stops a run at every check
// of its context in turn, as a signal would, and holds each stop that came
// during the writes to exit 2, after which the next run leaves every root
// whole and a third finds nothing to write.
func TestGenerate_StopsAtASignalAndTheNextRunHeals(t *testing.T) {
	registering(t, writingTarget("go", goFiles), writingTarget("ts", tsFiles))
	spec := writeFile(t, "spec.yaml", testspec.Tiny)

	counted := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 30}
	probeProject, _ := projectWith(t, "go", "ts")
	probeCode, _, probeStderr := generate(counted, spec, "--project", probeProject)
	require.Equal(t, 0, probeCode, probeStderr)

	var duringWrites int
	for left := range counted.Calls {
		project, directory := projectWith(t, "go", "ts")
		code, _, stderr := generate(&ctxtest.Countdown{Context: t.Context(), Left: left}, spec, "--project", project)
		if code == 0 {
			// The stop came once every write was done, at the run's last check.
			generatedTree(t, filepath.Join(directory, "sdk", "go"), goFiles)
			generatedTree(t, filepath.Join(directory, "sdk", "ts"), tsFiles)
			continue
		}
		assert.Equal(t, exitFailure, code, "stopped at check %d: %s", left, stderr)
		assert.Contains(t, stderr, "morphic: stopped: ", "stopped at check %d", left)
		if tree(t, filepath.Join(directory, "sdk")) == nil {
			continue
		}
		duringWrites++

		code, _, stderr = generate(t.Context(), spec, "--project", project)
		require.Equal(t, 0, code, "the run after a stop at check %d: %s", left, stderr)
		generatedTree(t, filepath.Join(directory, "sdk", "go"), goFiles)
		generatedTree(t, filepath.Join(directory, "sdk", "ts"), tsFiles)
		code, _, stderr = generate(t.Context(), spec, "--project", project)
		require.Equal(t, 0, code, stderr)
		assert.Contains(t, stderr, "go: 0 written, 0 pruned, 0 kept, under ", "stopped at check %d", left)
		assert.Contains(t, stderr, "ts: 0 written, 0 pruned, 0 kept, under ", "stopped at check %d", left)
	}
	assert.Positive(t, duringWrites, "some check falls during the writes")
}

func TestGenerate_WritesNothingForASpecThatLowersToNoDocument(t *testing.T) {
	registering(t, writingTarget("go", goFiles))
	spec := writeFile(t, "spec.txt", "not an API spec at all\n")
	project, directory := projectWith(t, "go")

	code, stdout, stderr := generate(t.Context(), spec, "--project", project)
	assert.Equal(t, exitFindings, code, stderr)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "engine/unrecognized-format")
	assert.Nil(t, tree(t, filepath.Join(directory, "sdk")), "no target generates without a document")
}
