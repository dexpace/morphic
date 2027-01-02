// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/engine/docloader"
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/engine/triage"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
	"github.com/dexpace/morphic/passes"
)

// RunOptions configures a single pipeline run.
//
// Compiler options arrive by one of two channels, never both.
// TypedCompilerOptions is a value of the compiler's own options type,
// forwarded as compilers.Options.FormatOptions by a caller that imports it.
// TextCompilerOptions is textual, for a caller (the CLI) that does not: each
// compiler decodes it into its own type. Every compiler asked to recognize the
// spec decodes it, as the settings bound that read too, but only the one that
// takes the spec is held to the result: its failure is an error, another's
// falls back to that compiler's defaults. See compilers.Registry.Detect.
type RunOptions struct {
	TypedCompilerOptions any               `json:"typedCompilerOptions,omitzero"`
	TextCompilerOptions  map[string]string `json:"textCompilerOptions,omitempty"`
	// DisablePasses names passes the run skips. A name none of the engine's
	// passes carries fails the run with ErrUnknownPass before the spec is read,
	// since ignoring a misspelt one would leave its pass running unseen.
	DisablePasses []string `json:"disablePasses,omitempty"`
	// FailOn is the threshold the run is evaluated at, FailOnError when empty,
	// and Result.Failed is the verdict. A value naming no threshold fails the
	// run with ErrUnknownFailThreshold before the spec is read.
	FailOn FailThreshold `json:"failOn,omitempty"`
	// Triage applies to the run's diagnostics before the verdict reads them
	// (triage.Ruleset.Apply), so a rule can override a code's severity or
	// suppress diagnostics at one place. A list triage.NewRuleset refuses fails
	// the run with an error wrapping triage.ErrInvalidRule before the spec is
	// read.
	Triage []triage.Rule `json:"triage,omitempty"`
	// Verify holds the document the compiler returns, and each pass's, to the
	// invariants ir/irverify states, with the diagnostics each stage reports, a
	// refusing compile's included, and each pass to leaving the document it was
	// handed as it found it. The first stage to break one fails the run with a
	// *VerifyError, or an error wrapping passes.ErrContract. It slows the run,
	// and ctx does not interrupt it, though a run cancelled meanwhile still
	// fails, so it is for developing a stage.
	Verify bool `json:"verify,omitzero"`
	// Targets names the targets the run generates, each of which Project must
	// configure (docs/emitters/contract/project.md). A run naming none is the
	// compile it was. Each is configured before the spec is read, so a key the
	// engine does not register, one Project does not configure and a
	// configuration a target refuses each fail the run then, as does Targets
	// beside no Project (ErrTargetsWithoutProject).
	//
	// It is left out of the options' JSON with the two fields below: a project
	// holds roots of one machine and each target's own configuration, and
	// targets read back without it would name what nothing configures.
	Targets []emitters.TargetKey `json:"-"`
	// Project is the project config the run generates from, as
	// engine.ReadProject reads it or a caller builds it in Go. A run validates
	// it whether or not it names a target.
	Project *project.Config `json:"-"`
	// ProjectDiagnostics is the project's upgrade report, as engine.ReadProject
	// returns it, which a run whose targets run reports and evaluates with its
	// own. It is refused beside no Project; where project.ValidateUpgradeReport
	// does not admit it; and, with a *VerifyError, where a diagnostic breaks
	// the IR's rules for diagnostics.
	ProjectDiagnostics []ir.Diagnostic `json:"-"`
}

// errOptionChannels reports both option channels set at once. Which one wins
// would be a precedence rule no caller can see the effect of, and a run
// configured two ways is a mistake in the caller rather than a case to resolve.
var errOptionChannels = errors.New(
	"engine: set TypedCompilerOptions or TextCompilerOptions, not both")

// errCompilerOptionsUnused reports compiler options given to a run no compiler
// takes part in. Ignoring them would leave the caller believing they shaped the
// result.
var errCompilerOptionsUnused = errors.New(
	"engine: RunDocument compiles nothing, so it takes no TypedCompilerOptions or TextCompilerOptions")

