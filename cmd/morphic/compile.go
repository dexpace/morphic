// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/engine/irwrite"
	"github.com/dexpace/morphic/engine/report"
	"github.com/dexpace/morphic/ir"
)

// newEngine constructs the pipeline engine. It is a package var so tests can
// inject a construction failure — the real engine.New registers exactly one
// compiler into a fresh registry, so neither of Register's failure modes (no
// formats reported, a format collision) can actually fire — and a stub engine
// that returns a nil Document. A stub is handed what the flags asked for, so it
// can compose with them.
var newEngine = engine.New

// compileLong is compile's description. cobra prints it as written, so it is
// wrapped by hand.
const compileLong = `Lower an API spec into Morphic IR JSON on stdout, and write diagnostics to
stderr. Output to stdout is indented for reading; a file written with --output
is compact unless --pretty asks for the indented form.

--explain reports what compiling produced at one source coordinate — the type
node the document holds there, the coordinates beneath it that hold one, each
construct kept verbatim under Unmodeled at or beneath it with the node keeping
it and why, and the diagnostics stamped at it — instead of writing the
document. A pass may replace or remove a node the compiler made, which
--disable-pass shows. The coordinate is a JSON Pointer, so '' is the whole
document. It writes no file, so it cannot be combined with --output.

--disable-pass turns off one IR pass by name, and may be repeated. A name no
pass carries is refused (exit 2) with the names that exist.

--verify holds the document the compiler returns, and each pass's, to the IR's
structural invariants, the diagnostics each stage reports with it, and each
pass to leaving its input as it found it. The first stage to break one ends the
run (exit 2) with every invariant it broke. It is for developing a compiler or
a pass, and slows the run.

--cache-dir keeps each document in the directory it names, and answers a later
run from there when nothing the document depends on has changed: this build,
the spec and every document it reads, the settings, the passes, and the working
directory. The output and the exit status are the same either way. A cache
that cannot be used costs the time and a warning on stderr, and a --verify run
does not use it, as it exists to run the stages.

--triage reads a JSON file of rules, each naming one diagnostic code exactly:
a rule overrides the code's severity, everywhere or at one place, or suppresses
diagnostics at one place, which then fail the run at no --fail-on. docs/cli.md
gives the file's form. A rule no diagnostic matched is named after the
findings.

The findings go to stderr as text unless --diagnostics-format json asks for one
JSON report of the verdict and every finding, beside the rule each met. Text
writes each finding one per line, but for each code and severity only the first
--diagnostics-limit, 3 unless given and 0 for every one, and only those at or
above --min-severity, info unless given; it then counts what it did not write,
and a finding a rule suppressed is only counted.

--compiler-option passes a setting to the compiler the spec selects, which
names and validates its own options; morphic itself knows none of them. The
OpenAPI compiler's are listed in docs/cli.md.

A -- argument ends flag parsing: every argument after it is an operand, even one
that begins with a dash, which is how a spec file named like a flag is passed.

Exit status is 0 when nothing reaches --fail-on, 1 when something does or the
spec lowered to no document at all, and 2 for a misuse, an I/O error, a
compiler or pass that broke its contract, or a run a signal stopped.

--output replaces a file through a temporary file beside it, renamed into
place, so the file's directory must take a new one. A FIFO or a character
device, such as /dev/null, is written as stdout is, but for a FIFO no process
reads, which is refused rather than waited for.

SIGINT, SIGTERM or SIGHUP stops the run, which then writes no document: a file
--output names keeps its previous content, its temporary file removed. One
that comes once the document is being written to stdout or to a FIFO or
device, or moved into place, once an --explain report has begun, or, for a spec
that lowered to no document, once the compile is over, is too late to stop the
run, which finishes as though it had not come. Another signal while the run is
stopping changes nothing.`

// compileExample is compile's examples, indented as cobra's help indents a
// section.
const compileExample = `  # IR JSON to stdout
  morphic compile openapi.yaml

  # ...or to a file
  morphic compile openapi.yaml -o api.ir.json

  # what compiling produced at one source coordinate
  morphic compile openapi.yaml --explain /components/schemas/Pet

  # pass settings to the compiler the spec selects
  morphic compile openapi.yaml --compiler-option grouping=path-prefix \
    --compiler-option overlay=patch.yaml`

// newCompileCmd builds the compile subcommand.
func newCompileCmd() *cobra.Command {
	var opts compileOptions
	cmd := &cobra.Command{
		Use:     "compile <spec-file>",
		Short:   "lower an API spec into Morphic IR JSON",
		Long:    withFormats(compileLong),
		Example: compileExample,
		Args:    compileArgs(&opts),
		RunE: func(cmd *cobra.Command, args []string) error {
			return compileSpec(cmd, args[0], opts)
		},
		ValidArgsFunction: completeSpecFile,
	}

	flags := cmd.Flags()
	bindSpecFlags(flags, &opts.specOptions)
	flags.StringVarP(&opts.outPath, "output", "o", "", "write IR JSON to this file instead of stdout")
	flags.Lookup("output").Annotations = map[string][]string{cobra.BashCompFilenameExt: {"json"}}
	flags.Var(parsed(&opts.explain, "pointer", verbatim[jsontext.Pointer]), "explain",
		"report what compiling produced at this pointer instead of the IR; '' is the whole document")
	flags.BoolVar(&opts.pretty, "pretty", false,
		"indent the IR JSON --output writes; stdout is indented either way")
	return cmd
}

