#!/usr/bin/env python3.14
# /// script
# requires-python = ">=3.14"
# ///
"""List the Go declarations a design rule counts, read from each file's syntax by go/parser.

Usage: python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py method-cap [-r REV] DIR TYPE...
       python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py phases [-r REV] DIR BUILD READ
       python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py names [-b BASE | -r REV --all] [--all] [PATH...]
       python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py shadows [-b BASE | -r REV --all] [--all] [DIR...]

method-cap prints each function, and each method of another type, in DIR's production files with a
parameter typed as TYPE or an alias of it, a pointer to it or an instance of it, named or not, and
how it reads TYPE's fields on that parameter: "own" (an embedded part named whole included), "from
<part>" (fields promoted from an embedded part alone, the shallowest as Go selects) or "no field".
Then a line per TYPE: its methods, the functions and other types' methods taking it and those
reading a field, and the sum of the methods and readers, which the method cap counts. A read
through a helper or a local copy is not seen, so the sum is a floor. phases prints DIR's free
functions, then each production file holding a function whose parameters' types name BUILD beside
one naming READ without BUILD. Both read DIR as it is at REV when given, else in the working tree.
names prints each one-letter name a declaration gives, bar a receiver, a type parameter, a for or
range statement's first variable, a parameter list's leading pair of one-letter names sharing a type
and t, b, f or m typed as a testing type. shadows prints each receiver, parameter, result and local
variable, constant or type a function or function literal declares under a package-level name its
file sees, with that declaration's kind and the function: a production file sees the production
files' names, an in-package test file those and its tests', an external test package its own.
Without --all, both read the .go files changed since the merge base with BASE (default origin/main)
under each PATH given, else everywhere, the working tree's changes and untracked files included,
and print the names on lines added there. With --all they print every name in each PATH, as it is
at REV when given. A path is read from the current directory and printed from the repository root.
Exit 0 when it ran, 2 when it cannot run.
"""

import argparse
import io
import os
import re
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