// Result is the outcome of a pipeline run. A nil Document alongside diagnostics
// is a legal outcome and the shape every refusal takes — a source no compiler
// claims, or one a compiler declined to lower.
//
// Diagnostics is the whole list for the run. A non-nil Document holds the
// compile's and the passes' diagnostics, which lead it; what a generating run
// adds after them never joins the document.
//
// Sources is what each Provenance.Source in Diagnostics indexes, NoSource
// aside, on every path: the Document's table, the refusing compiler's, or the
// spec alone when no compiler claimed it.
type Result struct {
	Document    *ir.Document           `json:"document,omitzero"`
	Diagnostics []ir.Diagnostic        `json:"diagnostics,omitempty"`
	Sources     []ir.SourceInfo        `json:"sources,omitempty"`
	Format      compilers.SourceFormat `json:"format"`
	// Findings is Diagnostics after RunOptions.Triage is applied, index for
	// index: what the verdict reads, and what a renderer shows.
	Findings []triage.Finding `json:"findings,omitempty"`
	// UnusedRules lists, in the order given, the rules of RunOptions.Triage
	// that matched no diagnostic on a run that ran all that reports their code
	// (docs/cli.md#triage): a rule that may have outlived the diagnostic it was
	// written for, or whose pass is off. A run that produced no document lists
	// none, and one that generated nothing, or not every target its project
	// configures, leaves out what only the rest would report. A target counts
	// as one it did not run where an error reported for it left its
	// changeset blocked (filesync.Changeset.Blocked).
	UnusedRules []triage.Rule `json:"unusedRules,omitempty"`
	// Failed is the engine's verdict: the run produced no document, or a
	// finding is at or above RunOptions.FailOn that no rule suppressed. A
	// failed run still returns what it produced, to inspect or persist. What
	// failing stops is building on it: the engine starts no target where the
	// compile's and the passes' findings fail the run, and a run that generated
	// and then failed hands back no Changesets.
	Failed bool `json:"failed,omitzero"`
	// CacheErr is why the engine's cache could not answer this run or keep what
	// it compiled. The run is otherwise whole: a cache never fails one.
	CacheErr error `json:"-"`
	// TargetOutputs holds what each target RunOptions.Targets names generated,
	// in byte order of key, on a run whose compile the threshold did not fail.
	TargetOutputs []emitters.TargetOutput `json:"-"`
	// Changesets holds one changeset of the writes and prunes under each
	// target's root, in the order of TargetOutputs, on a run not Failed, and
	// nil on one that is (docs/emitters/write-integrate.md). Nothing is written
	// until the caller hands each to filesync.Apply; a changeset that drew an
	// error holds nothing.
	Changesets []filesync.Changeset `json:"-"`
}

// Engine orchestrates the detect → compiler → passes → targets pipeline.
//
// An Engine is safe for concurrent use, and concurrent runs over one spec yield
// identical documents, not merely uncorrupted ones. Each run builds a fresh
// compilers.Source, so the state a compiler leaves on one (Source.Parsed) is
// never shared between runs. New finishes the registries and the pass list
// before the Engine exists, and a run only reads them. The rest is the purity
// of compilers, passes and targets: one holding mutable state breaks both.
//
// TestEngine_ConcurrentRunSharesOneEngine pins both over compiles and
// TestEngine_ConcurrentGeneratingRunsShareOneEngine over generating runs, the
// first only under -race.
type Engine struct {
	registry *compilers.Registry
	// targets holds the targets a run may name.
	targets *emitters.Registry
	// identity is the build a manifest records generating
	// (manifest.Inputs.MorphicBuild), read once in New.
	identity string
	passes   []namedPass
	// verifier is what a verified run holds each document to, fixed when the
	// engine is built.
	verifier verifier
	// cache is what runs are answered from and kept in, nil for none.
	cache *cacheBinding
	// locate places a spec's Path (Engine.located): docloader.ResolveFileLocation
	// outside a test.
	locate func(path string) (string, error)
	// under reads every document but the spec a run holds: nil, which reads
	// through docloader.Default, outside a test.
	under compilers.DocumentReader
}

// Compilers returns the built-in compilers, fresh values in registration order:
// the set New registers, for a caller that drives compilers without an Engine.
// Future compilers are added here and only here.
func Compilers() []compilers.Compiler {
	return []compilers.Compiler{openapi.New()}
}

// Option configures the Engine New builds. Options apply in order, so a later
// one setting what an earlier one set wins.
type Option func(*config)

// config is what New builds an Engine from: the built-in compilers and
// targets and the default passes, as the options leave them.
type config struct {
	compilers []compilers.Compiler
	emitters  []emitters.Emitter
	passes    []passes.Pass
	cache     *cacheBinding
}

