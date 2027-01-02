// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/pathfmt"
)

// generateLong is generate's description, wrapped by hand — see compileLong.
const generateLong = `Lower an API spec and generate the targets a project configures, writing each
target's files under its output root and the findings to stderr.

--project names the project file: each target's output root and options, and
the plan's policy. It is required. --target names a target to generate, which
the project must configure, and may be repeated, though not with one key
twice; with none, every target the project configures is generated. Every
target is configured before the spec is read, so a project file that cannot be
read, a key no target has or the project does not configure, and options a
target refuses are each refused (exit 2) with the spec unread.

The findings are compile's, with what the targets and reconciling their writes
report evaluated beside them under one verdict. A run that verdict does not
fail writes each target's root, in byte order of key, and in text follows the
findings with one line per target saying what it wrote, pruned and preserved,
and where, or that an error reported for it left its output root unchanged. A
run it fails writes nothing.

--fail-on, --triage, --diagnostics-format, --min-severity, --diagnostics-limit,
--disable-pass, --verify, --compiler-option and --cache-dir are compile's.

Exit status is 0 when every root's changeset was applied, including a root left
unchanged for an error whose effective severity is below --fail-on; 1 when a
finding reaches --fail-on or the spec lowered to no document; and 2 for a
misuse, an I/O error, a root that could not be written, a compiler, pass or
target that broke its contract, or a run a signal stopped.

SIGINT, SIGTERM or SIGHUP stops the run. Once the writes have begun it stops
them at the next operation: a root it stopped in recovers on the next run
that writes it, and the roots after it are left unchanged. The error names that
root and the targets not reached. One that comes once the findings of a run
they fail are being written, after which it writes nothing, is too late to stop
the run, which finishes as though it had not come.`

// generateExample is generate's examples — see compileExample.
const generateExample = `  # every target the project configures
  morphic generate openapi.yaml --project morphic.json

  # one of them
  morphic generate openapi.yaml --project morphic.json --target go`

// generateOptions holds the values generate's flags parse into.
type generateOptions struct {
	specOptions

	projectPath string
	targets     []string
}

// generateRequest is what generate hands the pipeline beside a spec's
// options: the project file and the targets --target names, in the order
// given, and the command a misuse names.
type generateRequest struct {
	projectPath, commandPath string
	targets                  []string
}

// newGenerateCmd builds the generate subcommand: validate's flags, and the
// project and the targets it generates.
func newGenerateCmd() *cobra.Command {
	var options generateOptions
	generateCommand := &cobra.Command{
		Use:     "generate <spec-file> --project <file>",
		Short:   "generate the targets a project configures from an API spec",
		Long:    withFormats(generateLong),
		Example: generateExample,
		Args:    generateArgs(&options),
		RunE: func(subcommand *cobra.Command, arguments []string) error {
			return generateSpec(subcommand, arguments[0], options)
		},
		ValidArgsFunction: completeSpecFile,
	}

	flags := generateCommand.Flags()
	bindSpecFlags(flags, &options.specOptions)
	flags.Var(parsed(&options.projectPath, "file", verbatim[string]), "project",
		"generate from this project file: each target's output root and options, and the plan's policy")
	flags.Lookup("project").Annotations = map[string][]string{cobra.BashCompFilenameExt: {"json"}}
	flags.Var(repeated(&options.targets, "key"), "target",
		"generate this target, which the project must configure (repeatable); every target it configures when none is given")
	// No key is completed until a built-in target gives one to complete, and a
	// file offered there would name no target. Registering fails only for a
	// flag this function did not define, a programmer's error.
	cobra.CheckErr(generateCommand.RegisterFlagCompletionFunc("target", cobra.NoFileCompletions))
	return generateCommand
}

// generateArgs checks generate's arguments: what every spec-taking command
// takes, then that --project names the project to generate from.
func generateArgs(options *generateOptions) cobra.PositionalArgs {
	return func(subcommand *cobra.Command, arguments []string) error {
		if err := specArgs(subcommand, arguments); err != nil {
			return err
		}
		if options.projectPath == "" {
			return misuse(subcommand, "generate requires --project, the project file naming each target's output root and options")
		}
		return nil
	}
}

// generateSpec runs the pipeline over specPath for the targets the project
// configures, then writes each target's root the run reconciled, and returns
// the error that ends the run with its exit code. A run its verdict failed has
// no changesets, so it writes nothing.
func generateSpec(subcommand *cobra.Command, specPath string, options generateOptions) error {
	ctx := subcommand.Context()
	request := &generateRequest{projectPath: options.projectPath, commandPath: subcommand.CommandPath(), targets: options.targets}
	result, code, err := runPipeline(ctx, specPath, options.specOptions, request, subcommand.ErrOrStderr())
	if err != nil {
		return err
	}
	if result == nil {
		return exitWith(code)
	}
	if err = applyChangesets(ctx, subcommand.ErrOrStderr(), options.format, result.Changesets); err != nil {
		return err
	}
	return exitWith(code)
}