# The program the commands run, standard library only, written to a module of its own per run.
SCAN = r'''// Command scan lists the declarations a design rule reads, from each file's syntax alone.
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// maxEmbedding bounds the depth of embedded structs whose fields a selector may promote.
const maxEmbedding = 16

// maxAliases bounds the chain of aliases followed to the type they name.
const maxAliases = 16

// source is one parsed file.
type source struct {
	path string
	file *ast.File
}

func main() {
	if len(os.Args) < 2 {
		fail("usage: scan method-cap DIR TYPE... | phases DIR BUILD READ | names FILE... | shadows DIR...")
	}
	arguments := os.Args[2:]
	switch os.Args[1] {
	case "method-cap":
		if len(arguments) < 2 {
			fail("usage: scan method-cap DIR TYPE...")
		}
		methodCap(arguments[0], arguments[1:])
	case "phases":
		if len(arguments) != 3 {
			fail("usage: scan phases DIR BUILD READ")
		}
		phases(arguments[0], arguments[1], arguments[2])
	case "names":
		names(arguments)
	case "shadows":
		for _, directory := range arguments {
			shadows(directory)
		}
	default:
		fail("unknown command " + os.Args[1])
	}
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, "scan:", message)
	os.Exit(2)
}

// parseDirectory parses each .go file directly in directory, test files only when tests is set.
func parseDirectory(fileSet *token.FileSet, directory string, tests bool) []source {
	paths, err := filepath.Glob(filepath.Join(directory, "*.go"))
	if err != nil {
		fail(err.Error())
	}
	sort.Strings(paths)
	var sources []source
	for _, path := range paths {
		if !tests && strings.HasSuffix(path, "_test.go") {
			continue
		}
		sources = append(sources, parseFile(fileSet, path))
	}
	if len(sources) == 0 {
		fail("no Go file in " + directory)
	}
	return sources
}

func parseFile(fileSet *token.FileSet, path string) source {
	file, err := parser.ParseFile(fileSet, path, nil, parser.ParseComments)
	if err != nil {
		fail(err.Error())
	}
	return source{path: path, file: file}
}

// baseName is the name a type expression names, through pointers and instantiations.
func baseName(expression ast.Expr) string {
	switch typed := expression.(type) {
	case *ast.Ident:
		return typed.Name
	case *ast.StarExpr:
		return baseName(typed.X)
	case *ast.IndexExpr:
		return baseName(typed.X)
	case *ast.IndexListExpr:
		return baseName(typed.X)
	case *ast.SelectorExpr:
		return typed.Sel.Name
	case *ast.ParenExpr:
		return baseName(typed.X)
	default:
		return ""
	}
}

// localName is the name a parameter's type names when it is the type itself, a pointer to it or
// an instance of it, declared in the package; "" otherwise.
func localName(expression ast.Expr) string {
	switch typed := expression.(type) {
	case *ast.Ident:
		return typed.Name
	case *ast.StarExpr:
		return localName(typed.X)
	case *ast.IndexExpr:
		return localName(typed.X)
	case *ast.IndexListExpr:
		return localName(typed.X)
	case *ast.ParenExpr:
		return localName(typed.X)
	default:
		return ""
	}
}

// typeSpecs lists the type declarations the files hold.
func typeSpecs(sources []source) []*ast.TypeSpec {
	var specifications []*ast.TypeSpec
	for _, each := range sources {
		for _, declaration := range each.file.Decls {
			general, ok := declaration.(*ast.GenDecl)
			if !ok || general.Tok != token.TYPE {
				continue
			}
			for _, specification := range general.Specs {
				if typeSpec, ok := specification.(*ast.TypeSpec); ok {
					specifications = append(specifications, typeSpec)
				}
			}
		}
	}
	return specifications
}

// structs maps each struct type the files declare to its declaration.
func structs(sources []source) map[string]*ast.StructType {
	declared := map[string]*ast.StructType{}
	for _, typeSpec := range typeSpecs(sources) {
		if structType, ok := typeSpec.Type.(*ast.StructType); ok && !typeSpec.Assign.IsValid() {
			declared[typeSpec.Name.Name] = structType
		}
	}
	return declared
}

// spellings is the set of names the files give the named type: the name and each alias of it,
// through at most maxAliases aliases.
func spellings(sources []source, name string) map[string]bool {
	aliasOf := map[string]string{}
	for _, typeSpec := range typeSpecs(sources) {
		if typeSpec.Assign.IsValid() {
			aliasOf[typeSpec.Name.Name] = localName(typeSpec.Type)
		}
	}
	names := map[string]bool{name: true}
	for alias := range aliasOf {
		target := aliasOf[alias]
		for hop := 0; hop < maxAliases && target != name; hop++ {
			next, ok := aliasOf[target]
			if !ok {
				break
			}
			target = next
		}
		if target == name {
			names[alias] = true
		}
	}
	return names
}

// embedding is an embedded struct to read, and the part of the outer struct it is reached through.
type embedding struct {
	typeName string
	part     string
}

// fieldOwners maps each field a value of the named struct selects to "" for its own field, an
// embedded part named whole included, or to the embedded part it is promoted from. Embedded
// structs are read breadth first, so a field at a shallower depth wins, as Go selects; each struct
// is read once, at its shallowest depth, so a cycle of embeddings ends.
func fieldOwners(declared map[string]*ast.StructType, name string) map[string]string {
	owners := map[string]string{}
	structType, ok := declared[name]
	if !ok {
		return owners
	}
	var level []embedding
	for _, field := range structType.Fields.List {
		if len(field.Names) == 0 {
			part := baseName(field.Type)
			owners[part] = ""
			level = append(level, embedding{typeName: localName(field.Type), part: part})
			continue
		}
		for _, fieldName := range field.Names {
			owners[fieldName.Name] = ""
		}
	}
	read := map[string]bool{name: true}
	for depth := 1; depth <= maxEmbedding && len(level) > 0; depth++ {
		level = promote(declared, level, owners, read)
	}
	return owners
}

// promote gives each field of one depth's embedded structs, not selected at a shallower depth,
// the part it is reached through, and returns the next depth's embedded structs.
func promote(declared map[string]*ast.StructType, level []embedding, owners map[string]string, read map[string]bool) []embedding {
	found := map[string]string{}
	var next []embedding
	for _, current := range level {
		structType, ok := declared[current.typeName]
		if !ok || read[current.typeName] {
			continue
		}
		read[current.typeName] = true
		for _, field := range structType.Fields.List {
			if len(field.Names) == 0 {
				embedded := baseName(field.Type)
				if _, taken := found[embedded]; !taken {
					found[embedded] = current.part
				}
				next = append(next, embedding{typeName: localName(field.Type), part: current.part})
				continue
			}
			for _, fieldName := range field.Names {
				if _, taken := found[fieldName.Name]; !taken {
					found[fieldName.Name] = current.part
				}
			}
		}
	}
	for fieldName, part := range found {
		if _, taken := owners[fieldName]; !taken {
			owners[fieldName] = part
		}
	}
	return next
}

// receiverName is the type a method's receiver names, "" for a function.
func receiverName(function *ast.FuncDecl) string {
	if function.Recv == nil || len(function.Recv.List) == 0 {
		return ""
	}
	return localName(function.Recv.List[0].Type)
}

// takenAs reports whether a parameter is typed as one of the type's spellings, a pointer to it or
// an instance of it, named or not, and lists the named ones' objects.
func takenAs(functionType *ast.FuncType, spelled map[string]bool) (bool, []*ast.Object) {
	takes := false
	var objects []*ast.Object
	for _, field := range functionType.Params.List {
		if !spelled[localName(field.Type)] {
			continue
		}
		takes = true
		for _, parameter := range field.Names {
			if parameter.Obj != nil {
				objects = append(objects, parameter.Obj)
			}
		}
	}
	return takes, objects
}

// reads names how body selects the fields owners lists on the given parameters: "own", "from
// <part>" for promoted fields alone, or "no field".
func reads(body ast.Node, parameters []*ast.Object, owners map[string]string) string {
	held := map[*ast.Object]bool{}
	for _, object := range parameters {
		held[object] = true
	}
	own := false
	parts := map[string]bool{}
	ast.Inspect(body, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		identifier, ok := selector.X.(*ast.Ident)
		if !ok || identifier.Obj == nil || !held[identifier.Obj] {
			return true
		}
		part, isField := owners[selector.Sel.Name]
		switch {
		case !isField:
		case part == "":
			own = true
		default:
			parts[part] = true
		}
		return true
	})
	switch {
	case own:
		return "own"
	case len(parts) > 0:
		names := make([]string, 0, len(parts))
		for part := range parts {
			names = append(names, part)
		}
		sort.Strings(names)
		return "from " + strings.Join(names, ",")
	default:
		return "no field"
	}
}

// methodCap prints, for each type, each function and other type's method taking it and how each
// reads its fields, then the count the method cap holds the type to.
func methodCap(directory string, names []string) {
	fileSet := token.NewFileSet()
	sources := parseDirectory(fileSet, directory, false)
	declared := structs(sources)
	for _, name := range names {
		owners := fieldOwners(declared, name)
		spelled := spellings(sources, name)
		methods, functions, functionReaders, others, otherReaders := 0, 0, 0, 0, 0
		for _, each := range sources {
			for _, declaration := range each.file.Decls {
				function, ok := declaration.(*ast.FuncDecl)
				if !ok {
					continue
				}
				receiver := receiverName(function)
				if spelled[receiver] {
					methods++
					continue
				}
				takes, parameters := takenAs(function.Type, spelled)
				if !takes {
					continue
				}
				reading := "no field"
				if function.Body != nil && len(parameters) > 0 {
					reading = reads(function.Body, parameters, owners)
				}
				label := function.Name.Name
				if receiver == "" {
					functions++
					if reading != "no field" {
						functionReaders++
					}
				} else {
					label = receiver + "." + label
					others++
					if reading != "no field" {
						otherReaders++
					}
				}
				position := fileSet.Position(function.Pos())
				fmt.Printf("%s:%d\t%s\t%s\t%s\n", position.Filename, position.Line, name, label, reading)
			}
		}
		fmt.Printf("%s: %d methods; %d functions take it, %d reading a field; %d methods of other types take it, %d reading a field; %d by the rule\n",
			name, methods, functions, functionReaders, others, otherReaders, methods+functionReaders+otherReaders)
	}
}

// phases prints the package's free functions, then each file holding a function whose parameters
// name build beside one whose parameters name read without it.
func phases(directory, build, read string) {
	fileSet := token.NewFileSet()
	sources := parseDirectory(fileSet, directory, false)
	free := 0
	var mixed []string
	for _, each := range sources {
		builds, reads := false, false
		for _, declaration := range each.file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if function.Recv == nil {
				free++
			}
			var parameters []string
			for _, field := range function.Type.Params.List {
				parameters = append(parameters, types.ExprString(field.Type))
			}
			written := strings.Join(parameters, ", ")
			switch {
			case strings.Contains(written, build):
				builds = true
			case strings.Contains(written, read):
				reads = true
			}
		}
		if builds && reads {
			mixed = append(mixed, each.path)
		}
	}
	fmt.Printf("%d free functions\n", free)
	for _, path := range mixed {
		fmt.Println(path)
	}
}

// testingConvention reports whether a parameter is the testing package's one-letter convention:
// t, b, f or m typed as one of its types, a pointer to one or not, as testing.TB is.
func testingConvention(name string, typeExpression ast.Expr) bool {
	written := strings.TrimPrefix(types.ExprString(typeExpression), "*")
	return strings.Contains("tbfm", name) && len(name) == 1 && strings.HasPrefix(written, "testing.")
}

// oneLetter reports whether a name is one letter, the blank identifier aside.
func oneLetter(name string) bool {
	return len([]rune(name)) == 1 && name != "_"
}

// names prints each one-letter name the files declare, bar a receiver, a for or range statement's
// first variable, a type parameter, a parameter list's leading pair of one-letter names sharing a
// type and a testing parameter.
func names(paths []string) {
	fileSet := token.NewFileSet()
	for _, path := range paths {
		each := parseFile(fileSet, path)
		report := func(identifier *ast.Ident, kind string) {
			if !oneLetter(identifier.Name) {
				return
			}
			position := fileSet.Position(identifier.Pos())
			fmt.Printf("%s:%d:%d\t%s\t%s\n", position.Filename, position.Line, position.Column, identifier.Name, kind)
		}
		passed := map[*ast.Ident]bool{}
		ast.Inspect(each.file, func(node ast.Node) bool {
			switch typed := node.(type) {
			case *ast.ForStmt:
				if assign, ok := typed.Init.(*ast.AssignStmt); ok && len(assign.Lhs) > 0 {
					if identifier, ok := assign.Lhs[0].(*ast.Ident); ok {
						passed[identifier] = true
					}
				}
			case *ast.RangeStmt:
				if typed.Tok == token.DEFINE {
					if identifier, ok := typed.Value.(*ast.Ident); ok {
						report(identifier, "local")
					}
				}
			case *ast.FuncType:
				fieldNames(typed.Params, "parameter", report)
				fieldNames(typed.Results, "result", report)
			case *ast.StructType:
				for _, field := range typed.Fields.List {
					for _, identifier := range field.Names {
						report(identifier, "field")
					}
				}
			case *ast.ValueSpec:
				kind := "var"
				if identifier := typed.Names[0]; identifier.Obj != nil && identifier.Obj.Kind == ast.Con {
					kind = "const"
				}
				for _, identifier := range typed.Names {
					report(identifier, kind)
				}
			case *ast.AssignStmt:
				if typed.Tok != token.DEFINE {
					return true
				}
				for _, expression := range typed.Lhs {
					identifier, ok := expression.(*ast.Ident)
					if !ok || passed[identifier] || identifier.Obj == nil || identifier.Obj.Decl != typed {
						continue
					}
					report(identifier, "local")
				}
			}
			return true
		})
	}
}

// fieldNames prints a parameter or result list's one-letter names, bar a leading pair sharing a
// type and a testing parameter.
func fieldNames(list *ast.FieldList, kind string, report func(*ast.Ident, string)) {
	if list == nil {
		return
	}
	for index, field := range list.List {
		if kind == "parameter" && index == 0 && len(field.Names) == 2 && oneLetter(field.Names[0].Name) && oneLetter(field.Names[1].Name) {
			continue
		}
		for _, identifier := range field.Names {
			if kind == "parameter" && testingConvention(identifier.Name, field.Type) {
				continue
			}
			report(identifier, kind)
		}
	}
}

// topLevel maps each name the files declare at package level to its kind, methods aside.
func topLevel(sources []source) map[string]string {
	declared := map[string]string{}
	for _, each := range sources {
		for _, declaration := range each.file.Decls {
			switch typed := declaration.(type) {
			case *ast.FuncDecl:
				if typed.Recv == nil && typed.Name.Name != "init" {
					declared[typed.Name.Name] = "func"
				}
			case *ast.GenDecl:
				for _, specification := range typed.Specs {
					switch spec := specification.(type) {
					case *ast.TypeSpec:
						declared[spec.Name.Name] = "type"
					case *ast.ValueSpec:
						for _, identifier := range spec.Names {
							declared[identifier.Name] = typed.Tok.String()
						}
					}
				}
			}
		}
	}
	delete(declared, "_")
	return declared
}

// shadows prints each variable, constant or type a function declares, receivers, parameters and
// results included, named as a package-level declaration its file sees, with that declaration's kind and the
// function. A production file sees the production files' names, an in-package test file those and
// the in-package tests', and an external test package its own.
func shadows(directory string) {
	fileSet := token.NewFileSet()
	sources := parseDirectory(fileSet, directory, true)
	var production, internalTests, external []source
	packageName := ""
	for _, each := range sources {
		if !strings.HasSuffix(each.path, "_test.go") {
			production = append(production, each)
			packageName = each.file.Name.Name
		}
	}
	for _, each := range sources {
		switch {
		case !strings.HasSuffix(each.path, "_test.go"):
		case each.file.Name.Name == packageName || packageName == "" && !strings.HasSuffix(each.file.Name.Name, "_test"):
			internalTests = append(internalTests, each)
		default:
			external = append(external, each)
		}
	}
	productionNames := topLevel(production)
	testNames := topLevel(append(append([]source{}, production...), internalTests...))
	externalNames := topLevel(external)
	for _, each := range production {
		shadowsIn(fileSet, each, productionNames)
	}
	for _, each := range internalTests {
		shadowsIn(fileSet, each, testNames)
	}
	for _, each := range external {
		shadowsIn(fileSet, each, externalNames)
	}
}

// shadowsIn prints the sites of one file: in its functions and methods, and in the function
// literals its package-level declarations hold.
func shadowsIn(fileSet *token.FileSet, each source, declared map[string]string) {
	for _, declaration := range each.file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok {
			ast.Inspect(declaration, func(node ast.Node) bool {
				if literal, ok := node.(*ast.FuncLit); ok {
					scope(fileSet, literal, "-", declared)
					return false
				}
				return true
			})
			continue
		}
		label := function.Name.Name
		if receiver := receiverName(function); receiver != "" {
			label = receiver + "." + label
		}
		scope(fileSet, function, label, declared)
	}
}

// scope prints each name a function or function literal declares under a package-level name.
func scope(fileSet *token.FileSet, function ast.Node, label string, declared map[string]string) {
	report := func(identifier *ast.Ident) {
		kind, ok := declared[identifier.Name]
		if !ok || identifier.Name == "_" {
			return
		}
		position := fileSet.Position(identifier.Pos())
		fmt.Printf("%s:%d:%d\t%s\t%s\t%s\n", position.Filename, position.Line, position.Column, identifier.Name, kind, label)
	}
	if declaration, ok := function.(*ast.FuncDecl); ok {
		fieldListNames(declaration.Recv, report)
		fieldListNames(declaration.Type.Params, report)
		fieldListNames(declaration.Type.Results, report)
	}
	ast.Inspect(function, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.FuncLit:
			// A function type elsewhere, as a parameter's or a declared type's, binds no name.
			fieldListNames(typed.Type.Params, report)
			fieldListNames(typed.Type.Results, report)
		case *ast.RangeStmt:
			if typed.Tok == token.DEFINE {
				for _, expression := range []ast.Expr{typed.Key, typed.Value} {
					if identifier, ok := expression.(*ast.Ident); ok {
						report(identifier)
					}
				}
			}
		case *ast.ValueSpec:
			for _, name := range typed.Names {
				report(name)
			}
		case *ast.TypeSpec:
			report(typed.Name)
		case *ast.AssignStmt:
			if typed.Tok != token.DEFINE {
				return true
			}
			for _, expression := range typed.Lhs {
				identifier, ok := expression.(*ast.Ident)
				if ok && identifier.Obj != nil && identifier.Obj.Decl == typed {
					report(identifier)
				}
			}
		}
		return true
	})
}

// fieldListNames reports each name a receiver, parameter or result list declares.
func fieldListNames(list *ast.FieldList, report func(*ast.Ident)) {
	if list == nil {
		return
	}
	for _, field := range list.List {
		for _, identifier := range field.Names {
			report(identifier)
		}
	}
}
'''
MODULE = "module scan\n\ngo 1.24\n"
# How long one run of the scan program may take, its build included.
SCAN_TIMEOUT = 600
# A unified diff's hunk header: where the added side starts, and how many lines it holds.
HUNK = re.compile(r"^@@ -\S+ \+(\d+)(?:,(\d+))? @@")