// WithCompilers registers cs, in order, in place of the built-in compilers, for
// a test or an embedder composing a set of its own. The list is copied.
func WithCompilers(cs ...compilers.Compiler) Option {
	cs = slices.Clone(cs)
	return func(configValue *config) { configValue.compilers = cs }
}

// WithPasses runs ps, in order, in place of the default passes. An embedder
// adding a pass of its own composes the list from Passes, putting a transform
// after any pass whose output it acts on and before validate, as Passes orders
// its own. The list is copied, and an empty one runs no pass.
func WithPasses(ps ...passes.Pass) Option {
	ps = slices.Clone(ps)
	return func(configValue *config) { configValue.passes = ps }
}

// New builds an Engine registering every built-in compiler (Compilers) and
// target (Emitters) and running the default passes (Passes), unless opts say
// otherwise. A nil option, a compiler or target its registry refuses, and a
// pass list a run could not address by name (a nil, unnamed or panicking pass,
// two sharing a name) are each a Go error naming the position.
//
// An empty compiler set is refused too. A built engine cannot gain a compiler,
// so one with none could compile nothing and would report every source as
// unrecognized, blaming the document for the caller's misconfiguration.
func New(opts ...Option) (*Engine, error) {
	cfg := config{compilers: Compilers(), emitters: Emitters(), passes: Passes()}
	for i, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("engine: option %d is nil", i)
		}
		opt(&cfg)
	}
	if len(cfg.compilers) == 0 {
		return nil, errors.New("engine: no compilers; an engine with none can compile nothing")
	}

	reg := compilers.NewRegistry()
	for i, compiler := range cfg.compilers {
		if err := reg.Register(compiler); err != nil {
			return nil, fmt.Errorf("engine: register compiler %d: %w", i, err)
		}
	}
	targets, err := registerEmitters(cfg.emitters)
	if err != nil {
		return nil, err
	}
	boundPasses, err := bindPasses(cfg.passes)
	if err != nil {
		return nil, err
	}
	if cfg.cache != nil {
		if err := cfg.cache.check(); err != nil {
			return nil, err
		}
	}
	return &Engine{registry: reg, targets: targets, identity: readBuildIdentity(), passes: boundPasses, verifier: irverify.Verify,
		cache: cfg.cache, locate: docloader.ResolveFileLocation}, nil
}

// Run executes the pipeline for the spec file at specPath: read it once, no
// further than a compiler would (compilers.Registry.SourceLimit), compile it,
// run the passes opts.DisablePasses leaves on, evaluate the Result at
// opts.FailOn, and generate opts.Targets where that verdict passes, evaluating
// again. Other documents are read as RunMemorySpec reads them.
//
// A Go error is reserved for I/O, cancellation and programmer errors: an
// unreadable file, a cancelled ctx, a refused option or target, or a stage
// breaking its contract (compilers.ErrContract, passes.ErrContract,
// emitters.ErrContract). Everything wrong with the spec is a diagnostic. Calls
// may overlap; each owns the document it returns.
func (e *Engine) Run(ctx context.Context, specPath string, opts RunOptions) (*Result, error) {
	run, err := e.prepare(ctx, opts)
	if err != nil {
		return nil, err
	}
	limit, err := e.registry.SourceLimit(configuration(opts, docloader.Default{}))
	if err != nil {
		return nil, fmt.Errorf("engine: detect %q: %w", specPath, err)
	}
	data, err := docloader.ReadRegularFile(ctx, specPath, limit)
	if err != nil {
		return nil, fmt.Errorf("engine: read spec %q: %w", specPath, err)
	}
	return e.runSource(ctx, compilers.Source{Path: specPath, Data: data}, opts, run)
}

// RunMemorySpec executes Run's pipeline over a spec held in memory, such as an
// edited buffer. A reference or a setting naming spec.Path, lexically as
// docloader.Memory names a document, is served spec.Data. Every other
// document, another spelling of that file among them, is read from disk
// through docloader.Default, a reference's as far as the compiler's options
// let it go.
//
// An empty spec.Path, which the references resolve against, is a Go error.
// Source.Parsed is not read, and the bytes must not change during the run. It
// shares Run's other contracts.
func (e *Engine) RunMemorySpec(ctx context.Context, spec compilers.Source, opts RunOptions) (*Result, error) {
	run, err := e.prepare(ctx, opts)
	if err != nil {
		return nil, err
	}
	if spec.Path == "" {
		return nil, errors.New("engine: the spec has no Path, which its references are read against")
	}
	return e.runSource(ctx, compilers.Source{Path: spec.Path, Data: spec.Data}, opts, run)
}

