// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package filesync_test

import (
	"path"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/pathfold"
)

// modelFile is one path of a model generation or root, in the order the
// model writes it: its content, or a directory.
type modelFile struct {
	path, content string
	directory     bool
}

// modelGeneration is a generation of the model on GitHub #2247: its label,
// which the manifest's inputs record, and its files, marked but those plain.
type modelGeneration struct {
	label string
	files []modelFile
}

// modelGenerationOf returns a model generation of files, path then content in
// turn, each marked but those plain names.
func modelGenerationOf(label string, files []string, plain ...string) modelGeneration {
	held := modelGeneration{label: label}
	for index := 0; index < len(files); index += 2 {
		content := marked(files[index+1])
		if slices.Contains(plain, files[index]) {
			content = files[index+1]
		}
		held.files = append(held.files, modelFile{path: files[index], content: content})
	}
	return held
}

// generationOf returns the generation a model generation is, and the inputs
// its manifest records.
func (m modelGeneration) generationOf() (emitters.TargetOutput, manifest.Inputs) {
	held := emitters.TargetOutput{Target: testTarget, Configuration: emitters.Configuration{Version: 1, Canonical: "{}"}}
	for _, file := range m.files {
		header := emitters.HeaderNone
		if strings.HasPrefix(file.content, marked("")) {
			header = emitters.HeaderFirstLine
		}
		held.Artifacts = append(held.Artifacts, emitters.Artifact{Path: file.path, Content: []byte(file.content), Header: header})
	}
	return sayingWhyEmpty(held), manifest.Inputs{DocumentDigest: m.label, PlanDigest: "plan", MorphicBuild: "emitter", ConfigDigest: "config"}
}

// modelScenario is three generations, run in every order and cut anywhere.
type modelScenario struct {
	name        string
	generations [3]modelGeneration
}