class ScanError(Exception):
    """A command that cannot run: git or go failed, or a path is missing."""


def run(args: list[str], cwd: Path, data: bool = False) -> bytes | str:
    """Run a command, returning its output; raise ScanError naming its error output on failure."""
    done = subprocess.run(args, cwd=cwd, capture_output=True, text=not data)
    if done.returncode != 0:
        error = done.stderr if isinstance(done.stderr, str) else done.stderr.decode(errors="replace")
        raise ScanError(f"{' '.join(args[:3])}: {error.strip() or f'exit {done.returncode}'}")
    return done.stdout


def scan(command: str, arguments: list[str]) -> list[str]:
    """Run the scan program on absolute paths; return its output lines."""
    with tempfile.TemporaryDirectory(prefix="declarations-") as work:
        module = Path(work)
        (module / "go.mod").write_text(MODULE)
        (module / "main.go").write_text(SCAN)
        environment = dict(os.environ, GOWORK="off", GOFLAGS="")
        try:
            done = subprocess.run(["go", "run", ".", command, *arguments], cwd=module,
                                  env=environment, capture_output=True, text=True,
                                  errors="replace", timeout=SCAN_TIMEOUT)
        except subprocess.TimeoutExpired as expired:
            raise ScanError(f"go run {command} ran past {SCAN_TIMEOUT} seconds") from expired
    if done.returncode != 0:
        raise ScanError(done.stderr.strip() or f"go run exited {done.returncode}")
    return done.stdout.splitlines()