// runSource runs the pipeline over spec, whose bytes it holds, located where
// its Path lies (Engine.located), and evaluates and generates as Run does. A
// reference or a setting naming spec.Path is served those bytes, as
// docloader.Memory names a document, so the run reads one spec even where a
// compiler asks for it again. Every other document is read from disk.
func (e *Engine) runSource(ctx context.Context, spec compilers.Source, opts RunOptions, run preparedRun) (*Result, error) {
	spec, err := e.located(spec)
	if err != nil {
		return nil, err
	}
	res, err := e.compileCached(ctx, spec, opts, docloader.MemoryWithFallback{Memory: specMemory(spec), Fallback: e.under}, run)
	if err != nil {
		return nil, err
	}
	return e.generate(ctx, res, run)
}

// located returns spec with its Location set where docloader.ResolveFileLocation
// places its Path, so the compile reads its references against the directory
// it lies in, and against no spelling of the working directory or of the Path.
// A Path it cannot place, as where the working directory cannot be named, is
// an error.
func (e *Engine) located(spec compilers.Source) (compilers.Source, error) {
	location, err := e.locate(spec.Path)
	if err != nil {
		return compilers.Source{}, fmt.Errorf("engine: locate spec %q: %w", spec.Path, err)
	}
	spec.Location = location
	return spec, nil
}

// specMemory returns a Memory serving spec at its path to the references, or
// nil for a path no document request can name, such as a file whose name reads
// as an opaque URI: no reference can name that spec either.
func specMemory(spec compilers.Source) *docloader.Memory {
	held, err := docloader.NewMemory([]compilers.Source{spec})
	if err != nil {
		return nil
	}
	return held
}

// RunMemorySources executes Run's pipeline over sources held in memory, and
// reads nothing else. The first source is the spec; every source is a document
// the spec's references, or a file a setting such as an overlay names, may
// name by its Path (docloader.Memory), so a spec split across files compiles
// with no file written. Source.Parsed is not read, and the bytes must not
// change while the run reads them.
//
// An empty list and two sources naming one document are Go errors: the run is
// misconfigured. It shares Run's other contracts.
func (e *Engine) RunMemorySources(ctx context.Context, sources []compilers.Source, opts RunOptions) (*Result, error) {
	run, err := e.prepare(ctx, opts)
	if err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return nil, errors.New("engine: no sources; the first is the spec to compile")
	}
	docs, err := docloader.NewMemory(sources)
	if err != nil {
		return nil, fmt.Errorf("engine: %w", err)
	}
	spec := compilers.Source{Path: sources[0].Path, Data: sources[0].Data}
	res, err := e.compileCached(ctx, spec, opts, docs, run)
	if err != nil {
		return nil, err
	}
	return e.generate(ctx, res, run)
}

