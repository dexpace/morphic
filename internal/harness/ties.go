// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// decision is one thing a report carrying a pair states: the member it decided,
// by its ID, passed over what the declaration at passedOver says and chose what
// the one at chosen says (placeOf), each with every index of a reversed
// sequence erased, and what the report says beside those places (sayingOf). A
// member a model brings is named by its first declaration where its type is
// written at several places
// (docs/compilers/openapi.md#allof-redeclared-property), which the reversal
// moves to another entry of that model's allOf, so only the erased place names
// it in both orders.
type decision struct{ member, passedOver, chosen, says string }

// fact is a decision, the report stating it, its two places as written, not
// erased, which tell two entries of one allOf apart, and chosenBy, what an
// untied member's fact is compared by beside its passed-over place
// (chosenPlaces). A member fold's report about two declarations is such a
// report (ir.RelatedPrevailing, ir.RelatedAffectedNode), said once for every model
// composing them, so it states a fact per member it lists.
type fact struct {
	decision
	passedOverAt, chosenAt, chosenBy string
	report                           report
}

// factsOf splits rs into the facts its reports carrying a pair state and the
// reports carrying none, in order: one naming one chosen place, a member at
// least and nothing of another role. written erases the IDs and the places.
func factsOf(rs []report, written sequences) (facts []fact, rest []report) {
	for _, report := range rs {
		chosen, decided, known := report.concerns()
		if !known || len(chosen) != 1 || len(decided) == 0 {
			rest = append(rest, report)
			continue
		}
		passedOverAt, chosenAt := placeOf(report.rebased.Provenance), placeOf(chosen[0])
		for _, member := range decided {
			facts = append(facts, fact{
				member: erase(member.Node, written), passedOver: erase(passedOverAt, written), chosen: erase(chosenAt, written),
				says: sayingOf(report.rebased, member, written), passedOverAt: passedOverAt, chosenAt: chosenAt, report: report,
			})
		}
	}
	return facts, rest
}

// concerns reads what r concerns besides its place, as rebased: the places it
// says were chosen, the entries listing the nodes it says it decided, and
// whether it names nothing of another role.
func (r report) concerns() (chosen, decided []ir.Provenance, known bool) {
	known = true
	for _, related := range r.rebased.Related {
		switch related.Role {
		case ir.RelatedPrevailing:
			chosen = append(chosen, related.Provenance)
		case ir.RelatedAffectedNode:
			decided = append(decided, related.Provenance)
		default:
			known = false
		}
	}
	return chosen, decided, known
}

// placeOf is where provenance locates a declaration, as one string: its
// pointer, then its source, the input that wrote it, whether it has a position,
// and the heuristics that produced what it locates, each of which describes the
// place and so changes sides with it in a mirrored report.
func placeOf(provenance ir.Provenance) string {
	return string(provenance.Pointer) + "\x00" + strconv.Itoa(provenance.Source) + "\x00" + strconv.Itoa(provenance.WrittenBy) + "\x00" +
		strconv.FormatBool(provenance.Position != ir.Position{}) + "\x00" + string(provenance.Inferred)
}

// sayingOf is what diagnostic, a report carrying a pair, says beside its two
// places of the member its entry member lists, as diagnosticKey reads it: its
// severity, its code, and that entry but for its node, each index of a reversed
// sequence, written, erased.
func sayingOf(diagnostic ir.Diagnostic, member ir.Provenance, written sequences) string {
	member.Node, member.Pointer = "", jsontext.Pointer(erase(string(member.Pointer), written))
	return diagnosticKey(ir.Diagnostic{
		Severity: diagnostic.Severity, Code: diagnostic.Code, Related: []ir.Related{{Role: ir.RelatedAffectedNode, Provenance: member}},
	})
}