def at_revision(root: Path, revision: str, directory: str, into: Path) -> Path:
    """Write directory as it is at revision under into; return where it landed."""
    archive = run(["git", "archive", "--format=tar", revision, "--", directory], root, data=True)
    with tarfile.open(fileobj=io.BytesIO(archive)) as tar:
        tar.extractall(into, filter="data")
    return into / directory


def diff_path(field: str) -> str:
    """Return the path a diff's +++ line names: git ends a name holding a space with a tab, and
    quotes one holding a quote, a backslash or a control character, escaping bytes in octal."""
    field = field.removesuffix("\t")
    if not (len(field) > 1 and field.startswith('"') and field.endswith('"')):
        return field
    escapes = {"a": 7, "b": 8, "t": 9, "n": 10, "v": 11, "f": 12, "r": 13, '"': 34, "\\": 92}
    raw, index, text = bytearray(), 0, field[1:-1]
    while index < len(text):
        character = text[index]
        if character != "\\" or index + 1 == len(text):
            raw += character.encode()
            index += 1
        elif text[index + 1] in escapes:
            raw.append(escapes[text[index + 1]])
            index += 2
        else:
            raw.append(int(text[index + 1:index + 4], 8))
            index += 4
    return raw.decode(errors="replace")


def added_lines(root: Path, base: str, paths: list[str]) -> dict[str, set[int]]:
    """Map each .go file changed since the merge base with base to the lines it adds, and each
    untracked one to all its lines. The diff is asked for in one form whatever git's configuration
    says of prefixes, colour, quoting or an external driver, and read as bytes, so a file in
    another encoding is read and not refused."""
    diff = run(["git", "-c", "core.quotePath=false", "diff", "--no-ext-diff", "--no-color",
                "--no-relative", "--src-prefix=a/", "--dst-prefix=b/", "--merge-base", base,
                "-U0", "--diff-filter=AMR", "--", *paths], root, data=True)
    added: dict[str, set[int]] = {}
    current = None
    for line in diff.decode(errors="replace").splitlines():
        if line.startswith("+++ "):
            name = diff_path(line[4:])
            current = name[2:] if name.startswith("b/") else None
            if current is not None and current.endswith(".go"):
                added.setdefault(current, set())
            else:
                current = None
        elif current is not None and (hunk := HUNK.match(line)):
            start, count = int(hunk[1]), int(hunk[2] or "1")
            added[current].update(range(start, start + count))
    untracked = run(["git", "-c", "core.quotePath=false", "ls-files", "--others",
                     "--exclude-standard", "-z", "--", *paths], root, data=True)
    for name in untracked.decode(errors="replace").split("\0"):
        if name.endswith(".go") and (root / name).is_file():
            lines = (root / name).read_bytes().count(b"\n") + 1
            added[name] = set(range(1, lines + 1))
    return added


