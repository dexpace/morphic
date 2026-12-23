// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters

import (
	"errors"
	"fmt"
	"strings"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/pathfold"
	"github.com/dexpace/morphic/pathquote"
)

// node is a segment of the tree one generation's paths make: the spelling
// written first, whether it is a file, and, for a directory, the segments
// beneath it, keyed by their fold (docs/emitters/emit/rules.md).
type node struct {
	children map[string]*node
	spelling string
	file     bool
}

// newDirectory returns a directory spelled spelling, holding nothing yet.
func newDirectory(spelling string) *node {
	return &node{children: make(map[string]*node), spelling: spelling}
}

// checkPaths returns nil for artifacts whose paths keep every rule
// docs/emitters/emit/rules.md states over them, and otherwise an error naming
// the first artifact to break one, its path and the rule. Each path, in the
// order returned, sorts at or after the one before by bytes, is one
// manifest.CheckPath admits, holds only segments pathfold.Portable admits,
// and takes its place in one tree of segments keyed by fold, handing fold
// each segment once.
func checkPaths(artifacts []Artifact, fold func(string) string) error {
	root := newDirectory("")
	previous := ""
	for index, artifact := range artifacts {
		if err := checkPath(root, previous, artifact.Path, fold); err != nil {
			return fmt.Errorf("artifact %d path %s: %w", index, pathquote.Quote(artifact.Path), err)
		}
		previous = artifact.Path
	}
	return nil
}

// checkPath returns nil where artifactPath sorts at or after previous, the
// path before it, is one manifest.CheckPath admits, holds only segments
// pathfold.Portable admits, and takes its place in the tree under root;
// otherwise an error naming the rule it breaks. The
// error of manifest.CheckPath is wrapped as it is, since it quotes the path
// through pathquote, and so is that of pathfold.Portable, which quotes no
// segment: segmentError names it. Portable reads every segment before the
// tree folds any, since the fold reads a byte that is not UTF-8 as U+FFFD and
// so joins names no file system joins.
func checkPath(root *node, previous, artifactPath string, fold func(string) string) error {
	if artifactPath < previous {
		return errors.New("sorts before the path of the artifact before it")
	}
	if err := manifest.CheckPath(artifactPath); err != nil {
		return err
	}
	segments := strings.Split(artifactPath, "/")
	for index, segment := range segments {
		if err := pathfold.Portable(segment); err != nil {
			return segmentError(index, segment, err)
		}
	}
	return placeSegments(root, segments, fold)
}

// placeSegments places the path segments spell in the tree under root: each
// but the last a directory, entered or added, and the last a file added. It
// returns an error naming the first segment the tree refuses. It walks one
// level a segment, so a deep path costs no stack.
func placeSegments(root *node, segments []string, fold func(string) string) error {
	directory := root
	last := len(segments) - 1
	for index, segment := range segments[:last] {
		entered, err := enterDirectory(directory, segment, fold)
		if err != nil {
			return segmentError(index, segment, err)
		}
		directory = entered
	}
	if err := placeFile(directory, segments[last], fold); err != nil {
		return segmentError(last, segments[last], err)
	}
	return nil
}

// segmentError returns err naming the segment at index that broke it, quoted
// on its own, since a deep path is quoted by its tail alone.
func segmentError(index int, segment string, err error) error {
	return fmt.Errorf("segment %d %s: %w", index, quoteBounded(segment), err)
}

// enterDirectory returns the directory segment names beneath directory,
// adding it where nothing beneath folds as segment does. It returns an error
// where what folds alike is a file, or a directory spelled otherwise.
func enterDirectory(directory *node, segment string, fold func(string) string) (*node, error) {
	key := fold(segment)
	existing, found := directory.children[key]
	if !found {
		added := newDirectory(segment)
		directory.children[key] = added
		return added, nil
	}
	if existing.file {
		return nil, fmt.Errorf("a file %s is there, where a directory must pass", quoteBounded(existing.spelling))
	}
	if existing.spelling != segment {
		return nil, fmt.Errorf("the directory is spelled %s already", quoteBounded(existing.spelling))
	}
	return existing, nil
}

// placeFile adds a file named name beneath directory. It returns an error
// where the name is longer than manifest.MaxFileNameBytes, or where a file or
// a directory beneath folds as name does.
func placeFile(directory *node, name string, fold func(string) string) error {
	if len(name) > manifest.MaxFileNameBytes {
		return fmt.Errorf("a file name is longer than %d bytes", manifest.MaxFileNameBytes)
	}
	key := fold(name)
	existing, found := directory.children[key]
	if !found {
		directory.children[key] = &node{spelling: name, file: true}
		return nil
	}
	if existing.file {
		return fmt.Errorf("a file %s is already there", quoteBounded(existing.spelling))
	}
	return fmt.Errorf("a directory %s is already there", quoteBounded(existing.spelling))
}
