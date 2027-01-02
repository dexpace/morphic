// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	"github.com/dexpace/morphic/pathfmt"
)

// generatedHeader opens every file a fake target here writes.
const generatedHeader = "// " + emitters.GeneratedMarker + ". DO NOT EDIT.\n"

// artifactsOf returns each of files, a path to its body, as an artifact
// marked on its first line.
func artifactsOf(files map[string]string) emitters.Output {
	var output emitters.Output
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
	return emittertest.Fake{Key: key, Generate: func(context.Context, emitters.Input) emitters.Output {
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
	raw, err := json.Marshal(map[string]any{"version": 1, "planPolicy": map[string]any{"version": 1}, "targets": targets})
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
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	project, directory := projectWith(t, "go", "ts")

	code, stdout, stderr := generate(t.Context(), spec, "--project", project)
	require.Equal(t, 0, code, stderr)
	assert.Empty(t, stdout, "generate writes no IR")
	generatedTree(t, filepath.Join(directory, "sdk", "go"), goFiles)
	generatedTree(t, filepath.Join(directory, "sdk", "ts"), tsFiles)
}

func TestGenerate_ASecondRunWritesNothing(t *testing.T) {
	registering(t, writingTarget("go", goFiles), writingTarget("ts", tsFiles))
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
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
	assert.Contains(t, stderr, "go: 0 written, 0 pruned, 0 preserved (modified), under ")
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
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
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
		{"a project file the rules refuse", []string{"--project", broken}, `no "planPolicy" member`},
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
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)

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
// its owner's counted preserved, and a temporary file an interrupted write left,
// pruned, counted nowhere. The JSON report is all JSON writes to stderr.
func TestGenerate_ReportsWhatItWrote(t *testing.T) {
	generation := map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "c\n", "e.go": "e\n"}
	registering(t, changingTarget("go", &generation), writingTarget("ts", tsFiles))
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	project, directory := projectWith(t, "go", "ts")
	goRoot, tsRoot := filepath.Join(directory, "sdk", "go"), filepath.Join(directory, "sdk", "ts")

	code, _, stderr := generate(t.Context(), spec, "--project", project)
	require.Equal(t, 0, code, stderr)
	assert.True(t, strings.HasSuffix(stderr, fmt.Sprintf("go: 4 written, 0 pruned, 0 preserved (modified), under %s\nts: 1 written, 0 pruned, 0 preserved (modified), under %s\n",
		pathfmt.Quote(goRoot), pathfmt.Quote(tsRoot))), "one line per target, in key order, after the findings:\n%s", stderr)

	require.NoError(t, os.WriteFile(filepath.Join(goRoot, "b.go"), []byte("b, edited by its owner\n"), 0o644))
	recordInterruptedWrite(t, goRoot, "a.go")
	generation = map[string]string{"a.go": "a2\n", "d.go": "d\n"}

	code, _, stderr = generate(t.Context(), spec, "--project", project)
	require.Equal(t, 0, code, stderr)
	assert.Contains(t, stderr, "engine/file-edited")
	assert.Contains(t, stderr, fmt.Sprintf("go: 2 written, 2 pruned, 1 preserved (modified), under %s\n", pathfmt.Quote(goRoot)),
		"c.go and e.go are pruned, b.go kept, and the temporary file counted nowhere")
	assert.NoFileExists(t, filepath.Join(goRoot, manifest.TemporaryName), "the temporary file is pruned all the same")

	code, _, stderr = generate(t.Context(), spec, "--project", project, "--diagnostics-format", "json")
	require.Equal(t, 0, code, stderr)
	var report map[string]any
	require.NoError(t, json.Unmarshal([]byte(stderr), &report), "the JSON report is the one thing written:\n%s", stderr)
	assert.NotContains(t, stderr, " written, ")
}

// recordInterruptedWrite leaves at root what a write of path interrupted
// after making its temporary file leaves: a file at the temporary name beside
// it, and a write journal recording the digest path holds.
func recordInterruptedWrite(t *testing.T, root, path string) {
	t.Helper()
	held, err := os.ReadFile(filepath.Join(root, path))
	require.NoError(t, err)
	pending, err := manifest.EncodeJournal(manifest.WriteJournal{
		SchemaVersion: manifest.SchemaVersion, Target: "go", FileDigests: map[string][]string{path: {manifest.Digest(held)}},
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, manifest.PendingName), pending, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, filepath.Dir(path), manifest.TemporaryName), []byte("half a wri"), 0o644))
}