def from_root(root: Path, path: str) -> str:
    """Read path from the current directory and return it from the repository root."""
    resolved = (Path.cwd() / path).resolve()
    if not resolved.is_relative_to(root):
        raise ScanError(f"{path} is outside the repository")
    return resolved.relative_to(root).as_posix() or "."


def relative(line: str, prefix: str) -> str:
    """Strip prefix from a printed path, so it reads from the repository root."""
    return line[len(prefix):] if line.startswith(prefix) else line


def on_added(lines: list[str], root: Path, added: dict[str, set[int]]) -> list[str]:
    """Keep the printed sites on added lines."""
    kept = []
    for line in lines:
        path, number = line.split("\t", 1)[0].split(":")[:2]
        name = relative(path, f"{root}/")
        if int(number) in added.get(name, ()):
            kept.append(relative(line, f"{root}/"))
    return kept


def revision_command(root: Path, options: argparse.Namespace, arguments: list[str]) -> list[str]:
    """Run method-cap or phases over DIR, at a revision when one is given."""
    directory = from_root(root, options.directory)
    if options.revision is None:
        path = (root / directory).resolve()
        if not path.is_dir():
            raise ScanError(f"{directory} is no directory")
        return [relative(line, f"{root}/") for line in scan(options.command, [str(path), *arguments])]
    with tempfile.TemporaryDirectory(prefix="declarations-rev-") as work:
        path = at_revision(root, options.revision, directory, Path(work))
        return [relative(line, f"{work}/") for line in scan(options.command, [str(path), *arguments])]