// specOptions holds what the shared pipeline runner reads, parsed by the flags
// every spec-taking command defines. validate and generate run compile's
// pipeline without emitting the IR document, so all three configure that
// pipeline the same way: a spec that needs an option to compile needs it to be
// validated or generated as it will be compiled.
type specOptions struct {
	failOn     engine.FailThreshold
	verify     bool
	disable    []string
	settings   compilerSettings
	cacheDir   string
	triagePath string
	format     diagnosticsFormat
	// minSeverity is the least severity a finding is written one per line at,
	// and limit how many of one code and severity are, 0 for every one, in the
	// text format; the rest are counted.
	minSeverity ir.Severity
	limit       int
}

// compileOptions holds the values compile's flags parse into.
type compileOptions struct {
	specOptions
	outPath string
	// explain is --explain's value. The empty pointer names the whole document,
	// so whether the flag was given is read off the flag set.
	explain jsontext.Pointer
	pretty  bool
}

// bindSpecFlags registers the flags every spec-taking command shares onto fs.
// Sharing the registration is what keeps their spellings, defaults and help
// text identical across commands rather than identical-looking.
func bindSpecFlags(fs *pflag.FlagSet, opts *specOptions) {
	opts.settings, opts.failOn = compilerSettings{}, engine.FailOnError
	opts.format, opts.minSeverity, opts.limit = formatText, ir.SeverityInfo, defaultDiagLimit

	fs.Var(parsed(&opts.failOn, "threshold", engine.ParseFailThreshold), "fail-on",
		"exit 1 on a finding at or above this severity that no --triage rule suppressed: error, warning or info; none exits 1 only when the spec lowered to no document")
	fs.Var(repeated(&opts.disable, "name"), "disable-pass",
		"turn off the IR pass with this name (repeatable)")
	fs.BoolVar(&opts.verify, "verify", false,
		"check the IR each stage returns against the IR's invariants, and that no pass changes its input; for developing a stage, and slow")
	fs.Var(flagValue{typeName: "key=value", render: func() string { return "" }, set: opts.settings.set}, "compiler-option",
		"set one key=value option on the compiler the spec selects (repeatable)")
	fs.StringVar(&opts.cacheDir, "cache-dir", "",
		"keep compiled documents in this directory, and reuse one while nothing it depends on has changed")
	fs.Lookup("cache-dir").Annotations = map[string][]string{cobra.BashCompSubdirsInDir: {}}
	fs.StringVar(&opts.triagePath, "triage", "",
		"override severity or suppress diagnostics by code and place, as the rules this JSON file lists say")
	fs.Lookup("triage").Annotations = map[string][]string{cobra.BashCompFilenameExt: {"json"}}
	fs.Var(parsed(&opts.format, "format", parseFormat), "diagnostics-format",
		"write the findings to stderr as text, for a person, or as one JSON report, for a program")
	fs.Var(parsed(&opts.minSeverity, "severity", parseSeverity), "min-severity",
		"in text, write each finding at or above this severity, error, warning or info, and count the rest")
	fs.Var(parsed(&opts.limit, "count", parseCount), "diagnostics-limit",
		"in text, write this many findings of one code and severity, and count the rest; 0 writes every one")
}

// completeSpecFile offers spec files, by extension, for the one operand every
// spec-taking command takes, and nothing for a second.
func completeSpecFile(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return []cobra.Completion{"yaml", "yml", "json"}, cobra.ShellCompDirectiveFilterFileExt
}

// compileArgs checks compile's arguments: what every spec-taking command takes,
// then that --explain is not asked to write a file. --explain reports instead of
// writing the document, so --output would be accepted and ignored, with an exit
// status that says it worked.
func compileArgs(opts *compileOptions) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := specArgs(cmd, args); err != nil {
			return err
		}
		if cmd.Flags().Changed("explain") && opts.outPath != "" {
			return misuse(cmd, "--explain writes no document, so --output has nothing to write")
		}
		return nil
	}
}

// specArgs checks what every spec-taking command takes once its flags are
// parsed: exactly one spec file, and no text option beside --diagnostics-format
// json, which would be accepted and ignored. The command's own name is in the
// message, so a misuse names what was typed. No flag's value is checked here:
// each refuses a bad one as it is set, and which pass names exist is the
// engine's to say.
func specArgs(cmd *cobra.Command, args []string) error {
	if len(args) != 1 {
		return misuse(cmd, cmd.Name()+" requires exactly one spec file")
	}
	fs := cmd.Flags()
	if fs.Lookup("diagnostics-format").Value.String() != string(formatJSON) {
		return nil
	}
	for _, name := range []string{"min-severity", "diagnostics-limit"} {
		if fs.Changed(name) {
			return misuse(cmd, "--diagnostics-format json writes every finding, so --"+name+" has nothing to withhold")
		}
	}
	return nil
}