// tiedBy returns, sorted, the members a tie decided: each one a fact of a, the
// source as written, says it passed over one place and chose another, while a
// fact of b, the source reversed, says it passed over that other and chose the
// first, the two reports saying the same beside those places. Entries of one
// allOf, which only an erased index tells apart, are mirrored where they are as
// written. A tie is what the compiler reports as one in both orders, and only a
// message, not read, says what it is over (GitHub #2340).
func tiedBy(a, b []fact) []string {
	mirrored, exactly := make(map[decision]bool, len(b)), make(map[decision]bool, len(b))
	for _, fact := range b {
		mirrored[decision{member: fact.member, passedOver: fact.chosen, chosen: fact.passedOver, says: fact.says}] = true
		exactly[decision{member: fact.member, passedOver: fact.chosenAt, chosen: fact.passedOverAt, says: fact.says}] = true
	}
	var tied []string
	for _, fact := range a {
		apart := fact.passedOver != fact.chosen || exactly[decision{member: fact.member, passedOver: fact.passedOverAt, chosen: fact.chosenAt, says: fact.says}]
		if mirrored[fact.decision] && apart {
			tied = append(tied, fact.member)
		}
	}
	slices.Sort(tied)
	return slices.Compact(tied)
}

// codeConflictingRedeclaration is the code of a member fold's report of two
// declarations that cannot both hold (tiedByConflictsAlone).
const codeConflictingRedeclaration = "openapi/conflicting-redeclaration"

// tiedByConflictsAlone returns the members of tied, sorted, that no tie a
// report other than a conflict states decides (tiedBy over a and b without
// their conflicts). A conflict decides what a member takes of two declarations
// that cannot both hold. Any other report carrying a pair is about what the
// member folds over every declaration, its docs, deprecation and XML hints
// among them, which such a tie decides (statedOf). Only its message says which
// detail it is about, so a tie over a default, an example or a type the two
// declarations share values of decides those too (GitHub #2340).
func tiedByConflictsAlone(tied []string, a, b []fact) []string {
	isConflict := func(factValue fact) bool { return factValue.report.rebased.Code == codeConflictingRedeclaration }
	byOthers := tiedBy(slices.DeleteFunc(slices.Clone(a), isConflict), slices.DeleteFunc(slices.Clone(b), isConflict))
	return slices.DeleteFunc(slices.Clone(tied), func(member string) bool {
		_, decided := slices.BinarySearch(byOthers, member)
		return decided
	})
}

// unpairedFacts returns the reports of a and of b stating a fact the other side
// does not, of a member no tie decided (tied, sorted): facts pair one to one by
// member, passed-over place, what the report says, and the place chosen or the
// node a fold minted (chosenPlaces). A tied member's facts are not compared, so
// a third declaration's report dropped in one order passes.
func unpairedFacts(a, b []fact, tied []string) (left, right []report) {
	return factsWithout(a, b, tied), factsWithout(b, a, tied)
}

// factsWithout returns, once each and in order, the reports of a stating a fact
// of an untied member left once each fact of b takes one of a of its member,
// passed-over place and what its report says beside its places, and chosenBy.
func factsWithout(a, b []fact, tied []string) []report {
	type openKey struct{ member, at, says string }
	open := map[openKey][]string{}
	for _, fact := range b {
		key := openKey{fact.member, fact.passedOver, fact.says}
		open[key] = append(open[key], fact.chosenBy)
	}
	var out []report
	seen := map[string]bool{}
	for _, fact := range a {
		key := openKey{fact.member, fact.passedOver, fact.says}
		if _, isTied := slices.BinarySearch(tied, fact.member); isTied {
			continue
		}
		if i := slices.Index(open[key], fact.chosenBy); i >= 0 {
			open[key] = slices.Delete(open[key], i, i+1)
			continue
		}
		if !seen[fact.report.key] {
			seen[fact.report.key] = true
			out = append(out, fact.report)
		}
	}
	return out
}

// chosenPlaces returns facts, each with chosenBy set to its chosen place,
// erased: of the declarations agreeing with the one chosen, a report names the
// first written, in either order, which only the index of an entry of a
// reversed allOf tells apart
// (docs/compilers/openapi.md#allof-redeclared-property). Where the fold minted
// the node the member takes, as held, its compile's members, reads it, chosenBy
// is that node: of declarations that intersect, each holding as many, the later
// is chosen, so which one a report names follows the order, and a report there
// naming as chosen a declaration the fold dropped passes.
func chosenPlaces(facts []fact, held map[string]held) []fact {
	out := slices.Clone(facts)
	for i := range out {
		out[i].chosenBy = out[i].chosen
		if takes, _, _ := strings.Cut(held[out[i].member].takes, " "); composed(takes) {
			out[i].chosenBy = takes
		}
	}
	return out
}