// TestGenerate_ReportsAFailedApply holds a root that cannot be written to exit
// 2 naming it and the target after it, the root before it written and its
// summary line among the findings'. The root lies where no directory can be
// made, which planning reads as an absent root, and so as a first generation.
func TestGenerate_ReportsAFailedApply(t *testing.T) {
	registering(t, writingTarget("a", tsFiles), writingTarget("b", tsFiles), writingTarget("c", tsFiles))
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	directory, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	unwritable := "/proc/morphic-generate-test/b"
	raw, err := json.Marshal(map[string]any{"version": 1, "planPolicy": map[string]any{"version": 1}, "targets": map[string]any{
		"a": map[string]any{"output": "sdk/a", "options": map[string]any{}},
		"b": map[string]any{"output": unwritable, "options": map[string]any{}},
		"c": map[string]any{"output": "sdk/c", "options": map[string]any{}},
	}})
	require.NoError(t, err)
	project := filepath.Join(directory, "morphic.json")
	require.NoError(t, os.WriteFile(project, raw, 0o644))

	code, _, stderr := generate(t.Context(), spec, "--project", project)
	assert.Equal(t, exitFailure, code, stderr)
	assert.Contains(t, stderr, fmt.Sprintf(`morphic: apply "b" under %q: `, unwritable))
	assert.True(t, strings.HasSuffix(stderr, "; not reached: \"c\"\n"), stderr)
	assert.NotContains(t, stderr, "may be part-written", "the reason names the root already")
	assert.Contains(t, stderr, "a: 1 written, 0 pruned, 0 preserved (modified), under ")
	generatedTree(t, filepath.Join(directory, "sdk", "a"), tsFiles)
	assert.NoDirExists(t, filepath.Join(directory, "sdk", "c"), "the roots after the one that failed are left as they were")
}

// interruptedAt returns a context that ends as SIGINT ends the CLI's once it
// has been checked left times.
func interruptedAt(t *testing.T, left int) *ctxtest.Countdown {
	t.Helper()
	ctx, cancel := context.WithCancelCause(t.Context())
	t.Cleanup(func() { cancel(nil) })
	return &ctxtest.Countdown{Context: ctx, Left: left, OnCancel: func() { cancel(errInterrupted) }}
}

// TestGenerate_StopsAtASignalAndTheNextRunRecovers stops a run at every check
// of its context in turn, as a signal would, in both formats. Each exits 2 and
// says it stopped once, on its last line, with no more than is so: nothing of
// the roots before the first write, the root it stopped in and the target it
// did not reach during one's writes, and that target alone between two. The
// next run leaves every root whole and a third finds nothing to write.
func TestGenerate_StopsAtASignalAndTheNextRunRecovers(t *testing.T) {
	registering(t, writingTarget("go", goFiles), writingTarget("ts", tsFiles))
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	const before, inGo, between, inTS = "before the writes", "in the first root", "between the roots", "in the last root"
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			counted := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 30}
			probeProject, _ := projectWith(t, "go", "ts")
			probeCode, _, probeStderr := generate(counted, spec, "--project", probeProject, "--diagnostics-format", format)
			require.Equal(t, 0, probeCode, probeStderr)

			var stops []string
			for left := range counted.Calls {
				project, directory := projectWith(t, "go", "ts")
				goRoot, tsRoot := filepath.Join(directory, "sdk", "go"), filepath.Join(directory, "sdk", "ts")
				code, _, stderr := generate(interruptedAt(t, left), spec, "--project", project, "--diagnostics-format", format)
				if code == 0 {
					// The stop came once every write was done, at the run's last check.
					generatedTree(t, goRoot, goFiles)
					generatedTree(t, tsRoot, tsFiles)
					continue
				}
				require.Equal(t, exitFailure, code, "stopped at check %d: %s", left, stderr)
				require.Equal(t, 1, strings.Count(stderr, "morphic: "), "stopped at check %d: %s", left, stderr)
				signalNamed := strings.TrimSuffix(stoppedByInterrupt, "\n")
				where, named := map[string]string{
					signalNamed: before,
					signalNamed + partWritten("go", goRoot) + `; not reached: "ts"`: inGo,
					signalNamed + `; not reached: "ts"`:                             between,
					signalNamed + partWritten("ts", tsRoot):                         inTS,
				}[lastLine(stderr)]
				require.True(t, named, "stopped at check %d: %s", left, stderr)
				stops = append(stops, where)
				if where == before {
					require.Nil(t, tree(t, filepath.Dir(goRoot)), "stopped at check %d", left)
					continue
				}
				if where == inGo || where == between {
					assert.Nil(t, tree(t, tsRoot), "stopped at check %d, ts not reached", left)
				}
				if where == between || where == inTS {
					generatedTree(t, goRoot, goFiles)
				}

				code, _, stderr = generate(t.Context(), spec, "--project", project)
				require.Equal(t, 0, code, "the run after a stop at check %d: %s", left, stderr)
				generatedTree(t, goRoot, goFiles)
				generatedTree(t, tsRoot, tsFiles)
				code, _, stderr = generate(t.Context(), spec, "--project", project)
				require.Equal(t, 0, code, stderr)
				assert.Contains(t, stderr, "go: 0 written, 0 pruned, 0 preserved (modified), under ", "stopped at check %d", left)
				assert.Contains(t, stderr, "ts: 0 written, 0 pruned, 0 preserved (modified), under ", "stopped at check %d", left)
			}
			assert.Equal(t, []string{before, inGo, between, inTS}, slices.Compact(stops), "a stop falls in each, in turn")
		})
	}
}