// runPipeline runs the engine over specPath under ctx and renders every
// finding the run produced to stderr, in the format opts names. A non-nil
// request also generates what it names, read after the triage file and the
// cache.
//
// A non-nil err ends the run with its exit code: 2 when the run could not
// happen, a file or the engine refused, the run failed or was cancelled, and a
// refused diagnostics write as writeFailureExit says. Otherwise code is the
// exit code the engine's verdict calls for, and res holds the document, or is
// nil when the spec lowered to none.
func runPipeline(
	ctx context.Context, specPath string, opts specOptions, request *generateRequest, stderr io.Writer,
) (res *engine.Result, code int, err error) {
	rules, err := readTriage(ctx, opts.triagePath)
	if err != nil {
		return nil, 0, failure(err)
	}
	cached, warning, err := cacheOptions(ctx, opts.cacheDir)
	if err != nil {
		return nil, 0, failure(err)
	}
	// A JSON report is the one thing written to stderr, so it carries the
	// warnings text writes as lines of their own; a run that ends before its
	// report writes them as text does.
	var held []error
	switch {
	case warning == nil:
	case opts.format == formatJSON:
		held = append(held, warning)
	default:
		warnCache(stderr, warning)
	}
	runOptions, err := withProjectTargets(ctx, request, engine.RunOptions{
		TextCompilerOptions: opts.settings,
		DisablePasses:       opts.disable,
		FailOn:              opts.failOn,
		Verify:              opts.verify,
		Triage:              rules,
	})
	if err != nil {
		warnAll(stderr, held)
		return nil, 0, err
	}
	eng, err := newEngine(cached...)
	if err != nil {
		warnAll(stderr, held)
		return nil, 0, failure(err)
	}

	res, err = eng.Run(ctx, specPath, runOptions)
	if err != nil {
		warnAll(stderr, held)
		return nil, 0, failure(err)
	}

	if res.Failed {
		code = exitFindings
	}
	if err := writeDiagnostics(stderr, opts, res, held); err != nil {
		return nil, 0, &exitError{code: writeFailureExit(code), err: fmt.Errorf("write diagnostics: %w", err)}
	}
	if res.Document == nil {
		return nil, code, nil
	}
	return res, code, nil
}

// compileSpec runs the pipeline over specPath, writes the IR document and its
// diagnostics, and returns the error that ends the run with its exit code.
func compileSpec(cmd *cobra.Command, specPath string, opts compileOptions) error {
	ctx := cmd.Context()
	res, code, err := runPipeline(ctx, specPath, opts.specOptions, nil, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	if res == nil {
		return exitWith(code)
	}

	if cmd.Flags().Changed("explain") {
		explanation := report.Explain(res.Document, res.Diagnostics, opts.explain)
		// The writers check ctx before the document's first byte, and this is
		// the same check for the report: a stop that came while the
		// diagnostics were being written, or since, leaves none of it written.
		if err := ctx.Err(); err != nil {
			return failure(err)
		}
		if err := report.WriteExplanation(cmd.OutOrStdout(), explanation); err != nil {
			return &exitError{code: writeFailureExit(code), err: fmt.Errorf("write explanation: %w", err)}
		}
		return exitWith(code)
	}
	if err := writeCompiled(ctx, opts, cmd.OutOrStdout(), res.Document); err != nil {
		return &exitError{code: writeFailureExit(code), err: err}
	}
	return exitWith(code)
}

// writeFailureExit returns the exit code for a run whose diagnostics earned
// code and whose output then could not be written.
//
// A failed write does not overwrite a non-zero code. Whether a destination can
// be written is a property of the destination (a read-only directory refuses
// irwrite.WriteDocumentFile's temporary file, and a FIFO no process reads is
// refused), not of the spec, so the verdict on the spec keeps the exit code and
// 2 is left for runs that failed for a reason outside the spec.
func writeFailureExit(code int) int {
	if code != 0 {
		return code
	}
	return exitFailure
}

// writeCompiled writes doc's IR JSON to opts.outPath, or to stdout when it is
// empty, until ctx is done. Stdout is indented because a person is reading it;
// a file is compact unless --pretty asks for the indented form.
func writeCompiled(ctx context.Context, opts compileOptions, stdout io.Writer, doc *ir.Document) error {
	if opts.outPath == "" {
		return irwrite.WriteDocument(ctx, stdout, doc, irwrite.Indented)
	}
	layout := irwrite.Compact
	if opts.pretty {
		layout = irwrite.Indented
	}
	return irwrite.WriteDocumentFile(ctx, opts.outPath, doc, layout)
}
