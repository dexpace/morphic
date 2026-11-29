// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming

import (
	"encoding/json/jsontext"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// reading is what a Namer reads of the way to one position: how the grammar
// reads each position on it (reftable.ReferenceTargetTable.Kinds) and the node
// written at each, the root's first, so kinds[k] and path[k] are what
// tokens[:k] leads to. path ends early where the document holds no node further
// on.
type reading struct {
	kinds []reftable.Kind
	path  []*yaml.Node
}

// read returns the reading of the way to documentPointer, empty for a Namer
// with no table.
func (n *Namer) read(documentPointer reftable.DocumentPointer) reading {
	if n.table == nil {
		return reading{}
	}
	readingValue := reading{kinds: n.table.Kinds(documentPointer)}
	if documentPointer.Doc >= 0 && int(documentPointer.Doc) < n.table.Documents() {
		readingValue.path, _ = n.view(documentPointer.Doc).DocumentPath(n.table.Document(documentPointer.Doc).Root, documentPointer.Pointer)
	}
	return readingValue
}

// Title returns the name the title of the schema at documentPointer gives the
// node built there (titles.at), and false where it gives none, as walking the
// structure to documentPointer reads it.
func (n *Namer) Title(documentPointer reftable.DocumentPointer) (string, bool) {
	hint, _, titled := n.walk(documentPointer)
	if !titled {
		return "", false
	}
	return hint, true
}

// titles reads the title a schema names its node by. It remembers the words
// of each schema node's title (words), those each oneOf or anyOf list's
// branches write (listed), and the names of the component schemas
// (componentNames), each read once, so a title is read once however many
// positions beneath it are named: like a name, none reads more than the
// documents.
type titles struct {
	table      *reftable.ReferenceTargetTable
	statements *statement.MemoizingSchemaReader
	read       map[reftable.DocumentPointer]string
	lists      map[reftable.DocumentPointer]map[string]int
	components map[string]bool
}

// at returns the words of the title the schema at position writes, whose
// pointer spells tokens as pointerOf does, as readingValue reads the way there,
// where they name the node built there; union marks a oneOf or anyOf branch.
// They name none where the grammar reads no schema there or the document holds
// no node; at a component schema, which its key names; where the title has no
// word; and where its words are a component schema's name, or another branch's
// of the list a branch is in (collides). The position then keeps the name it
// has without a title.
func (t *titles) at(position reftable.DocumentPointer, tokens []string, readingValue reading, union bool) string {
	k := len(tokens)
	if k >= len(readingValue.path) || k >= len(readingValue.kinds) || readingValue.kinds[k] != reftable.KindSchema || componentRoot(tokens) {
		return ""
	}
	words := t.words(position, readingValue.path[k])
	if words == "" || t.componentNames()[words] {
		return ""
	}
	if union && t.collides(position, readingValue.path[k-1], words) {
		return ""
	}
	return words
}

// prefixEnds returns pointer spelt as pointerOf spells tokens, its tokens, and
// where the first k of them end in that spelling, ends[k], so the pointer to
// each position on the way to pointer is a slice of one spelling rather than
// joined anew at every step, which copies the prefix at every token. A valid
// pointer is that spelling already, escaping '~' and '/' alone and only as
// "~0" and "~1", so each '/' in it begins a token; one that is not valid is
// spelt anew.
func prefixEnds(pointer jsontext.Pointer, tokens []string) (spelled jsontext.Pointer, ends []int) {
	spelled = pointer
	if !spelled.IsValid() {
		spelled = pointerOf(tokens)
	}
	ends = make([]int, 0, len(tokens)+1)
	for i := range len(spelled) {
		if spelled[i] == '/' {
			ends = append(ends, i)
		}
	}
	return spelled, append(ends, len(spelled))
}

// componentRoot reports whether tokens leads to a component schema, which its
// key names however its title reads (ids.ComponentSchema).
func componentRoot(tokens []string) bool {
	return len(tokens) == componentSchemaTokens && tokens[0] == "components" && tokens[1] == "schemas"
}

// collides reports whether words, the title of the branch at position, of the
// list written as list, would name it as another branch of the list is named:
// a title two branches write names neither, whichever comes first, and one
// spelling a branch's positional name (positionalBranch) is that branch's, its
// own included, which the title would name as its position does.
func (t *titles) collides(position reftable.DocumentPointer, list *yaml.Node, words string) bool {
	holder := reftable.DocumentPointer{Doc: position.Doc, Pointer: position.Pointer.Parent()}
	if t.listed(holder, list)[words] > 1 {
		return true
	}
	index, positional := strings.CutPrefix(words, positionalBranch(""))
	if !positional {
		return false
	}
	j, err := strconv.Atoi(index)
	return err == nil && strconv.Itoa(j) == index && j < len(items(list))
}

// listed returns how many branches of the list written as list at holder
// write a title of each set of words, read once per list.
func (t *titles) listed(holder reftable.DocumentPointer, list *yaml.Node) map[string]int {
	if counted, ok := t.lists[holder]; ok {
		return counted
	}
	counted := map[string]int{}
	for i, item := range items(list) {
		branch := reftable.DocumentPointer{Doc: holder.Doc, Pointer: holder.Pointer + "/" + jsontext.Pointer(strconv.Itoa(i))}
		if words := t.words(branch, nodeview.Deref(item)); words != "" {
			counted[words]++
		}
	}
	t.lists[holder] = counted
	return counted
}

// componentNames returns the canonical name of each component schema a
// document the table holds declares, read once: the names a title gives no
// node, since a declared type is named so.
func (t *titles) componentNames() map[string]bool {
	if t.components != nil {
		return t.components
	}
	t.components = map[string]bool{}
	for id := range t.table.Documents() {
		root := t.table.Document(reftable.DocID(id)).Root
		for _, pair := range nodeview.Pairs(nodeview.Child(nodeview.Child(root, "components"), "schemas")) {
			if words := ir.CanonicalWords(pair.Key); words != "" {
				t.components[words] = true
			}
		}
	}
	return t.components
}

// items returns the items of the sequence node stands for, none where it is no
// sequence: a oneOf or an allOf written as a mapping, which load reports, has
// no branches to read.
func items(node *yaml.Node) []*yaml.Node {
	node = nodeview.Deref(node)
	if node == nil || node.Kind != yaml.SequenceNode {
		return nil
	}
	return node.Content
}

// words returns titleWords of node, the schema written at documentPointer, read
// once per position.
func (t *titles) words(documentPointer reftable.DocumentPointer, node *yaml.Node) string {
	if words, ok := t.read[documentPointer]; ok {
		return words
	}
	words := titleWords(node, t.statements.At(documentPointer))
	t.read[documentPointer] = words
	return words
}

// titleWords returns the words of the title the schema written as node holds:
// its own, else the one the inline conjuncts its statement st lists write
// between them, as the flattening docs/compilers/openapi.md#allof-classification
// gives, since a conjunct describes the instance the schema does. A title
// written beside an entry's $ref is that entry's conjunct's; the schema a $ref
// names lends none, and an entry the statement reads whole, as one whose $ref
// names nothing, lends only its own. It is "" where none writes one with a
// word, and where they write two.
func titleWords(node *yaml.Node, st *statement.Statement) string {
	if words := ownTitle(node); words != "" {
		return words
	}
	found := ""
	for _, conjunct := range st.Entries {
		switch words := ownTitle(conjunct.Node); {
		case words == "":
		case found != "" && words != found:
			return ""
		default:
			found = words
		}
	}
	return found
}

// ownTitle returns the words of the title the schema written as node writes
// itself, read as the parser reads a string field (scalarText).
func ownTitle(node *yaml.Node) string {
	return ir.CanonicalWords(scalarText(nodeview.Child(node, "title")))
}