// held is what a document shows of one member that folds declarations: the
// type it takes, and the type each declaration it overrides names, by that
// declaration's pointer. A type is its target, erased, and whether it admits
// null. target is the member's target as its document names it.
type held struct {
	takes  string
	target ir.TypeID
	said   map[string]string
}

// heldBy maps the ID, erased in seqs, of each member of doc's models' shapes
// that overrides a declaration to what doc shows of it, each declaration's
// pointer rebased from the coordinates of from, when given, to those of the
// source as written; a nil doc, as a refused compile leaves, shows nothing.
func heldBy(doc *ir.Document, seqs, from sequences) map[string]held {
	out := map[string]held{}
	if doc == nil {
		return out
	}
	typeOf := func(property *ir.Property) string {
		return erase(string(property.Type.Target), seqs) + " " + strconv.FormatBool(property.Type.Nullable)
	}
	for id, td := range doc.Types {
		if _, isModel := td.(*ir.Model); !isModel {
			continue
		}
		for _, flatProperty := range ir.FlattenedProperties(doc.Types, id).Properties {
			if flatProperty.Owner != id || len(flatProperty.Overridden) == 0 {
				continue
			}
			heldValue := held{
				takes: typeOf(flatProperty.Property), target: flatProperty.Property.Type.Target,
				said: make(map[string]string, len(flatProperty.Overridden)),
			}
			for _, propertyDecl := range flatProperty.Overridden {
				heldValue.said[rebase(string(propertyDecl.Property.Provenance.Pointer), from)] = typeOf(propertyDecl.Property)
			}
			out[erase(string(flatProperty.Property.ID), seqs)] = heldValue
		}
	}
	return out
}