// RunDocument runs the passes not named in opts.DisablePasses over doc, a
// document already compiled, then evaluates and generates as Run does. No
// compiler runs, so opts may name no compiler option and Result.Format is
// zero. Result.Diagnostics starts from doc's own diagnostics.
//
// doc is not modified. The Result's document may share any field of doc but
// Diagnostics, so neither may change while the other is read. Go errors: a nil
// doc, one whose IRVersion this build cannot read, one holding a diagnostic
// indexing none of its Sources, one breaking the IR's invariants under
// opts.Verify, and compiler options.
func (e *Engine) RunDocument(ctx context.Context, doc *ir.Document, opts RunOptions) (*Result, error) {
	run, err := e.prepare(ctx, opts)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, errors.New("engine: no document to run the passes over")
	}
	if opts.TypedCompilerOptions != nil || len(opts.TextCompilerOptions) > 0 {
		return nil, errCompilerOptionsUnused
	}
	// An unstamped document was never stamped by its producer, where a
	// mismatched one was paired with the wrong build (ir.CompatibleVersion).
	if doc.IRVersion == "" {
		return nil, fmt.Errorf("engine: document carries no IR version; this build reads %q", ir.IRVersion)
	}
	if !ir.CompatibleVersion(doc.IRVersion) {
		return nil, fmt.Errorf("engine: document IR version %q is not %q, the one this build reads",
			doc.IRVersion, ir.IRVersion)
	}
	// Its diagnostics join the Result as they are, and no compiler made them,
	// so they are held to the table here, as a compile's and a pass's are.
	if diagnostic, outside := ir.FirstOutsideTable(doc.Diagnostics, len(doc.Sources)); outside {
		return nil, fmt.Errorf("engine: document finding %s indexes source %d of %d",
			diagnostic.Code, diagnostic.Provenance.Source, len(doc.Sources))
	}
	// A cancelled run starts no step, and verifying the input, which reads no
	// context, is the first.
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("engine: stop before the passes: %w", err)
	}
	sum, err := run.verifyDocument("input document", nil, doc)
	if err != nil {
		return nil, err
	}
	out, found, err := run.runPasses(ctx, doc, sum)
	if err != nil {
		return nil, err
	}
	// The engine's own write, Diagnostics, goes into a copy, as no pass mutates
	// the document it is handed; a copy of the list keeps the Result from sharing
	// the caller's slice.
	out = withFindings(out, ir.MergeDiagnostics(slices.Clone(doc.Diagnostics), found))
	return e.generate(ctx, &Result{Document: out, Diagnostics: out.Diagnostics, Sources: out.Sources}, run)
}

// preparedRun is what a run needs once its options are checked: the passes it
// runs, in order, the rules its diagnostics are triaged by, the threshold it
// is evaluated at, the verifier it holds each stage to, if any, and what it
// generates.
type preparedRun struct {
	passes []namedPass
	rules  triage.Ruleset
	failOn threshold
	// verify is the verifier a verified run holds each document to, nil for a
	// run that does not verify.
	verify verifier
	// targetRun holds the targets the run generates, configured and validated.
	targetRun targetRun
}

// prepare checks what every entry point checks before it reads anything, and
// returns the preparedRun opts leave: the passes left on, the rules, the
// threshold and the targets, configured.
//
// An engine no constructor built and a nil ctx are the caller's mistake whatever
// the input says, and reporting the input first would send them to look at it;
// unchecked, each panics once the run uses it. A run configured two ways is
// wrong whatever the source, and refusing it here names the fields the caller
// set, where a compile's detection, refusing it too, would name the registry's.
func (e *Engine) prepare(ctx context.Context, opts RunOptions) (preparedRun, error) {
	if e == nil || e.registry == nil {
		return preparedRun{}, errors.New("engine: uninitialized; build one with New")
	}
	if ctx == nil {
		return preparedRun{}, errors.New("engine: nil context")
	}
	if opts.TypedCompilerOptions != nil && len(opts.TextCompilerOptions) > 0 {
		return preparedRun{}, errOptionChannels
	}

	enabled, err := e.enabledPasses(opts.DisablePasses)
	if err != nil {
		return preparedRun{}, err
	}
	failOn, err := opts.FailOn.resolve()
	if err != nil {
		return preparedRun{}, err
	}
	rules, err := triage.NewRuleset(opts.Triage)
	if err != nil {
		return preparedRun{}, fmt.Errorf("engine: %w", err)
	}
	generating, err := e.prepareGeneration(ctx, opts)
	if err != nil {
		return preparedRun{}, err
	}
	run := preparedRun{passes: enabled, rules: rules, failOn: failOn, targetRun: generating}
	if opts.Verify {
		run.verify = e.verifier
	}
	return run, nil
}