def change_command(root: Path, options: argparse.Namespace) -> list[str]:
    """Run names or shadows over the paths given with --all, at a revision when one is given, else
    over what the change adds under them."""
    paths = [from_root(root, path) for path in options.paths]
    if options.all and options.revision is not None:
        with tempfile.TemporaryDirectory(prefix="declarations-rev-") as work:
            for path in paths:
                at_revision(root, options.revision, path, Path(work))
            return every_site(options.command, Path(work), paths)
    if options.all:
        return every_site(options.command, root, paths)
    added = added_lines(root, options.base, paths)
    if not added:
        return []
    files = [str(root / name) for name in sorted(added) if (root / name).is_file()]
    if options.command == "shadows":
        files = sorted({str(Path(file).parent) for file in files})
    return on_added(scan(options.command, files), root, added)


def every_site(command: str, tree: Path, paths: list[str]) -> list[str]:
    """Run names or shadows over each path of tree, printing paths from tree."""
    targets = [str(tree / path) for path in paths]
    if command == "names":
        targets = [str(file) for path in targets for file in go_files(Path(path))]
    return [relative(line, f"{tree}/") for line in scan(command, targets)]


def go_files(path: Path) -> list[Path]:
    """A file, or the .go files directly in a directory."""
    if path.is_dir():
        return sorted(path.glob("*.go"))
    if not path.is_file():
        raise ScanError(f"{path} does not exist")
    return [path]