// TestGenerate_AStopDuringItsFindingsWritesNothing stops a run as its findings
// are written, before its first write, in both formats: it finishes them, says
// the signal alone, as a stopped compile does, and writes to no root.
func TestGenerate_AStopDuringItsFindingsWritesNothing(t *testing.T) {
	registering(t, writingTarget("go", goFiles), writingTarget("ts", tsFiles))
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			project, directory := projectWith(t, "go", "ts")
			ctx, cancel := context.WithCancelCause(t.Context())
			stderr := &cancelOnWrite{cancel: cancel}

			code := run(ctx, []string{"generate", spec, "--project", project, "--diagnostics-format", format}, io.Discard, stderr)
			assert.Equal(t, exitFailure, code)
			findings, saysStopped := strings.CutSuffix(stderr.buf.String(), stoppedByInterrupt)
			require.True(t, saysStopped, "stderr: %s", &stderr.buf)
			assert.Equal(t, 2, strings.Count(findings, "engine/manifest-absent"), "the findings under way are finished")
			assert.Nil(t, tree(t, filepath.Join(directory, "sdk")), "no root is written")
		})
	}
}

// TestGenerate_AStopDuringTheFindingsOfAFailedRunComesTooLate stops a run its
// verdict failed as its findings are written, its last output, in both formats:
// it ends as the same run no signal reached does, whether the compile failed it
// or the plan of a write did.
func TestGenerate_AStopDuringTheFindingsOfAFailedRunComesTooLate(t *testing.T) {
	registering(t, writingTarget("go", goFiles))
	for _, format := range []string{"text", "json"} {
		for name, spec := range map[string]string{"the compile's": unresolvedRefSpec, "a write's plan's": testspec.OpenAPI31Ping} {
			t.Run(name+" findings in "+format, func(t *testing.T) {
				project, directory := projectWith(t, "go")
				owned := filepath.Join(directory, "sdk", "go", "client.go")
				require.NoError(t, os.MkdirAll(filepath.Dir(owned), 0o755))
				require.NoError(t, os.WriteFile(owned, []byte("package mine\n"), 0o644))
				arguments := []string{"generate", writeFile(t, "spec.yaml", spec), "--project", project, "--diagnostics-format", format}
				var want bytes.Buffer
				require.Equal(t, exitFindings, run(t.Context(), arguments, io.Discard, &want), "unsignalled: %s", &want)

				ctx, cancel := context.WithCancelCause(t.Context())
				stderr := &cancelOnWrite{cancel: cancel}
				code := run(ctx, arguments, io.Discard, stderr)
				require.ErrorIs(t, context.Cause(ctx), errInterrupted, "the signal came")
				assert.Equal(t, exitFindings, code)
				assert.Equal(t, want.String(), stderr.buf.String())
				assert.Equal(t, map[string]string{"client.go": "package mine\n"}, tree(t, filepath.Dir(owned)))
			})
		}
	}
}

// partWritten is what the line of a run stopped while it wrote the root of the
// target keyed key says of that root.
func partWritten(key, root string) string {
	return fmt.Sprintf("; %q may be part-written under %s, and the next run that writes it recovers it", key, pathfmt.Quote(root))
}

// TestGenerate_NamesTheTargetsItDidNotReach holds the line of a stopped run to
// the targets after the last root written, in key order: the first
// maxNotReached by name, the ten docs/cli.md states, and the rest counted. The
// stop comes as the first root's summary line is written.
func TestGenerate_NamesTheTargetsItDidNotReach(t *testing.T) {
	require.Equal(t, 10, maxNotReached, "docs/cli.md says the first ten are named")
	const count = maxNotReached + 2
	keys, targets, quoted := make([]emitters.TargetKey, count), make([]emitters.Emitter, count), make([]string, count)
	for index := range count {
		keys[index] = emitters.TargetKey(fmt.Sprintf("t%02d", index))
		targets[index], quoted[index] = writingTarget(keys[index], tsFiles), strconv.Quote(string(keys[index]))
	}
	registering(t, targets...)
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	for _, tc := range []struct {
		name  string
		after int
		want  string
	}{
		{"one", 1, `"t01"`},
		{"as many as are named", maxNotReached, strings.Join(quoted[1:maxNotReached+1], ", ")},
		{"more than are named", maxNotReached + 1, strings.Join(quoted[1:maxNotReached+1], ", ") + " and 1 more"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, directory := projectWith(t, keys[:1+tc.after]...)
			ctx, cancel := context.WithCancelCause(t.Context())
			stderr := &cancelOnWrite{cancel: cancel, of: "t00: 1 written, "}

			code := run(ctx, []string{"generate", spec, "--project", project}, io.Discard, stderr)
			assert.Equal(t, exitFailure, code)
			assert.Equal(t, strings.TrimSuffix(stoppedByInterrupt, "\n")+"; not reached: "+tc.want, lastLine(stderr.buf.String()))
			assert.Equal(t, []string{"t00"}, namesIn(t, filepath.Join(directory, "sdk")), "no root after the first was reached")
		})
	}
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