// compile runs the pipeline over source: detect, compile, then passes, each
// compiler configured by cfg. The Result it returns is not yet evaluated.
func (e *Engine) compile(ctx context.Context, source compilers.Source, cfg compilers.Configuration,
	run preparedRun,
) (*Result, error) {
	det, ok, err := e.registry.Detect(ctx, source, cfg)
	if err != nil {
		return nil, fmt.Errorf("engine: detect %q: %w", source.Path, err)
	}
	format := det.Recognition.Format
	if !ok {
		// Detection is handed the one source, which is the whole table its
		// diagnostics and the engine's own can index.
		table := []ir.SourceInfo{{Path: source.Path}}
		if err := run.verifyDiagnostics(fmt.Sprintf("detect %q", source.Path), compilers.ErrContract,
			det.Declined, table); err != nil {
			return nil, err
		}
		return &Result{Format: format, Diagnostics: e.undetected(format, det.Declined), Sources: table}, nil
	}
	// The detection hands the compile what recognizing the source parsed, and
	// holds what comes back to the compiler's contract, so a Result never carries
	// a diagnostic indexing no source or a document misnaming its input.
	out, err := det.Compile(ctx)
	if err != nil {
		return nil, fmt.Errorf("engine: compile %q: %w", source.Path, err)
	}
	stage := fmt.Sprintf("compile %q", source.Path)
	doc, compiled := out.Document, out.Diagnostics
	if doc == nil {
		if err := run.verifyDiagnostics(stage, compilers.ErrContract, compiled, out.Sources); err != nil {
			return nil, err
		}
		return &Result{Diagnostics: compiled, Format: format, Sources: out.Sources}, nil
	}
	// A verified run holds the document to the invariants before any pass reads
	// it, and every diagnostic of the compile's with it: those the compiler
	// returned beside the document are not on it yet.
	sum, err := run.verifyDocument(stage, compilers.ErrContract, doc)
	if err != nil {
		return nil, err
	}
	if err := run.verifyDiagnostics(stage, compilers.ErrContract, compiled, doc.Sources); err != nil {
		return nil, err
	}
	// Both channels end up carrying the whole list: the Result is what a caller
	// gates on, and the document is what gets persisted (golden snapshots, IR
	// diff, caches, emitters). The compiler's diagnostics, both of its channels
	// already merged by the detection, are taken before any pass runs, since the
	// passes' contract leaves Document.Diagnostics to the engine: a transform
	// that builds a fresh document cannot lose what the compiler stored on the
	// old one.
	doc, found, err := run.runPasses(ctx, doc, sum)
	if err != nil {
		return nil, err
	}
	// The write goes into a copy: the compiler may keep the document it returned,
	// and runs overlap.
	doc = withFindings(doc, ir.MergeDiagnostics(compiled, found))
	return &Result{Document: doc, Diagnostics: doc.Diagnostics, Sources: doc.Sources, Format: format}, nil
}

// undetected reports a source no registered compiler will take. None of the
// three cases is an I/O failure or a programmer error, so none may leave Run as
// a Go error, which the CLI would report as misuse of itself.
//
// A named format means a compiler recognized the source but this build does not
// carry the format, as with Swagger 2.0. Otherwise nothing recognized the
// bytes, and the declining compilers' own account of why is preferred, since
// the engine parses nothing and can say only that nobody claimed it.
func (e *Engine) undetected(format compilers.SourceFormat, declined []ir.Diagnostic) []ir.Diagnostic {
	if format.Name != "" {
		return []ir.Diagnostic{specProblem(CodeNoCompilerForFormat,
			"no compiler registered for format %s; %s", format, e.served())}
	}
	if len(declined) > 0 {
		return declined
	}
	return []ir.Diagnostic{specProblem(CodeUnrecognizedFormat,
		"unrecognized spec format; %s", e.served())}
}

// Formats returns every format e compiles, in compilers.Registry.Formats's
// order: what a caller names to say which specs this build reads.
func (e *Engine) Formats() []compilers.SourceFormat {
	return e.registry.Formats()
}

// served names the formats this build compiles, for a reader who has just been
// told theirs is not one of them. Naming what failed without naming what would
// have worked leaves the next step to guesswork, and the engine can answer it
// from its own registry without knowing what any of the names mean.
//
// New builds every Engine and refuses an empty compiler set, so there is
// always at least one format to name and the sentence never trails off.
func (e *Engine) served() string {
	formats := e.Formats()
	names := make([]string, 0, len(formats))
	for _, format := range formats {
		names = append(names, format.String())
	}
	return "this build compiles " + strings.Join(names, ", ")
}

// configuration returns what configures each compiler for a run under opts:
// the options in whichever channel opts sets them, and docs, which reads every
// document the compile reads beyond the spec. Each compiler is asked under
// them, because recognizing a source is a read of it that the caller's budgets
// bound as much as the compile's reads.
func configuration(opts RunOptions, docs compilers.DocumentReader) compilers.Configuration {
	return compilers.Configuration{
		FormatOptions: opts.TypedCompilerOptions,
		Settings:      compilers.OptionSet{Settings: opts.TextCompilerOptions},
		Reader:        docs,
	}
}