// modelScenarios are the planning model's scenarios (GitHub #2247), in its
// order.
func modelScenarios() []modelScenario {
	return []modelScenario{
		{"change, add, drop", [3]modelGeneration{modelGenerationOf("1", []string{"a.go", "1", "b.go", "1"}), modelGenerationOf("2", []string{"a.go", "2", "c.go", "1"}), modelGenerationOf("3", []string{"c.go", "1"})}},
		{"same files, other inputs", [3]modelGeneration{modelGenerationOf("1", []string{"a.go", "1"}), modelGenerationOf("2", []string{"a.go", "1"}), modelGenerationOf("3", []string{"a.go", "3", "b.json", "{}"}, "b.json")}},
		{"plain file renamed in case", [3]modelGeneration{modelGenerationOf("1", []string{"Cfg.json", "1"}, "Cfg.json"), modelGenerationOf("2", []string{"cfg.json", "2"}, "cfg.json"), modelGenerationOf("3", []string{"z.go", "1"})}},
		{"case rename, changed", [3]modelGeneration{modelGenerationOf("1", []string{"Setup.kt", "1"}), modelGenerationOf("2", []string{"SetUp.kt", "2"}), modelGenerationOf("3", []string{"SETUP.kt", "3"})}},
		{"case rename, unchanged", [3]modelGeneration{modelGenerationOf("1", []string{"Setup.kt", "1"}), modelGenerationOf("2", []string{"SetUp.kt", "1"}), modelGenerationOf("3", []string{"Setup.kt", "1"})}},
		{"case rename, then none held", [3]modelGeneration{modelGenerationOf("1", []string{"Setup.kt", "1", "z.go", "1"}), modelGenerationOf("2", []string{"SetUp.kt", "2", "z.go", "1"}), modelGenerationOf("3", []string{"z.go", "1"})}},
		{"directory renamed in case", [3]modelGeneration{modelGenerationOf("1", []string{"Models/a.go", "1", "Models/b.go", "1"}), modelGenerationOf("2", []string{"models/a.go", "1", "models/b.go", "2"}), modelGenerationOf("3", []string{"MODELS/a.go", "1"})}},
		{"nested directory renamed in case", [3]modelGeneration{modelGenerationOf("1", []string{"Api/Models/x.go", "1"}), modelGenerationOf("2", []string{"api/models/x.go", "1"}), modelGenerationOf("3", []string{"api/Models/y.go", "2"})}},
		{"file to directory and back", [3]modelGeneration{modelGenerationOf("1", []string{"docs", "1"}), modelGenerationOf("2", []string{"docs/index", "2"}), modelGenerationOf("3", []string{"docs", "3"})}},
		{"two deep, dropped", [3]modelGeneration{modelGenerationOf("1", []string{"a/b/c.go", "1", "z.go", "1"}), modelGenerationOf("2", []string{"z.go", "1"}), modelGenerationOf("3", []string{"a/b/c.go", "3"})}},
		{"three deep, dropped", [3]modelGeneration{modelGenerationOf("1", []string{"a/b/c/d.go", "1", "a/x.go", "1"}), modelGenerationOf("2", []string{"a/x.go", "1"}), modelGenerationOf("3", []string{"q.go", "1"})}},
		{"three deep, moved", [3]modelGeneration{modelGenerationOf("1", []string{"a/b/c/d.go", "1"}), modelGenerationOf("2", []string{"q.go", "1"}), modelGenerationOf("3", []string{"a/b/e.go", "1"})}},
		{"three deep, to a file", [3]modelGeneration{modelGenerationOf("1", []string{"a/b/c/d.go", "1", "a/b/c/e.go", "1"}), modelGenerationOf("2", []string{"a/b", "2"}), modelGenerationOf("3", []string{"a", "3"})}},
		{"siblings two deep", [3]modelGeneration{modelGenerationOf("1", []string{"a/b/c.go", "1", "a/d/e.go", "1"}), modelGenerationOf("2", []string{"a/d/e.go", "2"}), modelGenerationOf("3", []string{"a/b/f.go", "1"})}},
		{"every file dropped", [3]modelGeneration{modelGenerationOf("1", []string{"a/b.go", "1", "c.go", "1"}), modelGenerationOf("2", nil), modelGenerationOf("3", []string{"a/b.go", "1"})}},
		{"nested case rename, then none held", [3]modelGeneration{modelGenerationOf("1", []string{"a/b/Setup.kt", "1", "z.go", "1"}), modelGenerationOf("2", []string{"a/b/SetUp.kt", "2", "z.go", "1"}), modelGenerationOf("3", []string{"z.go", "1"})}},
		{"nested case rename, then again", [3]modelGeneration{modelGenerationOf("1", []string{"a/b/Setup.kt", "1"}), modelGenerationOf("2", []string{"a/b/SetUp.kt", "2"}), modelGenerationOf("3", []string{"a/b/SETUP.kt", "2"})}},
		{"directory and file renamed in case", [3]modelGeneration{modelGenerationOf("1", []string{"Api/Setup.kt", "1"}), modelGenerationOf("2", []string{"api/SetUp.kt", "1"}), modelGenerationOf("3", []string{"api/x/SetUp.kt", "3"})}},
		{"three deep, top renamed in case, a file dropped", [3]modelGeneration{modelGenerationOf("1", []string{"A/b/c/d.go", "1", "A/b/e.go", "1"}), modelGenerationOf("2", []string{"a/b/e.go", "1"}), modelGenerationOf("3", []string{"a/b/c/d.go", "3", "a/b/e.go", "1"})}},
		{"directory to file, nested, and back", [3]modelGeneration{modelGenerationOf("1", []string{"a/b/c.go", "1", "a/b/d/e.go", "1"}), modelGenerationOf("2", []string{"a/b", "2"}), modelGenerationOf("3", []string{"a/b/d", "3"})}},
		{"a file where a directory goes, level by level", [3]modelGeneration{modelGenerationOf("1", []string{"a", "1"}), modelGenerationOf("2", []string{"a/b", "2"}), modelGenerationOf("3", []string{"a/b/c", "3"})}},
		{"a directory past ASCII", [3]modelGeneration{modelGenerationOf("1", []string{"café/a.go", "1", "z.go", "1"}), modelGenerationOf("2", []string{"café/a.go", "2", "café/b.go", "1"}), modelGenerationOf("3", []string{"z.go", "1"})}},
		{"a directory renamed in normalization", [3]modelGeneration{modelGenerationOf("1", []string{"café/a.go", "1"}), modelGenerationOf("2", []string{"café/a.go", "2"}), modelGenerationOf("3", []string{"café/a.go", "2"})}},
		{"a file below, then its directory a file", [3]modelGeneration{modelGenerationOf("1", []string{"a/b", "1"}), modelGenerationOf("2", []string{"a", "2"}), modelGenerationOf("3", []string{"x", "3"})}},
		{"a file, then a directory at a colliding path", [3]modelGeneration{modelGenerationOf("1", []string{"a", "1"}), modelGenerationOf("2", []string{"A/b", "2"}), modelGenerationOf("3", []string{"a", "3"})}},
		{"a file two deep, then elsewhere", [3]modelGeneration{modelGenerationOf("1", []string{"b/b", "1"}), modelGenerationOf("2", []string{"x", "2"}), modelGenerationOf("3", []string{"b/b", "3"})}},
	}
}