// contradicted returns a line for each tied member (tied, sorted) that holds,
// in each order, exactly the type of the declaration its report says it passed
// over there: as written the type the declaration at passedOver names, and
// reversed the one at chosen, the two differing. A tie trades one declaration's
// say for the other's, so such a member took the passed-over one's in both
// orders. It reads the two declarations as written and each compile's members
// (heldBy), so it checks a member only where both are declarations its
// flattening overrides, named by their own pointers.
func contradicted(written, reversed map[string]held, stated []fact, tied []string) []string {
	if len(tied) == 0 {
		return nil
	}
	var out []string
	for _, fact := range stated {
		if _, isTied := slices.BinarySearch(tied, fact.member); !isTied {
			continue
		}
		held, heldValue := written[fact.member], reversed[fact.member]
		passedOverType, saysPassedOver := held.said[pointerOf(fact.passedOverAt)]
		chosenType, saysChosen := held.said[pointerOf(fact.chosenAt)]
		if saysPassedOver && saysChosen && passedOverType != chosenType && held.takes == passedOverType && heldValue.takes == chosenType {
			out = append(out, fact.member+" takes in each order the type of the declaration its report says lost: "+
				strconv.Quote(passedOverType)+" as written, at "+pointerOf(fact.passedOverAt)+", and "+strconv.Quote(chosenType)+" reversed, at "+pointerOf(fact.chosenAt))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// alikeByOrder returns a line for each member of written, the compile as
// written (first), taking in reversed (second) another node saying the same
// (contentOf): a choice among alike nodes by order. A tie explains
// it only where it decided the member (tied, sorted), as contentOf reads no
// bound, default or note a report may set two nodes apart by, or where the
// member's declarations differ only where a tied or settled member is
// declared (cascaded): a model composing a tied member's model takes the
// member as the tie settled it. members are those members' pointers, erased
// in seqs and sorted.
func alikeByOrder(first, second *ir.Document, written, reversed map[string]held, tied, members []string, seqs sequences) []string {
	var out []string
	for _, member := range slices.Sorted(maps.Keys(written)) {
		asWritten, reversedValue := written[member], reversed[member]
		_, isTied := slices.BinarySearch(tied, member)
		if isTied || reversedValue.target == "" || asWritten.takes == reversedValue.takes ||
			contentOf(first, asWritten.target, 0) != contentOf(second, reversedValue.target, 0) ||
			cascaded(asWritten, reversedValue, members, seqs) {
			continue
		}
		out = append(out, member+" takes "+strconv.Quote(asWritten.takes)+" as written and "+strconv.Quote(reversedValue.takes)+
			" reversed, two nodes saying the same, and no tie changed what its declarations name")
	}
	return out
}

// cascaded reports whether the declarations a member overrides, as written and
// reversed (held.said, each by its pointer as written), name the same types
// in both orders but where a member a tie decided or settled is declared
// (members, erased in seqs and sorted), one at least: the member's choice
// among them follows that tie. One whose declarations name the same in both
// is no cascade, so a choice that differs is the order's.
func cascaded(written, reversed held, members []string, seqs sequences) bool {
	declarations := maps.Clone(written.said)
	maps.Copy(declarations, reversed.said)
	differs := false
	for _, at := range slices.Sorted(maps.Keys(declarations)) {
		writtenSays, inWritten := written.said[at]
		reversedSays, inReversed := reversed.said[at]
		if inWritten && inReversed && writtenSays == reversedSays {
			continue
		}
		if !atMemberOf(members, at, seqs) {
			return false
		}
		differs = true
	}
	return differs
}

// atMemberOf reports whether the declaration at pointer, as written, is a
// member a tie decided or settled, by its pointer erased in seqs (members,
// sorted).
func atMemberOf(members []string, pointer string, seqs sequences) bool {
	_, found := slices.BinarySearch(members, erase(pointer, seqs))
	return found
}

// maxContentDepth bounds contentOf's descent through what a model's members
// and a list's elements name.
const maxContentDepth = 8

// contentOf is what the node id of doc says, without where it is written: a
// model's members and a list's elements read through, to maxContentDepth, and
// any other node by its ID, which a primitive and a component share between
// the two compiles.
func contentOf(doc *ir.Document, id ir.TypeID, depth int) string {
	if depth > maxContentDepth {
		return "deep"
	}
	switch td := doc.Types[id].(type) {
	case *ir.Model:
		members := make([]string, len(td.Properties))
		for i, property := range td.Properties {
			members[i] = property.WireName + ":" + contentOf(doc, property.Type.Target, depth+1)
		}
		slices.Sort(members)
		return "model{" + strings.Join(members, ",") + "}"
	case *ir.List:
		return "list<" + contentOf(doc, td.ElementType.Target, depth+1) + ">"
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return string(id)
}

// pointerOf is the pointer of a place placeOf wrote.
func pointerOf(place string) string {
	pointer, _, _ := strings.Cut(place, "\x00")
	return pointer
}

// statedAlone returns the members of stated, sorted, that no other tie reaches
// in doc: none overriding a declaration a tie decided (tied, every tied node,
// sorted), which reads what that tie decided. A conflict decides what the
// member takes of two declarations, not its docs, deprecation, name or XML
// hints (rewriter.statedOf), which fold over every declaration, two giving one
// differently drawing a report of their own, a tie of another code
// (tiedByConflictsAlone, docs/compilers/openapi.md#allof-redeclared-property).
// IDs are erased in seqs, doc's coordinates; a nil doc removes none.
func statedAlone(stated, tied []string, doc *ir.Document, seqs sequences) []string {
	if len(stated) == 0 || doc == nil {
		return stated
	}
	reached := map[string]bool{}
	for id, td := range doc.Types {
		if _, isModel := td.(*ir.Model); !isModel {
			continue
		}
		for _, flatProperty := range ir.FlattenedProperties(doc.Types, id).Properties {
			settled := slices.ContainsFunc(flatProperty.Overridden, func(propertyDecl ir.PropertyDecl) bool {
				_, isTied := slices.BinarySearch(tied, erase(string(propertyDecl.Property.ID), seqs))
				return isTied
			})
			if flatProperty.Owner == id && settled {
				reached[erase(string(flatProperty.Property.ID), seqs)] = true
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(stated), func(member string) bool { return reached[member] })
}
