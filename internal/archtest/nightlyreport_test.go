// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/internal/exectest"
	"github.com/dexpace/morphic/ir/irtest"
)

// reportScript returns the script of gate.yml's step that reports a nightly
// failure.
func reportScript(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(irtest.RepoRoot(t), ".github", "workflows", "gate.yml"))
	require.NoError(t, err)
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string `yaml:"name"`
				Run  string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &workflow))
	for _, job := range workflow.Jobs {
		for _, step := range job.Steps {
			if step.Name == "report the failure" {
				return step.Run
			}
		}
	}
	require.Fail(t, "gate.yml reports no failure")
	return ""
}

// TestNightlyReport_QuotesOnlyWhatFailed runs the script reporting a nightly
// failure over logs of the shapes go test writes, with a gh that keeps the body
// it is given, and holds each report to the lines of tests that did not pass: one
// that passed logs under -v as one that failed does, and one a timeout cut off
// has logged its failure and is named by no result.
func TestNightlyReport_QuotesOnlyWhatFailed(t *testing.T) {
	t.Parallel()
	const quoted = "What failed or did not finish, at most 100 lines; the run's log holds the rest:"
	for _, tc := range []struct {
		name, failed, log string
		says, omits       []string
	}{
		{name: "one test of a verbose run", failed: "interrupted", log: `=== RUN   TestA
=== RUN   TestA/one
=== PAUSE TestA/one
=== RUN   TestA/two
=== PAUSE TestA/two
=== CONT  TestA/one
=== CONT  TestA/two
    a_test.go:14: a run cut: 8 times
    a_test.go:16: a file is lost
=== NAME  TestA/one
    a_test.go:11: 12 sequences
--- FAIL: TestA (0.00s)
    --- PASS: TestA/one (0.00s)
    --- FAIL: TestA/two (0.00s)
FAIL
FAIL	example	0.002s
FAIL
interrupted: go test failed
`,
			says:  []string{quoted, "a_test.go:16: a file is lost", "--- FAIL: TestA (0.00s)", "interrupted: go test failed"},
			omits: []string{"12 sequences"}},
		{name: "a verbose run one test skipped", failed: "interrupted", log: `=== RUN   TestB
    a_test.go:23: 4 sequences
--- PASS: TestB (0.00s)
=== RUN   TestC
    a_test.go:25: swept with -full alone
--- SKIP: TestC (0.00s)
PASS
ok  	example	0.002s
interrupted: TestC did not run and pass
`,
			says:  []string{quoted, "interrupted: TestC did not run and pass"},
			omits: []string{"a_test.go"}},
		{name: "a verbose run past its timeout, a test passed last", failed: "interrupted", log: `=== RUN   TestA
=== PAUSE TestA
=== RUN   TestB
=== PAUSE TestB
=== CONT  TestA
    a_test.go:7: a file is lost
=== CONT  TestB
    a_test.go:16: 12 sequences
--- PASS: TestB (0.09s)
panic: test timed out after 3s
	running tests:
		TestA (3s)
FAIL	example	3.008s
FAIL
interrupted: go test failed
`,
			says:  []string{quoted, "a_test.go:7: a file is lost", "panic: test timed out after 3s"},
			omits: []string{"12 sequences"}},
		{name: "a verbose run past its timeout under one parent, which leaves no subtest a result", failed: "interrupted", log: `=== RUN   TestA
=== RUN   TestA/one
=== PAUSE TestA/one
=== RUN   TestA/two
=== PAUSE TestA/two
=== CONT  TestA/one
    a_test.go:11: 12 sequences
=== CONT  TestA/two
    a_test.go:16: a file is lost
panic: test timed out after 3s
	running tests:
		TestA/two (3s)
FAIL	example	3.008s
FAIL
interrupted: go test failed
`,
			says: []string{quoted, "12 sequences", "a_test.go:16: a file is lost", "panic: test timed out after 3s"}},
		{name: "a verbose run the step stopped", failed: "interrupted", log: "=== RUN   TestA\n    a_test.go:2: a file is lost\n",
			says: []string{quoted, "a_test.go:2: a file is lost"}},
		{name: "a run the step stopped before it said anything", failed: "interrupted", log: "=== RUN   TestA\n",
			says: []string{"Its output names no failure"}, omits: []string{quoted}},
		{name: "a run that is not verbose", failed: "cases", log: "--- FAIL: TestFull_A (0.00s)\n    a_test.go:4: a/b/c: lowers apart\nFAIL\n",
			says: []string{quoted, "a_test.go:4: a/b/c: lowers apart"}},
		{name: "no log", failed: "race", says: []string{"It failed before the suite ran"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			directory := t.TempDir()
			if tc.log != "" {
				require.NoError(t, os.WriteFile(filepath.Join(directory, tc.failed+".log"), []byte(tc.log), 0o600))
			}
			gh := "#!/bin/sh\nwhile [ $# -gt 0 ]; do [ \"$1\" = --body-file ] && cat \"$2\" >>reported; shift; done\n"
			require.NoError(t, os.WriteFile(filepath.Join(directory, "gh"), []byte(gh), 0o700)) //#nosec G306 -- a script the test runs
			outcomes := map[string]string{"race": "RACE", "cases": "CASES", "interrupted": "INTERRUPTED"}
			run := exectest.Command(t.Context(), t, []string{
				"PATH=" + directory + string(os.PathListSeparator) + os.Getenv("PATH"), "RUNNER_TEMP=" + directory, outcomes[tc.failed] + "=failure",
				"LAST=", "RUN_URL=", "GITHUB_REPOSITORY=", "GITHUB_REF_NAME=main", "GITHUB_SHA=0", "GITHUB_SERVER_URL=",
			}, "bash", "-e", "-c", reportScript(t))
			run.Dir = directory
			output, err := run.CombinedOutput()
			require.NoError(t, err, "%s", output)

			reported, err := os.ReadFile(filepath.Join(directory, "reported"))
			require.NoError(t, err)
			for _, said := range tc.says {
				assert.Contains(t, string(reported), said)
			}
			for _, omitted := range tc.omits {
				assert.NotContains(t, string(reported), omitted)
			}
		})
	}
}