// modelFold is the model's fold: canonical decomposition, then lower case.
func modelFold(name string) string { return strings.ToLower(pathfold.Decompose(name)) }

// swapCase is Python's str.swapcase over a path.
func swapCase(name string) string {
	return strings.Map(func(character rune) rune {
		switch {
		case unicode.IsUpper(character):
			return unicode.ToLower(character)
		case unicode.IsLower(character):
			return unicode.ToUpper(character)
		default:
			return character
		}
	}, name)
}

// parentOf returns the directory a model path is in, "" for the root.
func parentOf(name string) string {
	if directory := path.Dir(name); directory != "." {
		return directory
	}
	return ""
}

// consistent is the model's tree: files in order, one standing in the way of
// an earlier one left out.
func consistent(files []modelFile) []modelFile {
	var kept []modelFile
	for _, file := range files {
		folded := modelFold(file.path)
		prefixes := map[string]bool{}
		segments := strings.Split(file.path, "/")
		for depth := 1; depth < len(segments); depth++ {
			prefixes[modelFold(strings.Join(segments[:depth], "/"))] = true
		}
		inWay := slices.ContainsFunc(kept, func(earlier modelFile) bool {
			other := modelFold(earlier.path)
			return prefixes[other] || other == folded || strings.HasPrefix(other, folded+"/")
		})
		if !inWay {
			kept = append(kept, file)
		}
	}
	return kept
}

// fileAt builds a root's file at filePath.
func fileAt(filePath, content string) modelFile { return modelFile{path: filePath, content: content} }

// directoryAt builds a root's directory at directoryPath.
func directoryAt(directoryPath string) modelFile {
	return modelFile{path: directoryPath, directory: true}
}

// modelRoot is one root a modelScenario is run over, by name.
type modelRoot struct {
	name  string
	files []modelFile
}