// applyChangesets carries out each changeset, in order, under ctx, and in text
// follows each root written with its summary line. A changeset that fails, a
// stop among the ways, ends the writes with a partialWriteError: the roots
// before it stay written and those after it are left unchanged. ctx is asked
// before each changeset as well, so a stop between two of them is not taken
// for one in the second, and one before the first is a stop like any other.
func applyChangesets(ctx context.Context, stderr io.Writer, format diagnosticsFormat, changesets []filesync.Changeset) error {
	for index, changeset := range changesets {
		if err := ctx.Err(); err != nil {
			if index == 0 {
				return failure(err)
			}
			return failure(&partialWriteError{err: err, notReached: changesets[index:], isStop: true})
		}
		if err := filesync.Apply(ctx, changeset); err != nil {
			return failure(&partialWriteError{err: err, begun: &changeset, notReached: changesets[index+1:]})
		}
		if format == formatText {
			emitf(stderr, "%s\n", summaryLine(changeset))
		}
	}
	return nil
}

// maxNotReached bounds the targets a partialWriteError names as not reached,
// the rest counted.
const maxNotReached = 10

// partialWriteError is the error of a generate run whose writes ended, once
// they had begun, before every changeset was applied.
type partialWriteError struct {
	// err is why they ended: what an apply failed with, naming begun's target
	// and root, or, where isStop, what stopped the run, which names neither.
	err error
	// begun is the changeset whose apply err ended, nil where a stop came
	// between two, and notReached are the changesets after it.
	begun      *filesync.Changeset
	notReached []filesync.Changeset
	isStop     bool
}

// Error says why the writes ended and which targets they did not reach, and of
// a stop which root it came in. An apply can stop while it still reads the
// root, before its first operation there, and does not say so, so the root is
// said to be one the stop may have left part-written.
func (e *partialWriteError) Error() string {
	line := e.err.Error()
	if e.isStop && e.begun != nil {
		line += fmt.Sprintf("; %q may be part-written under %s, and the next run that writes it recovers it",
			e.begun.Target(), pathfmt.Quote(e.begun.Root()))
	}
	return line + e.targetsNotReached()
}

func (e *partialWriteError) Unwrap() error { return e.err }

// stoppedBy returns e as the error of a run that stop, what stopped it, ended:
// in place of err, which says of the stop only that it came.
func (e *partialWriteError) stoppedBy(stop error) error {
	return &partialWriteError{err: stop, begun: e.begun, notReached: e.notReached, isStop: true}
}

// targetsNotReached names, in key order, the targets whose roots the writes did
// not reach, or returns "" where there are none.
func (e *partialWriteError) targetsNotReached() string {
	if len(e.notReached) == 0 {
		return ""
	}
	var named []string
	for _, changeset := range e.notReached[:min(len(e.notReached), maxNotReached)] {
		named = append(named, strconv.Quote(string(changeset.Target())))
	}
	line := "; not reached: " + strings.Join(named, ", ")
	if more := len(e.notReached) - len(named); more > 0 {
		line += fmt.Sprintf(" and %d more", more)
	}
	return line
}

// summaryLine returns the line saying what changeset did under its root,
// quoted as the findings quote it so a root holding a line break stays on the
// line. A blocked changeset's says its output root was unchanged due to a
// reported error, since counts of nothing would read as a root already up to
// date.
func summaryLine(changeset filesync.Changeset) string {
	root := pathfmt.Quote(changeset.Root())
	if changeset.Blocked() {
		return fmt.Sprintf("%s: skipped (error reported), output root unchanged, under %s", changeset.Target(), root)
	}
	return fmt.Sprintf("%s: %d written, %d pruned, %d preserved (modified), under %s", changeset.Target(),
		len(changeset.WritePaths()), len(changeset.PrunePaths()), len(changeset.PreservedPaths()), root)
}

// withProjectTargets returns options with what request asks a run to generate:
// the project config its file holds, its upgrade report, and the targets,
// those --target names as given or, where it names none, every key the project
// configures in byte order. A nil request generates nothing. A project file
// the engine refuses, and one configuring no target where none is named, are
// errors ending the run before the spec is read.
func withProjectTargets(ctx context.Context, request *generateRequest, options engine.RunOptions) (engine.RunOptions, error) {
	if request == nil {
		return options, nil
	}
	projectConfig, report, err := engine.ReadProject(ctx, request.projectPath)
	if err != nil {
		return engine.RunOptions{}, failure(err)
	}
	targets := make([]emitters.TargetKey, len(request.targets))
	for index, named := range request.targets {
		targets[index] = emitters.TargetKey(named)
	}
	if len(targets) == 0 {
		targets = slices.Sorted(maps.Keys(projectConfig.Targets))
	}
	if len(targets) == 0 {
		return engine.RunOptions{}, &usageError{path: request.commandPath, err: fmt.Errorf(
			"the project file %q configures no target, and no --target names one", request.projectPath)}
	}
	options.Targets, options.Project, options.ProjectDiagnostics = targets, &projectConfig, report
	return options, nil
}
