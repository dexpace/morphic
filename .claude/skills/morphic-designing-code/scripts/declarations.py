#!/usr/bin/env python3.14
# /// script
# requires-python = ">=3.14"
# ///
"""List the Go declarations a design rule counts, read from each file's syntax by go/parser.

Usage: python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py method-cap [-r REV] DIR TYPE...
       python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py phases [-r REV] DIR BUILD READ
       python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py names [-b BASE] [PATH...]
       python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py names --all [-r REV] PATH...
       python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py identifiers [-b BASE] [PATH...]
       python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py identifiers --all [-r REV] PATH...
       python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py shadows [-b BASE] [DIR...]
       python3.14 .claude/skills/morphic-designing-code/scripts/declarations.py shadows --all [-r REV] DIR...

method-cap prints each function, and each method of another type, in DIR's production files with a
parameter typed as TYPE or an alias of it, a pointer to it or an instance of it, named or not, and
how it reads TYPE's fields on that parameter, through parentheses or a dereference too: "own" (an
embedded part named whole included), "from <part>" (fields promoted from an embedded part alone,
the shallowest as Go selects) or "no field". Then a line per TYPE: its methods, the functions and
other types' methods taking it and those reading a field, and the sum of the methods and readers,
which the method cap counts. A read through a helper or a local copy is not seen, nor is a field
TYPE takes from a struct another definition writes out (type TYPE Other), another package declares
or more than 16 embeddings reach, so the sum is a floor. phases prints DIR's free functions, then
each production file holding a function whose
parameters' types name BUILD beside one naming READ without BUILD. BUILD and READ are type text as
Go writes it, such as *compilerkit.TypeInterner, matched within each parameter's type and never as a pattern:
one written in no parameter type of DIR's functions, an empty one, or READ equal to BUILD exits 2.
Both read DIR as it is at REV
when given, else in the working tree; a TYPE that is an alias is read as the type it names, through
at most 16 aliases, and one naming no type DIR declares exits 2. names prints each one-letter name a
declaration gives: a type,
function, method, label, import, field, constant, variable, parameter or result, bar a receiver, a
type parameter, a for or range statement's first variable, a parameter list's leading pair of
one-letter names sharing a type and t, b, f or m typed as a testing type. identifiers prints those
and every longer name a declaration gives, at the positions names passes too, bar the blank
identifier, a dot import and a package clause. A symbolic link in a directory or a change is not
read, as it may lead out of the repository. shadows prints each
receiver, type parameter, parameter, result and local variable, constant or type a function or
function literal declares under a package-level name its file sees, with the kind of the
package-level declaration it shadows, not its own, and the function: a production file sees the
production files' names, an in-package test file those and its tests', an external test package its
own. Without --all, the three read the .go files changed since the merge base with BASE (default
origin/main) under each PATH given, else everywhere, the working tree's changes and untracked files
git does not ignore included, a file renamed into a PATH read by its rename and one a sparse
checkout leaves out passed over, and print the names on lines added there. With --all they print
every name in each PATH's .go files, as it is at REV when
given. A PATH that is no file or directory, or none at REV, exits 2. A path is read from the
current directory and printed from the repository root. git runs with the caller's configuration
and environment set aside: its GIT_ variables dropped, and no user's or system's configuration,
attributes or excludes file read, bar the safe.directory values it sets, passed as settings. The
repository's own configuration and attributes stay in force, so the change is read through plumbing
with its rename limit, text, external diff and textconv pinned, and a revision from its blobs,
which no attribute filters. Only a partial clone's missing blobs of the revisions read are fetched
first with the caller's configuration, as it may be all that reaches the remote: every one of a
revision's, so one that cannot be fetched exits 2 though it lies outside the DIR or PATH asked for.
go runs the scan with the caller's go settings and environment file set aside. Exit 0 when it ran,
2 when it cannot run or crashes.
"""

import argparse
import functools
import os
import re
import subprocess
import sys
import tempfile
import traceback
from collections.abc import Iterator
from pathlib import Path