// rootsOf derives the roots a modelScenario is run over: the planning model's
// (GitHub #2247), and one holding a tracked file edited under its marker.
func rootsOf(generations [3]modelGeneration, encoded encodings) []modelRoot {
	first := generations[0].files
	every := everyFile(generations)
	var firstPath string
	if len(first) > 0 {
		firstPath = slices.Min(pathsOf(first))
	}
	later := laterPath(generations)
	directories := directoriesOf(every)
	topDirectories := slices.DeleteFunc(slices.Clone(directories), func(directoryPath string) bool { return strings.Contains(directoryPath, "/") })
	roots := []modelRoot{
		{"empty", nil},
		{"an owner's files beside", []modelFile{fileAt("README.md", "mine"), fileAt("notes/todo.txt", "mine")}},
		{"an owner's file in each directory", consistent(each(directories, func(directoryPath string) modelFile { return fileAt(directoryPath+"/OWNER.txt", "mine") }))},
		{"marked, older, at the first's paths", rewritten(first, marked("0"))},
		{"marked, up to date, at the first's paths", slices.Clone(first)},
		{"marked, older, at every path", consistent(rewritten(every, marked("0")))},
		{"marked, older, elsewhere too", append(rewritten(first, marked("0")), fileAt("old/deep/gone.go", marked("0")), fileAt("legacy.go", marked("0")))},
		{"marked and unmarked, untracked, nested", append(rewritten(first, marked("0")), fileAt("x/y/z/mine.txt", "mine"), fileAt("x/y/old.go", marked("0")))},
		{"marked, older, at a colliding path of each", each(first, func(entry modelFile) modelFile { return fileAt(swapCase(entry.path), marked("0")) })},
		{"marked, up to date, at a colliding path of each", each(first, func(entry modelFile) modelFile { return fileAt(swapCase(entry.path), entry.content) })},
		{"another target's write journal", []modelFile{fileAt(manifest.PendingName, encoded.foreignPending), fileAt("k/a.kt", marked("k"))}},
		{"another target's manifest", []modelFile{fileAt(manifest.FileName, encoded.foreignManifest), fileAt("k/a.kt", marked("k"))}},
		{"an owner's empty directory in each directory", consistent(append(each(directories, func(directoryPath string) modelFile { return directoryAt(directoryPath + "/EMPTY/x") }), directoryAt("keep/empty")))},
		{"an owner's empty directories at every path", consistent(each(every, func(entry modelFile) modelFile { return directoryAt(entry.path + "/sub") }))},
		{"an empty directory at a colliding path of each", consistent(each(topDirectories, func(directoryPath string) modelFile { return directoryAt(swapCase(directoryPath)) }))},
		{"an owner's file in a colliding directory of each directory", consistent(each(topDirectories, func(directoryPath string) modelFile { return fileAt(swapCase(directoryPath)+"/mine.txt", "mine") }))},
		{"an owner's file at a colliding path of each directory", consistent(each(topDirectories, func(directoryPath string) modelFile { return fileAt(swapCase(directoryPath), "mine") }))},
		{"an owner's file under another normalization of each directory", consistent(otherNormalizations(topDirectories))},
	}
	if firstPath != "" {
		roots = append(roots,
			modelRoot{"the first's path tracked, an owner's directory there", []modelFile{fileAt(manifest.FileName, encoded.recording(firstPath)), fileAt(firstPath+"/notes.txt", "mine")}},
			modelRoot{"the first's path tracked, its owner's edit under its marker there", []modelFile{fileAt(manifest.FileName, encoded.recording(firstPath)), fileAt(firstPath, editedUnderItsMarker)}},
			modelRoot{"the first's path tracked, an empty directory there", []modelFile{fileAt(manifest.FileName, encoded.recording(firstPath)), directoryAt(firstPath + "/sub")}})
	}
	roots = append(roots,
		modelRoot{"marked, older, at every path, an owner's file in each directory", consistent(append(rewritten(every, marked("0")), each(directories, func(directoryPath string) modelFile { return fileAt(directoryPath+"/OWNER.txt", "mine") })...))},
		modelRoot{"marked, older, in directories nobody holds, three deep", []modelFile{fileAt("old/deep/er/gone.go", marked("0")), fileAt("old/deep/mine.txt", "mine"), fileAt("old/x.go", marked("0"))}},
		modelRoot{"this target's write journal alone, recording a file there and one gone", []modelFile{fileAt(manifest.PendingName, encoded.ownPending), fileAt("p/q/left.go", marked("9")), directoryAt("p/r")}},
		modelRoot{"an empty directory at every path", each(sortedFiles(every), func(entry modelFile) modelFile { return directoryAt(entry.path) })},
		modelRoot{"an empty directory at a colliding path of each generated path", each(sortedFiles(first), func(entry modelFile) modelFile { return directoryAt(swapCase(entry.path)) })},
		modelRoot{"an owner's file at a colliding path of each generated path", consistent(each(first, func(entry modelFile) modelFile { return fileAt(swapCase(entry.path), "mine") }))},
	)
	if firstPath != "" {
		temporary := join(parentOf(firstPath), manifest.TemporaryName)
		roots = append(roots, modelRoot{"an owner's file at the first's temporary name", []modelFile{fileAt(temporary, "mine")}})
	}
	roots = append(roots,
		modelRoot{"a write journal's temporary file left, no manifest", []modelFile{fileAt(manifest.PendingTemporaryName, `{"sche`)}},
		modelRoot{"a newer manifest", []modelFile{fileAt(manifest.FileName, encoded.newer)}})
	if firstPath != "" {
		roots = append(roots, modelRoot{"unmarked at the first's path", []modelFile{fileAt(firstPath, "mine")}})
	}
	if later != "" {
		roots = append(roots,
			modelRoot{"unmarked at a later path", consistent([]modelFile{fileAt(later, "mine")})},
			modelRoot{"marked, older, at a later path", consistent([]modelFile{fileAt(later, marked("0"))})})
	}
	return roots
}