def parse(argv: list[str] | None) -> argparse.Namespace:
    usage = __doc__.split("\n\n")[0]
    parser = argparse.ArgumentParser(description=usage)
    commands = parser.add_subparsers(dest="command", required=True)
    cap = commands.add_parser("method-cap", help="what the method cap counts for a type")
    cap.add_argument("-r", "--revision")
    cap.add_argument("directory")
    cap.add_argument("types", nargs="+")
    phases = commands.add_parser("phases", help="free functions and files mixing two phases")
    phases.add_argument("-r", "--revision")
    phases.add_argument("directory")
    phases.add_argument("build")
    phases.add_argument("read")
    for name, text in (("names", "one-letter names"), ("shadows", "package-level names reused")):
        sub = commands.add_parser(name, help=text)
        sub.add_argument("-b", "--base", default="origin/main")
        sub.add_argument("-r", "--revision", help="with --all, read PATH as it is at REV")
        sub.add_argument("--all", action="store_true",
                         help="list every site in PATH, not those a change adds")
        sub.add_argument("paths", nargs="*",
                         help="narrow a change to these paths, or with --all, list every site in them")
    options = parser.parse_args(argv)
    if getattr(options, "all", False) and not options.paths:
        parser.error("--all needs a PATH")
    if options.command in ("names", "shadows") and options.revision is not None and not options.all:
        parser.error("-r reads a revision's PATH whole, so it needs --all")
    return options


def main(argv: list[str] | None = None) -> int:
    options = parse(argv)
    try:
        root = Path(run(["git", "rev-parse", "--show-toplevel"], Path.cwd()).strip()).resolve()
        match options.command:
            case "method-cap":
                lines = revision_command(root, options, options.types)
            case "phases":
                lines = revision_command(root, options, [options.build, options.read])
            case _:
                lines = change_command(root, options)
    except (ScanError, OSError, tarfile.TarError) as error:
        print(f"declarations: {error}", file=sys.stderr)
        return 2
    for line in lines:
        print(line)
    return 0


if __name__ == "__main__":
    sys.exit(main())