# The program the commands run, standard library only, written to a module of its own per run.
SCAN = r'''// Command scan lists the declarations a design rule reads, from each file's syntax.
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
	"unicode"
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
		fail("usage: scan method-cap DIR TYPE... | phases DIR BUILD READ | names FILE... | identifiers FILE... | shadows DIR...")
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
	case "names", "identifiers":
		names(arguments, os.Args[1] == "identifiers")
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

// parseDirectory parses each .go file directly in directory, test files only when tests is set. A
// symbolic link holds no source, as in a revision's tree, and may lead out of the repository.
func parseDirectory(fileSet *token.FileSet, directory string, tests bool) []source {
	// ReadDir, not Glob: a directory named with *, ? or [ is no pattern.
	entries, err := os.ReadDir(directory)
	if err != nil {
		fail(err.Error())
	}
	var sources []source
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".go") || !tests && strings.HasSuffix(name, "_test.go") {
			continue
		}
		sources = append(sources, parseFile(fileSet, filepath.Join(directory, name)))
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

// aliases maps each alias the files declare to the local name it is written as, "" for an alias
// of an imported type or a type literal, which methodCap refuses as naming no type of its own.
func aliases(sources []source) map[string]string {
	aliasOf := map[string]string{}
	for _, typeSpec := range typeSpecs(sources) {
		if typeSpec.Assign.IsValid() {
			aliasOf[typeSpec.Name.Name] = localName(typeSpec.Type)
		}
	}
	return aliasOf
}

// defined reports whether the files declare name as a type of its own, not an alias.
func defined(sources []source, name string) bool {
	for _, typeSpec := range typeSpecs(sources) {
		if typeSpec.Name.Name == name && !typeSpec.Assign.IsValid() {
			return true
		}
	}
	return false
}

// resolve is the type a name denotes, followed through at most maxAliases aliases.
func resolve(sources []source, name string) string {
	return follow(aliases(sources), name)
}

// follow is the name an alias chain from name ends at, through at most maxAliases aliases; a
// name no alias declares is its own.
func follow(aliasOf map[string]string, name string) string {
	for hop := 0; hop < maxAliases; hop++ {
		next, ok := aliasOf[name]
		if !ok {
			break
		}
		name = next
	}
	return name
}

// spellings is the set of names the files give the type defined as name: the name and each alias
// that follow ends at it.
func spellings(sources []source, name string) map[string]bool {
	aliasOf := aliases(sources)
	names := map[string]bool{name: true}
	for alias := range aliasOf {
		if follow(aliasOf, alias) == name {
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
// is read once, at its shallowest depth, so a cycle of embeddings ends. An embedded alias is read
// as the struct it names, under the alias's own name as Go names the field.
func fieldOwners(declared map[string]*ast.StructType, aliasOf map[string]string, name string) map[string]string {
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
			level = append(level, embedding{typeName: follow(aliasOf, localName(field.Type)), part: part})
			continue
		}
		for _, fieldName := range field.Names {
			owners[fieldName.Name] = ""
		}
	}
	read := map[string]bool{name: true}
	for depth := 1; depth <= maxEmbedding && len(level) > 0; depth++ {
		level = promote(declared, aliasOf, level, owners, read)
	}
	return owners
}

// promote gives each field of one depth's embedded structs, not selected at a shallower depth,
// the part it is reached through, and returns the next depth's embedded structs.
func promote(declared map[string]*ast.StructType, aliasOf map[string]string, level []embedding, owners map[string]string, read map[string]bool) []embedding {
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
				next = append(next, embedding{typeName: follow(aliasOf, localName(field.Type)), part: current.part})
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

// operand is the expression past parentheses and dereferences: value in value.own, (value).own and
// (*value).own, and List[T] in a receiver's *(List[T]).
func operand(expression ast.Expr) ast.Expr {
	for {
		switch inner := expression.(type) {
		case *ast.ParenExpr:
			expression = inner.X
		case *ast.StarExpr:
			expression = inner.X
		default:
			return expression
		}
	}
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
		identifier, ok := operand(selector.X).(*ast.Ident)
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
		if !defined(sources, resolve(sources, name)) {
			fail(name + " names no type its directory declares")
		}
	}
	for _, name := range names {
		denoted := resolve(sources, name)
		owners := fieldOwners(declared, aliases(sources), denoted)
		spelled := spellings(sources, denoted)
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
				position := fileSet.PositionFor(function.Pos(), false)
				fmt.Printf("%s:%d\t%s\t%s\t%s\n", position.Filename, position.Line, name, label, reading)
			}
		}
		fmt.Printf("%s: %d methods; %d functions take it, %d reading a field; %d methods of other types take it, %d reading a field; %d by the rule\n",
			name, methods, functions, functionReaders, others, otherReaders, methods+functionReaders+otherReaders)
	}
}

// phases prints the package's free functions, then each file holding a function whose parameters
// name build beside one whose parameters name read without it. A marker is type text matched
// within one parameter's type as Go writes it, never across two, so one written in none of them,
// an empty one, or a read equal to the build fails rather than list no file.
func phases(directory, build, read string) {
	if build == "" || read == "" || build == read {
		fail("phases takes two markers, distinct and not empty")
	}
	fileSet := token.NewFileSet()
	sources := parseDirectory(fileSet, directory, false)
	free := 0
	buildWritten, readWritten := false, false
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
			takesBuild, takesRead := false, false
			for _, field := range function.Type.Params.List {
				written := types.ExprString(field.Type)
				takesBuild = takesBuild || strings.Contains(written, build)
				takesRead = takesRead || strings.Contains(written, read)
			}
			buildWritten = buildWritten || takesBuild
			readWritten = readWritten || takesRead
			switch {
			case takesBuild:
				builds = true
			case takesRead:
				reads = true
			}
		}
		if builds && reads {
			mixed = append(mixed, each.path)
		}
	}
	for _, marker := range []struct {
		text    string
		written bool
	}{{build, buildWritten}, {read, readWritten}} {
		if !marker.written {
			fail(marker.text + " is written in no parameter type its directory's functions take")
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

// record prints a site as its path, line, column and fields, each ending in a NUL, so a path
// holding any other byte reads back whole. The position is the file's own, as git counts its
// lines: a //line directive before the site names another file and line for it.
func record(fileSet *token.FileSet, site token.Pos, fields ...string) {
	position := fileSet.PositionFor(site, false)
	fmt.Printf("%s\x00%d\x00%d\x00", position.Filename, position.Line, position.Column)
	for _, field := range fields {
		fmt.Printf("%s\x00", field)
	}
}

// oneLetter reports whether a name is a single letter: neither the blank identifier nor a dot
// import is one.
func oneLetter(name string) bool {
	letters := []rune(name)
	return len(letters) == 1 && unicode.IsLetter(letters[0])
}

// nameReport takes a declared name and the kind of its declaration.
type nameReport func(identifier *ast.Ident, kind string)

// ofKind returns report for the names of one kind.
func (report nameReport) ofKind(kind string) func(*ast.Ident) {
	return func(identifier *ast.Ident) { report(identifier, kind) }
}

// names prints each one-letter name the files declare, a type, function, method, label, import,
// field, constant, variable, parameter or result, bar a one-letter receiver, type parameter, first
// variable of a for or range statement, leading pair of a parameter list sharing a type or testing
// parameter. With includesMultiLetter set it prints every longer name too, at those positions included,
// bar the blank identifier and a dot import.
func names(paths []string, includesMultiLetter bool) {
	fileSet := token.NewFileSet()
	for _, path := range paths {
		report := func(identifier *ast.Ident, kind string) {
			if identifier.Name == "_" || identifier.Name == "." {
				return
			}
			if includesMultiLetter || oneLetter(identifier.Name) {
				record(fileSet, identifier.Pos(), identifier.Name, kind)
			}
		}
		// reportMultiLetter reports a name at a position where Go's convention is one letter.
		reportMultiLetter := func(identifier *ast.Ident, kind string) {
			if includesMultiLetter && !oneLetter(identifier.Name) {
				report(identifier, kind)
			}
		}
		counters := map[*ast.Ident]bool{}
		ast.Inspect(parseFile(fileSet, path).file, func(node ast.Node) bool {
			declarationNames(node, report, reportMultiLetter)
			statementNames(node, counters, report, reportMultiLetter)
			return true
		})
	}
}

// declarationNames reports each name a declaration, a signature, a struct or an interface gives.
func declarationNames(node ast.Node, report, reportMultiLetter nameReport) {
	switch typed := node.(type) {
	case *ast.FuncDecl:
		kind := "func"
		if typed.Recv != nil {
			kind = "method"
		}
		report(typed.Name, kind)
		fieldListNames(typed.Recv, reportMultiLetter.ofKind("receiver"))
		receiverTypeParameters(typed.Recv, reportMultiLetter.ofKind("type parameter"))
	case *ast.FuncType:
		fieldListNames(typed.TypeParams, reportMultiLetter.ofKind("type parameter"))
		fieldNames(typed.Params, "parameter", report)
		fieldNames(typed.Results, "result", report)
	case *ast.TypeSpec:
		report(typed.Name, "type")
		fieldListNames(typed.TypeParams, reportMultiLetter.ofKind("type parameter"))
	case *ast.InterfaceType:
		fieldListNames(typed.Methods, report.ofKind("method"))
	case *ast.StructType:
		fieldListNames(typed.Fields, report.ofKind("field"))
	case *ast.ImportSpec:
		if typed.Name != nil {
			report(typed.Name, "import")
		}
	case *ast.ValueSpec:
		kind := "var"
		if identifier := typed.Names[0]; identifier.Obj != nil && identifier.Obj.Kind == ast.Con {
			kind = "const"
		}
		for _, identifier := range typed.Names {
			report(identifier, kind)
		}
	}
}

// statementNames reports each label and each name a statement defines. A for statement is met before
// its initial assignment, so its one-letter counter goes into counters and is passed there.
func statementNames(node ast.Node, counters map[*ast.Ident]bool, report, reportMultiLetter nameReport) {
	switch typed := node.(type) {
	case *ast.LabeledStmt:
		report(typed.Label, "label")
	case *ast.ForStmt:
		if assign, ok := typed.Init.(*ast.AssignStmt); ok && len(assign.Lhs) > 0 {
			if identifier, ok := assign.Lhs[0].(*ast.Ident); ok && oneLetter(identifier.Name) {
				counters[identifier] = true
			}
		}
	case *ast.RangeStmt:
		if typed.Tok != token.DEFINE {
			return
		}
		if identifier, ok := typed.Key.(*ast.Ident); ok {
			reportMultiLetter(identifier, "local")
		}
		if identifier, ok := typed.Value.(*ast.Ident); ok {
			report(identifier, "local")
		}
	case *ast.AssignStmt:
		if typed.Tok != token.DEFINE {
			return
		}
		for _, expression := range typed.Lhs {
			identifier, ok := expression.(*ast.Ident)
			if !ok || counters[identifier] || identifier.Obj == nil || identifier.Obj.Decl != typed {
				continue
			}
			report(identifier, "local")
		}
	}
}

// fieldNames reports a parameter or result list's names, bar a leading pair of one-letter names
// sharing a type and a testing parameter.
func fieldNames(list *ast.FieldList, kind string, report nameReport) {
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
	return declared
}

// shadows prints each variable, constant or type a function declares, receivers, type parameters,
// parameters and results included, named as a package-level declaration its file sees, with that
// declaration's kind and the function. A production file sees the production files' names, an in-
// package test file those and the in-package tests', and an external test package its own.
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

// scope prints each name a function or function literal declares under a package-level name: its
// receiver and its type parameters, parameters, results and locals.
func scope(fileSet *token.FileSet, function ast.Node, label string, declared map[string]string) {
	report := func(identifier *ast.Ident) {
		kind, ok := declared[identifier.Name]
		if !ok || identifier.Name == "_" {
			return
		}
		record(fileSet, identifier.Pos(), identifier.Name, kind, label)
	}
	if declaration, ok := function.(*ast.FuncDecl); ok {
		fieldListNames(declaration.Recv, report)
		receiverTypeParameters(declaration.Recv, report)
		fieldListNames(declaration.Type.TypeParams, report)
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
			fieldListNames(typed.TypeParams, report)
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

// receiverTypeParameters reports each type parameter a generic receiver names, as T in
// func (list *List[T]) method().
func receiverTypeParameters(list *ast.FieldList, report func(*ast.Ident)) {
	if list == nil {
		return
	}
	for _, field := range list.List {
		var indices []ast.Expr
		switch typed := operand(field.Type).(type) {
		case *ast.IndexExpr:
			indices = []ast.Expr{typed.Index}
		case *ast.IndexListExpr:
			indices = typed.Indices
		}
		for _, index := range indices {
			if identifier, ok := index.(*ast.Ident); ok {
				report(identifier)
			}
		}
	}
}

// fieldListNames reports each name a list of parameters, results, fields or methods declares.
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
# The line go run adds after the output of a program that exits other than 0.
GO_RUN_STATUS = re.compile(r"(?:^|\n)exit status \d+\Z")
# A hunk header of a patch: where the added side starts, and how many lines it holds.
HUNK = re.compile(rb"^@@ -\S+ \+(\d+)(?:,(\d+))? @@")
# git with every pathspec read literally, so a name holding *, ? or [ is no pattern, and with
# neither the attributes nor the excludes file the caller's configuration would default to.
GIT = ["git", "-c", f"core.attributesFile={os.devnull}", "-c", f"core.excludesFile={os.devnull}",
       "--literal-pathspecs"]
# The go settings a run keeps from the caller's: where things live and how modules are fetched.
# The prefix match drops every other variable starting GO or CGO_: each go setting not kept, and
# one that only shares the prefix, GOOGLE_* among them, which nothing the scripts run reads.
GO_KEPT = ("GOROOT", "GOPATH", "GOCACHE", "GOMODCACHE", "GOTMPDIR", "GOPROXY", "GOSUMDB",
           "GONOSUMDB", "GOPRIVATE", "GONOPROXY", "GOINSECURE", "GOAUTH", "GOVCS")
# diff-index with what the repository's configuration could set pinned: every rename found however
# many files, each file read as text, and the indent heuristic, whatever diff.indentHeuristic says.
# diff-index runs no external diff or textconv unless asked, so those two flags change nothing
# today; they stay so the command keeps that if moved to porcelain git diff.
DIFF_INDEX = [*GIT, "diff-index", "-M", "-l0", "--text", "--indent-heuristic", "--no-ext-diff",
              "--no-textconv"]
# The fields of one record the scan prints for a command that reads a change, each ending in a NUL.
FIELDS = {"names": 5, "identifiers": 5, "shadows": 6}


class ScanError(Exception):
    """A command that cannot run: git or go failed, or a path is missing."""


def git_environment() -> dict[str, str]:
    """The environment git runs in: the caller's with every GIT_ variable dropped, and the user's
    and the system's configuration and the system's attributes file set aside, so only the
    repository's own applies."""
    environment = {name: value for name, value in os.environ.items()
                   if not name.startswith("GIT_")}
    environment.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1",
                       GIT_ATTR_NOSYSTEM="1")
    return environment


def go_environment() -> dict[str, str]:
    """The environment go runs in: the caller's with every go setting dropped bar where things
    live and how modules are fetched, and go env -w's file and any go.work turned off."""
    environment = {name: value for name, value in os.environ.items()
                   if not name.startswith(("GO", "CGO_")) or name in GO_KEPT}
    environment.update(GOENV="off", GOWORK="off")
    return environment


# The scopes git honours safe.directory in, read in this order, as git config names them.
SAFE_SCOPES = (b"system", b"global", b"command")


@functools.cache
def safe_directories() -> tuple[str, ...]:
    """The safe.directory values the caller's own git honours, which git_environment sets aside:
    its system, global and command scopes in the order git reads them, an empty value emptying the
    list, each value byte for byte; a repository's own value, which git ignores, is skipped.
    GIT_CONFIG, the one file git config alone would read, is dropped."""
    done = subprocess.run(["git", "config", "--show-scope", "-z", "--get-all", "safe.directory"],
                          cwd=os.path.abspath(os.sep), capture_output=True,
                          env={name: value for name, value in os.environ.items()
                               if name != "GIT_CONFIG"})
    fields = done.stdout.split(b"\0")
    values: list[str] = []
    for scope, value in zip(fields[0::2], fields[1::2]):
        if scope not in SAFE_SCOPES:
            continue
        if value:
            values.append(os.fsdecode(value))
        else:
            values.clear()
    return tuple(values)


def subcommand(args: list[str]) -> str:
    """The git subcommand args run, past git's own options and each -c setting."""
    words = iter(args[1:])
    for word in words:
        if word == "-c":
            next(words, None)
        elif not word.startswith("-"):
            return word
    return ""


def run(args: list[str], cwd: Path, data: bool = False, stdin: bytes | None = None) -> bytes | str:
    """Run git, returning its output; raise ScanError naming its error output on failure. The
    caller's safe.directory values are passed as settings, as git reads them from no other place
    the environment leaves it."""
    safe = [part for value in safe_directories() for part in ("-c", f"safe.directory={value}")]
    done = subprocess.run([args[0], *safe, *args[1:]], cwd=cwd, capture_output=True,
                          text=not data and stdin is None, input=stdin, env=git_environment())
    if done.returncode != 0:
        error = done.stderr
        if isinstance(error, bytes):
            error = error.decode(errors="replace")
        raise ScanError(f"git {subcommand(args)}: {error.strip() or f'exit {done.returncode}'}")
    return done.stdout


def fetch(root: Path, revision: str) -> None:
    """Fetch the blobs of revision's tree a partial clone lacks; raise ScanError on failure."""
    if error := fetch_missing_blobs(root, revision):
        raise ScanError(f"fetching {revision}'s blobs: {error}")


def fetch_change(root: Path, base: str) -> None:
    """Fetch the blobs a diff from the merge base with base reads: the merge base's, and HEAD's,
    which a sparse checkout leaves missing beside the files it leaves out."""
    try:
        merge_base = run([*GIT, "merge-base", base, "HEAD"], root).strip()
    except ScanError:
        return  # a base naming no commit, or sharing none with HEAD: diff-index says which
    for revision in (merge_base, "HEAD"):
        fetch(root, revision)


def scan(command: str, arguments: list[str]) -> bytes:
    """Run the scan program on absolute paths; return what it prints."""
    with tempfile.TemporaryDirectory(prefix="declarations-") as work:
        module = Path(work)
        (module / "go.mod").write_text(MODULE)
        (module / "main.go").write_text(SCAN)
        try:
            done = subprocess.run(["go", "run", ".", command, *arguments], cwd=module,
                                  env=go_environment(), capture_output=True, timeout=SCAN_TIMEOUT)
        except subprocess.TimeoutExpired as expired:
            raise ScanError(f"go run {command} ran past {SCAN_TIMEOUT} seconds") from expired
    if done.returncode != 0:
        error = GO_RUN_STATUS.sub("", done.stderr.decode(errors="replace").strip()).strip()
        raise ScanError(error or f"go run exited {done.returncode}")
    return done.stdout


def scan_lines(command: str, arguments: list[str], prefix: str) -> list[str]:
    """Run method-cap or phases; return its lines, paths read from below prefix."""
    text = os.fsdecode(scan(command, arguments))
    return [relative(line, prefix) for line in text.split("\n")[:-1]]


def scan_records(command: str, arguments: list[str]) -> list[list[str]]:
    """Run a command of FIELDS; return its records, each a path, a line, a column and the rest."""
    fields = [os.fsdecode(field) for field in scan(command, arguments).split(b"\0")[:-1]]
    width = FIELDS[command]
    if len(fields) % width:
        raise ScanError(f"scan {command} printed {len(fields)} fields, not records of {width}")
    return [fields[index:index + width] for index in range(0, len(fields), width)]


def at_revision(root: Path, revision: str, path: str, into: Path) -> Path:
    """Write each file under path as it is at revision below into, and return where path landed.
    The blobs are read as stored, so no attribute filters or drops one, as git archive would; a
    symbolic link or a submodule holds no source and is not written, and a name leaving into
    raises ScanError."""
    listing = run([*GIT, "ls-tree", "-r", "-z", revision, "--", path], root, data=True)
    entries = []
    for entry in listing.split(b"\0")[:-1]:
        header, name = entry.split(b"\t", 1)
        mode, kind, object_id = header.split(b" ")
        if kind == b"blob" and mode != b"120000":
            entries.append((object_id, os.fsdecode(name)))
    if not entries:
        raise ScanError(f"{path} is no file or directory at {revision}")
    blobs = run([*GIT, "cat-file", "--batch"], root, data=True,
                stdin=b"".join(object_id + b"\n" for object_id, _ in entries))
    for (_, name), content in zip(entries, batch_contents(blobs, len(entries)), strict=True):
        try:
            target = inside(into, name)
        except ValueError as error:
            raise ScanError(f"{revision}: {error}") from error
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(content)
    return into / path


# batch_contents, inside and fetch_missing_blobs, with its GIT_PLACES, are copied in other scripts,
# and test_skills_lint holds the copies alike, as each script runs on its own.
def batch_contents(batch: bytes, count: int) -> Iterator[bytes]:
    """Each of count objects' contents in git cat-file --batch's output, in order, read by index
    so that each costs its own size alone."""
    offset = 0
    for _ in range(count):
        end = batch.index(b"\n", offset)
        size = int(batch[offset:end].split(b" ")[2])
        yield batch[end + 1:end + 1 + size]
        offset = end + 1 + size + 1


def inside(into: Path, name: str) -> Path:
    """Where a tree entry's name lands below into; raise ValueError where a .. segment, an
    absolute name or a symbolic link written before the entry would take it outside, as a tree
    written by hand can hold."""
    target = into / name
    if not target.resolve().is_relative_to(into.resolve()):
        raise ValueError(f"{name!r} leaves {into}")
    return target


# The variables naming a repository's place, which would turn the caller's git to another one, and
# GIT_CONFIG, the one file git config alone would read.
GIT_PLACES = ("GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
              "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE",
              "GIT_CONFIG")


def fetch_missing_blobs(root: Path, revision: str) -> str:
    """Fetch each blob of revision's tree a partial clone lacks, all at once and with the caller's
    own git settings: its remote may be reached through them alone, and a git reading the blobs one
    by one fetches them one by one. Return git's error, "" when it had none. Only the objects are
    kept, which no setting changes, so what the script reads still turns on none. A clone that is
    not partial is left alone."""
    environment = {name: value for name, value in os.environ.items() if name not in GIT_PLACES}

    def git(*args: str) -> subprocess.CompletedProcess[bytes]:
        return subprocess.run(["git", "-C", str(root), *args], input=b"", capture_output=True,
                              env=environment)

    partial = r"^(remote\..*\.promisor|extensions\.partialclone)$"
    if git("config", "--get-regexp", partial).returncode != 0:
        return ""
    empty = git("hash-object", "-t", "tree", "--stdin").stdout.decode().strip()
    # A diff's statistics read every blob, and git fetches the ones a diff needs in one request.
    done = git("diff-tree", "-r", "--shortstat", empty, revision, "--")
    if done.returncode == 0:
        return ""
    return done.stderr.decode(errors="replace").strip() or f"git diff-tree exited {done.returncode}"


def under(name: str, paths: list[str]) -> bool:
    """Report whether a path from the root lies under one of paths, or paths is empty."""
    return not paths or any(path == "." or name == path or name.startswith(path.rstrip("/") + "/")
                            for path in paths)


def changed(root: Path, base: str, paths: list[str]) -> list[list[str]]:
    """Each file the change adds, modifies, renames into paths or changes the type of, as a link
    become a file, since the merge base with base: its paths before and after a rename, else its
    one path. Renames are found over the whole tree, so a file renamed into a path is no addition,
    and names are NUL-separated, so none is quoted."""
    status = run([*DIFF_INDEX, "--name-status", "-z", "--diff-filter=AMRT", "--merge-base", base],
                 root, data=True)
    fields = [os.fsdecode(field) for field in status.split(b"\0")[:-1]]
    files, index = [], 0
    while index < len(fields):
        width = 2 if fields[index].startswith("R") else 1
        pair = fields[index + 1:index + 1 + width]
        if under(pair[-1], paths):
            files.append(pair)
        index += 1 + width
    return files


def added_lines(root: Path, base: str, paths: list[str]) -> dict[str, set[int]]:
    """Map each .go file changed since the merge base with base under paths to the lines it
    adds, and each untracked one to all its lines. Each file's lines are read from its own patch's
    hunk headers, so no path is read back out of text."""
    fetch_change(root, base)
    added: dict[str, set[int]] = {}
    for pair in changed(root, base, paths):
        if not pair[-1].endswith(".go"):
            continue
        patch = run([*DIFF_INDEX, "-p", "-U0", "--merge-base", base, "--", *pair], root, data=True)
        lines = added.setdefault(pair[-1], set())
        for line in patch.split(b"\n"):
            if hunk := HUNK.match(line):
                start, count = int(hunk[1]), int(hunk[2] or b"1")
                lines.update(range(start, start + count))
    untracked = run([*GIT, "ls-files", "-z", "--others", "--exclude-standard", "--", *paths],
                    root, data=True)
    for name in (os.fsdecode(field) for field in untracked.split(b"\0")[:-1]):
        if name.endswith(".go") and (root / name).is_file(follow_symlinks=False):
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


def printed(records: list[list[str]], prefix: str, added: dict[str, set[int]] | None) -> list[str]:
    """Format each record whose path lies below prefix as path:line:column and its other fields,
    sorted, keeping only those on added lines when added is given."""
    kept = []
    for path, line, column, *rest in records:
        name = relative(path, prefix)
        if added is None or int(line) in added.get(name, ()):
            kept.append((name, int(line), int(column), rest))
    return [f"{name}:{line}:{column}\t" + "\t".join(rest)
            for name, line, column, rest in sorted(kept)]


def revision_command(root: Path, options: argparse.Namespace, arguments: list[str]) -> list[str]:
    """Run method-cap or phases over DIR, at a revision when one is given."""
    directory = from_root(root, options.directory)
    if options.revision is None:
        path = (root / directory).resolve()
        if not path.is_dir():
            raise ScanError(f"{directory} is no directory")
        return scan_lines(options.command, [str(path), *arguments], f"{root}/")
    with tempfile.TemporaryDirectory(prefix="declarations-rev-") as work:
        path = at_revision(root, options.revision, directory, Path(work))
        return scan_lines(options.command, [str(path), *arguments], f"{work}/")


def change_command(root: Path, options: argparse.Namespace) -> list[str]:
    """Run a command of FIELDS over the paths given with --all, at a revision when one is given, else
    over what the change adds under them."""
    paths = [from_root(root, path) for path in options.paths]
    if options.revision is None:
        for path in paths:
            if not (root / path).exists():
                raise ScanError(f"{path} is no file or directory")
    if options.all and options.revision is not None:
        with tempfile.TemporaryDirectory(prefix="declarations-rev-") as work:
            for path in paths:
                at_revision(root, options.revision, path, Path(work))
            return every_site(options.command, Path(work), paths)
    if options.all:
        return every_site(options.command, root, paths)
    added = added_lines(root, options.base or "origin/main", paths)
    if not added:
        return []
    files = [str(root / name) for name in sorted(added)
             if (root / name).is_file(follow_symlinks=False)]
    if options.command == "shadows":
        files = sorted({str(Path(file).parent) for file in files})
    return printed(scan_records(options.command, files), f"{root}/", added)


def every_site(command: str, tree: Path, paths: list[str]) -> list[str]:
    """Run a command of FIELDS over each path of tree, printing paths from tree."""
    targets = [str(tree / path) for path in paths]
    if command != "shadows":
        targets = [str(file) for path in targets for file in go_files(Path(path))]
    return printed(scan_records(command, targets), f"{tree}/", None)


def go_files(path: Path) -> list[Path]:
    """A file, or the .go files directly in a directory, a directory or a symbolic link named *.go
    aside."""
    if path.is_dir():
        return sorted(file for file in path.glob("*.go") if file.is_file(follow_symlinks=False))
    return [path]


def parse(argv: list[str] | None) -> argparse.Namespace:
    usage = __doc__.split("\n\n")[0]
    parser = argparse.ArgumentParser(description=usage)
    commands = parser.add_subparsers(dest="command", required=True)
    cap = commands.add_parser("method-cap", help="what the method cap counts for a type")
    cap.add_argument("-r", "--revision", metavar="REV")
    cap.add_argument("directory")
    cap.add_argument("types", nargs="+")
    phases = commands.add_parser("phases", help="free functions and files mixing two phases")
    phases.add_argument("-r", "--revision", metavar="REV")
    phases.add_argument("directory")
    phases.add_argument("build",
                        help="a build's parameter type as Go writes it, such as '*compilerkit.TypeInterner'")
    phases.add_argument("read",
                        help="a read's parameter type as Go writes it, such as '*schemaast.NormalizedSchema'")
    for name, text in (("names", "one-letter names"), ("identifiers", "every declared name"),
                       ("shadows", "package-level names reused")):
        sub = commands.add_parser(name, help=text)
        sub.add_argument("-b", "--base", metavar="BASE",
                         help="read the change since the merge base with BASE (origin/main)")
        sub.add_argument("-r", "--revision", metavar="REV",
                         help="with --all, read PATH as it is at REV")
        sub.add_argument("--all", action="store_true",
                         help="list every site in PATH, not those a change adds")
        sub.add_argument("paths", nargs="*",
                         help="narrow a change to these paths, "
                         "or with --all, list every site in them")
    options = parser.parse_args(argv)
    if getattr(options, "all", False) and not options.paths:
        parser.error("--all needs a PATH")
    if options.command in FIELDS and options.revision is not None and not options.all:
        parser.error("-r reads a revision's PATH whole, so it needs --all")
    if getattr(options, "all", False) and options.base is not None:
        parser.error("-b reads a change, which --all does not")
    return options


def emit(line: str) -> None:
    """Print a line, a path's bytes as git gave them, whatever the encoding of standard output."""
    if (buffer := getattr(sys.stdout, "buffer", None)) is None:
        print(line)
        return
    sys.stdout.flush()
    buffer.write(os.fsencode(line) + b"\n")


def main(argv: list[str] | None = None) -> int:
    options = parse(argv)
    try:
        root = Path(run([*GIT, "rev-parse", "--show-toplevel"], Path.cwd()).strip()).resolve()
        if options.revision is not None:
            fetch(root, options.revision)
        match options.command:
            case "method-cap":
                lines = revision_command(root, options, options.types)
            case "phases":
                lines = revision_command(root, options, [options.build, options.read])
            case _:
                lines = change_command(root, options)
    except (ScanError, OSError) as error:
        print(f"declarations: {error}", file=sys.stderr)
        return 2
    for line in lines:
        emit(line)
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception:  # a crash is no verdict: exit 2, never a code that means one
        traceback.print_exc()
        sys.exit(2)