// everyFile is {**g3, **g2, **g1}: every path of the three in the order a
// Python dict merge inserts them, the first generation's content winning.
func everyFile(generations [3]modelGeneration) []modelFile {
	var order []string
	content := map[string]string{}
	for _, held := range []modelGeneration{generations[2], generations[1], generations[0]} {
		for _, entry := range held.files {
			if _, seen := content[entry.path]; !seen {
				order = append(order, entry.path)
			}
			content[entry.path] = entry.content
		}
	}
	every := make([]modelFile, 0, len(order))
	for _, filePath := range order {
		every = append(every, fileAt(filePath, content[filePath]))
	}
	return every
}

// laterPath is the least path the second or third generation holds that no
// path of the first folds as.
func laterPath(generations [3]modelGeneration) string {
	firstFolds := map[string]bool{}
	for _, entry := range generations[0].files {
		firstFolds[modelFold(entry.path)] = true
	}
	var later []string
	for _, entry := range slices.Concat(generations[1].files, generations[2].files) {
		if !firstFolds[modelFold(entry.path)] {
			later = append(later, entry.path)
		}
	}
	if len(later) == 0 {
		return ""
	}
	return slices.Min(later)
}

// directoriesOf returns every directory a file of files is in, sorted.
func directoriesOf(files []modelFile) []string {
	var directories []string
	for _, entry := range files {
		if directoryPath := parentOf(entry.path); directoryPath != "" && !slices.Contains(directories, directoryPath) {
			directories = append(directories, directoryPath)
		}
	}
	slices.Sort(directories)
	return directories
}

// otherNormalizations returns an owner's file under the other normalization
// of each directory that has one.
func otherNormalizations(directories []string) []modelFile {
	var files []modelFile
	for _, directoryPath := range directories {
		other := norm.NFD.String(directoryPath)
		if other == directoryPath {
			other = norm.NFC.String(directoryPath)
		}
		if other != directoryPath {
			files = append(files, fileAt(other+"/mine.txt", "mine"))
		}
	}
	return files
}

func pathsOf(files []modelFile) []string {
	paths := make([]string, 0, len(files))
	for _, entry := range files {
		paths = append(paths, entry.path)
	}
	return paths
}

func sortedFiles(files []modelFile) []modelFile {
	sorted := slices.Clone(files)
	slices.SortFunc(sorted, func(a, b modelFile) int { return strings.Compare(a.path, b.path) })
	return sorted
}

func rewritten(files []modelFile, content string) []modelFile {
	return each(files, func(entry modelFile) modelFile { return fileAt(entry.path, content) })
}

func each[T any](items []T, build func(T) modelFile) []modelFile {
	made := make([]modelFile, 0, len(items))
	for _, item := range items {
		made = append(made, build(item))
	}
	return made
}

// encodings are the manifests and write journals the roots hold, encoded once.
type encodings struct {
	foreignPending, foreignManifest, ownPending, newer string
	recording                                          func(recordedPath string) string
}
