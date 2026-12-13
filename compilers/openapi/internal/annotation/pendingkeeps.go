// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/ir"
)

// ConjunctRole is how one conjunct writing a node relates to the position the
// node lowers (docs/compilers/openapi.md#allof-inline-residue).
type ConjunctRole uint8

const (
	// WritesAtPosition is the schema written at the position, or the carrier
	// holding it: the outermost conjunct of every node.
	WritesAtPosition ConjunctRole = iota + 1
	// WritesLoweredFrom is an inline allOf entry the position lowers from: its
	// inline principal, or a wrapper out of whose allOf the principal is
	// flattened, each around the entries written inside it.
	WritesLoweredFrom
	// WritesBeside is any other allOf entry: one the position composes or
	// refines beside its principal, or a $ref entry naming nothing.
	WritesBeside
)

// ConjunctIndex is where a conjunct site sits among the conjuncts of the allOf
// its position writes: the zero value (UnlistedEntry) names no listed entry,
// BesideAllOf names the keywords written beside the allOf, and EntryConjunct
// names a flattened entry index (stored shifted by 2).
type ConjunctIndex int

const (
	// UnlistedEntry is the place of an allOf entry the flattened entries do
	// not list, and the zero default. It names no index, and sorts before
	// BesideAllOf and every listed entry.
	UnlistedEntry ConjunctIndex = 0
	// BesideAllOf is the place of the keywords written beside the allOf: the
	// position's own.
	BesideAllOf ConjunctIndex = 1
)

// EntryConjunct returns the ConjunctIndex for the flattened allOf entry at
// index.
func EntryConjunct(index int) ConjunctIndex {
	return ConjunctIndex(index + 2)
}

// Entry returns the index of the entry place names among the allOf's entries
// as flattened, and whether it names one: UnlistedEntry and BesideAllOf name
// none.
func (place ConjunctIndex) Entry() (int, bool) {
	if place < 2 {
		return 0, false
	}
	return int(place) - 2, true
}

// ConjunctSite is one conjunct writing a node: where it is written, which no
// other conjunct of the node shares, how it relates to the position (Role),
// the key what it keeps apart from another conjunct is held under (EntryKey,
// "" for the position) and where it is among the allOf's conjuncts (Order).
type ConjunctSite struct {
	Pointer  jsontext.Pointer
	EntryKey string
	Order    ConjunctIndex
	Role     ConjunctRole
}

// contains reports whether s lies around other: the position around every
// conjunct, and an entry the position lowers from around each written inside
// it.
func (s ConjunctSite) contains(other ConjunctSite) bool {
	switch s.Role {
	case WritesAtPosition:
		return true
	case WritesLoweredFrom:
		return s.Pointer.Contains(other.Pointer)
	default:
		return s.Pointer == other.Pointer
	}
}

// KeepingID identifies a caller-owned keyword keeping that writes a group of
// settled keywords onto a node's Unmodeled and returns their diagnostics
// (GitHub #2422). Zero means no external keeping: the pending keep writes its
// own Value and emits its own Report.
type KeepingID int

// EntryID identifies a caller-owned allOf-entry reporter that builds
// diagnostics when an entry settles whole or apart. Zero means no reporter.
type EntryID int

// MuteGroup identifies a caller-owned diagnostic filter applied to reports
// produced by the tagged pending keeps and entries. Zero means no filter.
type MuteGroup int

// pendingKeeping keys the keywords one KeepingID keeps plain, apart from those
// it keeps for the position to report.
type pendingKeeping struct {
	keeping    KeepingID
	atPosition bool
}

// apartGroup groups pending keeps settled apart at one site into readings for
// SettlementReportApart: an explicit AsOneReading takes precedence over
// KeepingID.
type apartGroup struct {
	reading *reading
	keeping KeepingID
}

// KeptKeywordSource is where a pending keep comes from, which says how the
// node settling it places and reports its value.
type KeptKeywordSource uint8

const (
	// KeptByReader is a reader's keep of a keyword: its own report draws it
	// where the value is kept under its own key, and the report of the allOf
	// entry writing it names it where that entry holds it apart or whole.
	KeptByReader KeptKeywordSource = iota + 1
	// KeptByBuild is what the build of the node kept on it: the report the
	// build drew is drawn wherever the value is kept, apart or whole too, so no
	// report of the allOf entry writing it names it again.
	KeptByBuild
	// KeptByFold is a folded allOf entry's keep, of a value read as written
	// beside the allOf: the entry kept whole holds it and names it, and reads
	// no reason from it, since what the entry folds is typed as any entry's is.
	KeptByFold
	// ConsumedIntoNode is no keep but a value read into the node, which holds
	// its key's one value: a value written otherwise is kept apart, and this
	// one is written nowhere.
	ConsumedIntoNode
)

// PendingKeep is what one conjunct writing a node keeps of one key, until the
// node settles (PendingKeeps): kept as written where the conjunct is the
// node's only one, and otherwise as the settlement places it, under its own
// key, apart under its conjunct's entry key, or in its conjunct's entry kept
// whole.
type PendingKeep struct {
	// Written is the node the value is written as, nil where unknown: the
	// settlement renders it into an empty Value, and warns of each vendor
	// extension it leaves out where the value is kept apart.
	Written *yaml.Node
	// reading names the one reading the pending keep is reported with where kept
	// apart (AsOneReading), nil for its keeping's own.
	reading *reading
	// Key is the Unmodeled key the value is kept under where kept as written
	// (EntryKey).
	Key string
	// Keyword is the keyword the value is written under.
	Keyword string
	// Modifies is the key of the bound a boolean exclusive flag modifies, with
	// whose pending keeps it settles as one, and empty for any other value.
	Modifies string
	// Reason is why the value is kept.
	Reason ir.UnmodeledReason
	// Provenance is where the value is written, which the entry keeping it
	// carries.
	Provenance ir.Provenance
	// Value is the value as the conjunct keeps it written flat, empty where
	// Written alone holds it.
	Value jsontext.Value
	// Report is what the conjunct reports of the value kept as written, unless
	// Keeping reports it.
	Report []ir.Diagnostic
	// WrittenBy is the conjunct of the node that keeps the value.
	WrittenBy ConjunctSite
	// Keeping identifies the caller-owned keeping that writes the value and
	// reports it with the others it keeps, zero where written under Key as
	// pending.
	Keeping KeepingID
	// Mute identifies the caller-owned diagnostic filter for this keep's
	// reports (MuteReports), zero when unmuted.
	Mute MuteGroup
	// Source is where the value comes from, which says how the settlement
	// places and reports it.
	Source KeptKeywordSource
	// KeptAtEveryConjunctSite says the value is kept wherever a conjunct
	// writes it, never dropped because another conjunct's entry, kept whole or
	// lying around it, holds the same value: a promotion reads its key at each.
	KeptAtEveryConjunctSite bool
}

// reading is one reading of one conjunct, the pending keeps of which are
// reported together where kept apart.
type reading struct{ _ byte }

// AsOneReading marks every pending keep in pendingKeeps as one reading of its
// conjunct, reported together where kept apart.
func (pendingKeeps *PendingKeeps) AsOneReading() {
	one := &reading{}
	for i := range pendingKeeps.pendingKeeps {
		pendingKeeps.pendingKeeps[i].reading = one
	}
}

// KeptAllOfEntry is an allOf entry writing to a node: the entry as written
// (Whole, nil where no JSON holds it), kept whole under its site's key where
// KeptWhole says a cause read before lowering does or a keyword it keeps
// collides with another conjunct's, only one another conjunct keeps where
// AgainstKept says so, and the reporter IDs for what its key holds, whole or
// apart. Dropped lists the vendor extensions Whole leaves out that no reading
// of the entry reports, each warned of where the entry is kept whole.
type KeptAllOfEntry struct {
	Provenance  ir.Provenance
	Whole       jsontext.Value
	Dropped     []DroppedExtension
	Site        ConjunctSite
	WholeReport EntryID
	ApartReport EntryID
	Mute        MuteGroup
	KeptWhole   bool
	AgainstKept bool
}

// SettlementStepKind names the action one step of a SettlementPlan performs.
type SettlementStepKind uint8

const (
	// SettlementDiagnostics emits pre-rendered diagnostics already attached to
	// pending keeps or raised by settlement itself.
	SettlementDiagnostics SettlementStepKind = iota + 1
	// SettlementKeeping invokes the caller's keeping identified by Keeping for
	// Keywords, writing onto the node's Unmodeled and emitting its diagnostics.
	SettlementKeeping
	// SettlementReportWhole emits the caller's whole-entry report identified by
	// Entry for Keywords under Reason.
	SettlementReportWhole
	// SettlementReportApart emits the caller's apart-entry report identified by
	// Entry for Keywords.
	SettlementReportApart
)

// SettlementStep is one ordered step of a SettlementPlan. Executing every step
// in order writes any keeping-owned entries onto the node's Unmodeled and
// collects all diagnostics in exact settlement order. When Mute is non-zero,
// filter step diagnostics before applying AtPosition (ReportedAt).
type SettlementStep struct {
	Reason           ir.UnmodeledReason
	Diagnostics      []ir.Diagnostic
	Keywords         []string
	Keeping          KeepingID
	Entry            EntryID
	Mute             MuteGroup
	Kind             SettlementStepKind
	AtPosition       bool
	CollidedWithNode bool
}

// SettlementPlan is the pure data result of PendingKeeps.Settle. Unmodeled
// holds every entry settled directly (plain keeps without a KeepingID and
// whole or apart allOf entries); Steps carries every keeping write, entry
// report, and pre-rendered diagnostic in exact settlement order; RelocatedKeys
// lists keys written by a KeepingID whose Provenance must be set to Position
// after all Steps run.
type SettlementPlan struct {
	Unmodeled     ir.Unmodeled
	Position      ir.Provenance
	Steps         []SettlementStep
	RelocatedKeys []string
}

// ReportedAt returns a copy of diags with every diagnostic's Provenance set to
// position, or nil when diags is empty. Callers apply this to steps marked
// AtPosition after any MuteGroup filter.
func ReportedAt(diags []ir.Diagnostic, position ir.Provenance) []ir.Diagnostic {
	if len(diags) == 0 {
		return nil
	}
	out := slices.Clone(diags)
	for i := range out {
		out[i].Provenance = position
	}
	return out
}

// PendingKeeps is a node's pending keeps: what each of its conjuncts keeps,
// settled once into a pure SettlementPlan
// (docs/compilers/openapi.md#allof-inline-residue). The zero value is empty.
// It settles once: Add and AddEntry record nothing after Settle.
type PendingKeeps struct {
	pendingKeeps []PendingKeep
	entries      []KeptAllOfEntry
	settled      bool
}

// Add records pendingKeep. A pending keep with no value keeps nothing and is
// refused, and so is every pending keep once pendingKeeps has settled.
func (pendingKeeps *PendingKeeps) Add(pendingKeep PendingKeep) {
	if pendingKeeps.settled || len(pendingKeep.Value) == 0 && pendingKeep.Written == nil || pendingKeep.Key == "" {
		return
	}
	pendingKeeps.pendingKeeps = append(pendingKeeps.pendingKeeps, pendingKeep)
}

// AddEntry records entry, unless pendingKeeps has settled. Records of one site
// merge once, when the pending keeps settle (completeEntry), since a scan of
// the entries per record would be quadratic in them.
func (pendingKeeps *PendingKeeps) AddEntry(entry KeptAllOfEntry) {
	if pendingKeeps.settled {
		return
	}
	pendingKeeps.entries = append(pendingKeeps.entries, entry)
}

// completeEntry is held, a record of one site, completed by entry, a later
// one: kept whole where either says, with the non-zero reporter and mute IDs
// the later one gives.
func completeEntry(held, entry KeptAllOfEntry) KeptAllOfEntry {
	held.KeptWhole = held.KeptWhole || entry.KeptWhole
	held.AgainstKept = held.AgainstKept || entry.AgainstKept
	if len(held.Whole) == 0 {
		held.Whole = entry.Whole
	}
	if len(entry.Dropped) > 0 {
		held.Dropped = entry.Dropped
	}
	if entry.WholeReport != 0 {
		held.WholeReport = entry.WholeReport
	}
	if entry.ApartReport != 0 {
		held.ApartReport = entry.ApartReport
	}
	if entry.Mute != 0 {
		held.Mute = entry.Mute
	}
	return held
}

// AddAll records what other holds after what pendingKeeps holds, in order:
// each of its entries as AddEntry records one, and each of its pending keeps as
// Add does.
func (pendingKeeps *PendingKeeps) AddAll(other PendingKeeps) {
	if pendingKeeps.settled {
		return
	}
	pendingKeeps.entries = slices.Grow(pendingKeeps.entries, len(other.entries))
	for _, entry := range other.entries {
		pendingKeeps.AddEntry(entry)
	}
	pendingKeeps.pendingKeeps = slices.Grow(pendingKeeps.pendingKeeps, len(other.pendingKeeps))
	for _, pendingKeep := range other.pendingKeeps {
		pendingKeeps.Add(pendingKeep)
	}
}

// MuteReports marks every pending keep and entry currently in pendingKeeps
// with group, so the caller can filter their settled diagnostics under that
// group.
func (pendingKeeps *PendingKeeps) MuteReports(group MuteGroup) {
	for i := range pendingKeeps.pendingKeeps {
		pendingKeeps.pendingKeeps[i].Mute = group
	}
	for i := range pendingKeeps.entries {
		pendingKeeps.entries[i].Mute = group
	}
}

// Keywords returns the keywords pendingKeeps keeps, by its conjuncts' pending
// keeps, each once, in the order first added.
func (pendingKeeps *PendingKeeps) Keywords() []string {
	if len(pendingKeeps.pendingKeeps) == 0 {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, pendingKeep := range pendingKeeps.pendingKeeps {
		if pendingKeep.Source != ConsumedIntoNode && !seen[pendingKeep.Keyword] {
			seen[pendingKeep.Keyword] = true
			out = append(out, pendingKeep.Keyword)
		}
	}
	return out
}

// KeptUnderOwnKeyAt returns the keywords pendingKeeps holds written on the
// schema at pointer and kept there under their own key, each once, in the order
// first pending: a conjunct's own reading of a keyword is no keep.
func (pendingKeeps *PendingKeeps) KeptUnderOwnKeyAt(pointer jsontext.Pointer) []string {
	var out []string
	for _, pendingKeep := range pendingKeeps.pendingKeeps {
		if pendingKeep.Source != ConsumedIntoNode && pendingKeep.Key == EntryKey("", pendingKeep.Keyword) && pendingKeep.Provenance.Pointer == jsonpointer.Append(pointer, pendingKeep.Keyword) &&
			!slices.Contains(out, pendingKeep.Keyword) {
			out = append(out, pendingKeep.Keyword)
		}
	}
	return out
}

// Empty reports whether pendingKeeps holds nothing.
func (pendingKeeps *PendingKeeps) Empty() bool {
	return len(pendingKeeps.pendingKeeps) == 0 && len(pendingKeeps.entries) == 0
}

// Settle groups the pending keeps by key, a bound with its boolean flag as one
// unit, and compares the conjuncts' values by rendering, member order aside.
// One value is one entry, the outermost conjunct's, at position where no
// conjunct surrounds the others; several are the outermost's under the plain
// key and each other conjunct's under its entry key, whole for an entry nothing
// lowers from. It returns a pure SettlementPlan and leaves pendingKeeps
// settled, refusing what is added to it after.
func (pendingKeeps *PendingKeeps) Settle(position ir.Provenance) SettlementPlan {
	pendingKeeps.settled = true
	if pendingKeeps.Empty() {
		return SettlementPlan{Position: position}
	}
	keepSettlement := newSettlement(pendingKeeps)
	keepSettlement.markWhole()
	for _, unit := range keepSettlement.units {
		keepSettlement.settleUnit(unit)
	}
	return buildSettlementPlan(keepSettlement, position)
}

// settlement decides how every pending keep and entry settles (Phase 1 of
// Settle), each unit's parts in the order first added and settled indexed as
// pendingKeeps.
type settlement struct {
	entries          map[jsontext.Pointer]KeptAllOfEntry
	bySite           map[jsontext.Pointer][]int
	whole            map[jsontext.Pointer]bool
	collided         map[jsontext.Pointer]bool
	collidedWithKept map[jsontext.Pointer]bool
	wholeRendering   map[jsontext.Pointer]string
	pendingKeeps     []PendingKeep
	order            []jsontext.Pointer
	units            [][]*conjunctPart
	wholeLowered     []ConjunctSite
	settled          []pendingKeepSettlement
}

// planBuilder constructs the pure SettlementPlan from a decided settlement
// (Phase 2 of Settle).
type planBuilder struct {
	entries          map[jsontext.Pointer]KeptAllOfEntry
	bySite           map[jsontext.Pointer][]int
	whole            map[jsontext.Pointer]bool
	collided         map[jsontext.Pointer]bool
	collidedWithKept map[jsontext.Pointer]bool
	apartBy          map[jsontext.Pointer][]int
	pending          map[pendingKeeping][]string
	written          map[jsontext.Pointer]bool
	plan             SettlementPlan
	pendingKeeps     []PendingKeep
	order            []jsontext.Pointer
	settled          []pendingKeepSettlement
}

// pendingKeepSettlement is what one pending keep settled as: its placement,
// the pointer of the entry whose key holds it where placed apart, whether its
// reports are drawn at the position (reportAtPosition) and its entry placed
// there (relocated), whether no JSON holds its value, and the vendor extensions
// its value, rendered from the node it is written as, leaves out.
type pendingKeepSettlement struct {
	apartAt    jsontext.Pointer
	dropped    []DroppedExtension
	placed     placement
	atPosition bool
	relocated  bool
	unrendered bool
}

// conjunctPart is what one conjunct writes of one unit: the pending keeps, by
// index, and their rendering, member order aside.
type conjunctPart struct {
	members  []int
	render   string
	site     ConjunctSite
	every    bool
	consumed bool
}

// placement is what a pending keep settled as. The zero value (placedNowhere)
// drops a keep that is held elsewhere.
type placement uint8

const (
	// placedNowhere is a pending keep dropped as one part of a value kept
	// elsewhere.
	placedNowhere placement = iota
	// placedPlain is a pending keep kept under its own key.
	placedPlain
	// placedApart is a pending keep kept under its conjunct's entry key.
	placedApart
	// placedWhole is a pending keep its conjunct's entry holds, kept whole.
	placedWhole
)

// unitSite keys the part of one unit by one conjunct.
type unitSite struct {
	unit string
	site jsontext.Pointer
}

// newSettlement groups pending keeps into parts by unit and conjunct.
func newSettlement(pendingKeeps *PendingKeeps) *settlement {
	keepSettlement := &settlement{
		pendingKeeps:     pendingKeeps.pendingKeeps,
		entries:          make(map[jsontext.Pointer]KeptAllOfEntry, len(pendingKeeps.entries)),
		bySite:           map[jsontext.Pointer][]int{},
		whole:            map[jsontext.Pointer]bool{},
		collided:         map[jsontext.Pointer]bool{},
		collidedWithKept: map[jsontext.Pointer]bool{},
		settled:          make([]pendingKeepSettlement, len(pendingKeeps.pendingKeeps)),
		wholeRendering:   map[jsontext.Pointer]string{},
	}
	for _, entry := range pendingKeeps.entries {
		if held, seen := keepSettlement.entries[entry.Site.Pointer]; seen {
			keepSettlement.entries[entry.Site.Pointer] = completeEntry(held, entry)
			continue
		}
		keepSettlement.entries[entry.Site.Pointer] = entry
		keepSettlement.order = append(keepSettlement.order, entry.Site.Pointer)
	}
	keepSettlement.groupUnits()
	keepSettlement.renderWrittenNodes()
	for _, unit := range keepSettlement.units {
		for _, part := range unit {
			part.render = keepSettlement.renderOf(part)
		}
	}
	return keepSettlement
}

// groupUnits groups pending keeps by settlement unit and conjunct site.
func (keepSettlement *settlement) groupUnits() {
	byUnit := map[string]int{}
	parts := map[unitSite]*conjunctPart{}
	for i, pendingKeep := range keepSettlement.pendingKeeps {
		keepSettlement.bySite[pendingKeep.WrittenBy.Pointer] = append(keepSettlement.bySite[pendingKeep.WrittenBy.Pointer], i)
		keepSettlement.settled[i].apartAt = pendingKeep.WrittenBy.Pointer
		unit := cmp.Or(pendingKeep.Modifies, pendingKeep.Key)
		at, seen := byUnit[unit]
		if !seen {
			at = len(keepSettlement.units)
			byUnit[unit] = at
			keepSettlement.units = append(keepSettlement.units, nil)
		}
		key := unitSite{unit: unit, site: pendingKeep.WrittenBy.Pointer}
		if part, held := parts[key]; held {
			keepSettlement.addTo(part, i)
			continue
		}
		part := &conjunctPart{site: pendingKeep.WrittenBy, members: []int{i}, every: pendingKeep.KeptAtEveryConjunctSite, consumed: pendingKeep.Source == ConsumedIntoNode}
		parts[key] = part
		keepSettlement.units[at] = append(keepSettlement.units[at], part)
	}
}

// renderWrittenNodes renders each pending keep's Written node under its
// keyword's drop mode, recording any dropped extensions and unrenderable state.
func (keepSettlement *settlement) renderWrittenNodes() {
	for i, pendingKeep := range keepSettlement.pendingKeeps {
		if pendingKeep.Written == nil {
			continue
		}
		raw, dropped, err := RenderKeywordDroppingExtensions(pendingKeep.Keyword, pendingKeep.Written)
		keepSettlement.settled[i].dropped = dropped
		if len(pendingKeep.Value) == 0 {
			keepSettlement.pendingKeeps[i].Value, keepSettlement.settled[i].unrendered = raw, err != nil || len(raw) == 0
		}
	}
}

// addTo adds the pending keep at index to part, its conjunct's part of the
// pending keep's unit: what a conjunct keeps of a key takes the place of what
// it reads of it, and a second reading of a key it holds already adds nothing.
func (keepSettlement *settlement) addTo(part *conjunctPart, index int) {
	pendingKeep := keepSettlement.pendingKeeps[index]
	at := slices.IndexFunc(part.members, func(memberIndex int) bool { return keepSettlement.pendingKeeps[memberIndex].Key == pendingKeep.Key })
	switch {
	case at < 0:
		part.members = append(part.members, index)
		part.every = part.every && pendingKeep.KeptAtEveryConjunctSite
		part.consumed = part.consumed && pendingKeep.Source == ConsumedIntoNode
	case keepSettlement.pendingKeeps[part.members[at]].Source == ConsumedIntoNode && pendingKeep.Source != ConsumedIntoNode:
		part.members[at] = index
		part.consumed = !slices.ContainsFunc(part.members, func(memberIndex int) bool {
			return keepSettlement.pendingKeeps[memberIndex].Source != ConsumedIntoNode
		})
	default:
	}
}

// renderOf renders part's members, each as key and canonical value, in one
// order whatever the order they were added in.
func (keepSettlement *settlement) renderOf(part *conjunctPart) string {
	if len(part.members) == 1 {
		pendingKeep := keepSettlement.pendingKeeps[part.members[0]]
		return pendingKeep.Key + "=" + CanonicalRendering(pendingKeep.Value)
	}
	parts := make([]string, 0, len(part.members))
	for _, i := range part.members {
		pendingKeep := keepSettlement.pendingKeeps[i]
		parts = append(parts, pendingKeep.Key+"="+CanonicalRendering(pendingKeep.Value))
	}
	slices.Sort(parts)
	return strings.Join(parts, "\x00")
}

// markWhole marks each entry kept whole: for a cause read before lowering, or
// as an entry nothing lowers from keeping a unit another conjunct writes
// otherwise, where JSON holds it whole. An entry kept whole writes no keyword
// for anyone else, and one folding writes what every conjunct agrees on.
func (keepSettlement *settlement) markWhole() {
	for _, pointer := range keepSettlement.order {
		if entry := keepSettlement.entries[pointer]; entry.KeptWhole && len(entry.Whole) > 0 {
			keepSettlement.whole[pointer] = true
		}
	}
	keepSettlement.noteWholeLowered()
	type wholeCollision struct {
		pointer  jsontext.Pointer
		withKept bool
	}
	var collided []wholeCollision
	for _, unit := range keepSettlement.units {
		live := slices.DeleteFunc(slices.Clone(unit), func(part *conjunctPart) bool { return keepSettlement.heldWhole(part.site) })
		if distinctRenders(live) < 2 {
			continue
		}
		kept := slices.DeleteFunc(slices.Clone(live), func(part *conjunctPart) bool { return part.consumed })
		distinctKept := distinctRenders(kept)
		for _, part := range kept {
			entry, ok := keepSettlement.entries[part.site.Pointer]
			if !ok || part.site.Role != WritesBeside || len(entry.Whole) == 0 || foldedOnly(keepSettlement.pendingKeeps, part) || entry.AgainstKept && distinctKept < 2 {
				continue
			}
			collided = append(collided, wholeCollision{pointer: part.site.Pointer, withKept: distinctKept >= 2})
		}
	}
	for _, item := range collided {
		keepSettlement.whole[item.pointer] = true
		keepSettlement.collided[item.pointer] = true
		if item.withKept {
			keepSettlement.collidedWithKept[item.pointer] = true
		}
	}
	keepSettlement.noteWholeLowered()
}

// noteWholeLowered lists the entries kept whole the position lowers from, each
// holding what is written inside it.
func (keepSettlement *settlement) noteWholeLowered() {
	keepSettlement.wholeLowered = keepSettlement.wholeLowered[:0]
	for _, pointer := range keepSettlement.order {
		if entry := keepSettlement.entries[pointer]; keepSettlement.whole[pointer] && entry.Site.Role == WritesLoweredFrom {
			keepSettlement.wholeLowered = append(keepSettlement.wholeLowered, entry.Site)
		}
	}
}

// foldedOnly reports whether every pending keep of part is its conjunct's
// fold's (KeptByFold).
func foldedOnly(pendingKeeps []PendingKeep, part *conjunctPart) bool {
	return !slices.ContainsFunc(part.members, func(memberIndex int) bool { return pendingKeeps[memberIndex].Source != KeptByFold })
}

// distinctRenders counts the values the parts of unit write.
func distinctRenders(unit []*conjunctPart) int {
	if len(unit) < 2 {
		return len(unit)
	}
	seen := make(map[string]bool, len(unit))
	for _, part := range unit {
		seen[part.render] = true
	}
	return len(seen)
}

// heldWhole reports whether what site writes is held by an entry kept whole:
// its own, or one it lowers from that surrounds it.
func (keepSettlement *settlement) heldWhole(site ConjunctSite) bool {
	if keepSettlement.whole[site.Pointer] {
		return true
	}
	return slices.ContainsFunc(keepSettlement.wholeLowered, func(around ConjunctSite) bool { return around.contains(site) })
}

// settleUnit places each part of unit (Settle).
func (keepSettlement *settlement) settleUnit(unit []*conjunctPart) {
	var live, held []*conjunctPart
	for _, part := range unit {
		if slices.ContainsFunc(part.members, func(memberIndex int) bool { return keepSettlement.settled[memberIndex].unrendered }) {
			// A value no JSON holds is alike to nothing: its chosen part
			// refuses it as written flat.
			keepSettlement.place(part, placedPlain)
			continue
		}
		if keepSettlement.heldWhole(part.site) && !part.every {
			held = append(held, part)
			keepSettlement.place(part, placedWhole)
			continue
		}
		live = append(live, part)
	}
	live = keepSettlement.leftAround(keepSettlement.unheld(live), held)
	if len(live) == 0 {
		return
	}
	// An entry kept whole for what it writes otherwise still writes it; one
	// kept whole for another cause writes it for no one else.
	conjuncts := slices.Concat(live, slices.DeleteFunc(slices.Clone(held), func(part *conjunctPart) bool { return !keepSettlement.collided[part.site.Pointer] }))
	if distinctRenders(conjuncts) == 1 {
		keepSettlement.settleAlike(live)
		return
	}
	outer := outermost(conjuncts)
	for _, group := range groupByRender(live) {
		chosenPart := outermost(group)
		switch {
		case chosenPart == nil:
			// No conjunct of the value surrounds the others, so none holds
			// another's part: each keeps its own.
			for _, part := range group {
				keepSettlement.placeFor(part, []*conjunctPart{part}, placedApart)
			}
		case outer != nil && chosenPart.site.Pointer == outer.site.Pointer, chosenPart.site.Role == WritesAtPosition:
			keepSettlement.placeFor(chosenPart, group, placedPlain)
		default:
			keepSettlement.placeFor(chosenPart, group, placedApart)
		}
	}
}

// placeFor settles chosenPart, the part group keeps its one value by, as where:
// where chosenPart reads the value into the node, by the first part of group
// keeping it, under chosenPart's key, so a value a field holds is written
// nowhere and one written alike by a conjunct that reads it is kept where that
// conjunct is.
func (keepSettlement *settlement) placeFor(chosenPart *conjunctPart, group []*conjunctPart, where placement) {
	if !chosenPart.consumed {
		keepSettlement.place(chosenPart, where)
		return
	}
	at := slices.IndexFunc(group, func(part *conjunctPart) bool { return !part.consumed })
	if at < 0 {
		return
	}
	keepSettlement.place(group[at], where)
	for _, i := range group[at].members {
		keepSettlement.settled[i].apartAt = chosenPart.site.Pointer
	}
}

// unheld returns live less what a conjunct kept whole writes, kept at every
// conjunct, where another conjunct writes the unit too: an entry kept whole is
// no conjunct writing what it folds, which it holds, but a key no other
// conjunct writes.
func (keepSettlement *settlement) unheld(live []*conjunctPart) []*conjunctPart {
	whole := func(part *conjunctPart) bool { return keepSettlement.heldWhole(part.site) }
	if !slices.ContainsFunc(live, whole) || !slices.ContainsFunc(live, func(part *conjunctPart) bool { return !whole(part) }) {
		return live
	}
	return slices.DeleteFunc(live, whole)
}

// leftAround returns live less each part an entry it surrounds, one the
// position lowers from, holds kept whole alike, but a key kept at every
// conjunct: that entry holds the one part
// (docs/compilers/openapi.md#allof-refinement).
func (keepSettlement *settlement) leftAround(live, held []*conjunctPart) []*conjunctPart {
	if len(keepSettlement.wholeLowered) == 0 {
		return live
	}
	inside := map[string][]ConjunctSite{}
	for _, heldPart := range held {
		if heldPart.site.Role == WritesLoweredFrom {
			inside[heldPart.render] = append(inside[heldPart.render], heldPart.site)
		}
	}
	if len(inside) == 0 {
		return live
	}
	return slices.DeleteFunc(live, func(part *conjunctPart) bool {
		return !part.every && !part.consumed && slices.ContainsFunc(inside[part.render], func(conjunctSite ConjunctSite) bool { return part.site.contains(conjunctSite) })
	})
}

// settleAlike places live, parts of one value, as one entry: the outermost
// conjunct's, else, written by entries none of which surrounds another, the
// nearest's for a keyword binding a use and the first's at the position for any
// other. Its one report is the chosen part's, at the position where nothing but
// order tells the chosen part from another conjunct: it binds a use, or another
// entry is written alike.
func (keepSettlement *settlement) settleAlike(live []*conjunctPart) {
	if chosenPart := outermost(live); chosenPart != nil {
		keepSettlement.placeFor(chosenPart, live, placedPlain)
		return
	}
	live = slices.DeleteFunc(slices.Clone(live), func(part *conjunctPart) bool { return part.consumed })
	if len(live) == 0 {
		return
	}
	chosenPart := live[0]
	if useBinding(keepSettlement.pendingKeeps[chosenPart.members[0]].Keyword) {
		for _, part := range live {
			if part.site.Order < chosenPart.site.Order {
				chosenPart = part
			}
		}
		keepSettlement.place(chosenPart, placedPlain)
		reportAtPosition(keepSettlement.settled, chosenPart, len(live) > 1)
		return
	}
	// Which of several alike reports the one part turns on the entries as
	// written, and where two are written alike, on the position.
	chosenPart = slices.MinFunc(live, func(a, b *conjunctPart) int {
		return cmp.Or(strings.Compare(keepSettlement.renderedWhole(a.site.Pointer), keepSettlement.renderedWhole(b.site.Pointer)),
			strings.Compare(string(a.site.Pointer), string(b.site.Pointer)))
	})
	keepSettlement.place(chosenPart, placedPlain)
	for _, i := range chosenPart.members {
		keepSettlement.settled[i].relocated = true
	}
	whole := keepSettlement.renderedWhole(chosenPart.site.Pointer)
	reportAtPosition(keepSettlement.settled, chosenPart, slices.ContainsFunc(live, func(part *conjunctPart) bool {
		return part != chosenPart && keepSettlement.renderedWhole(part.site.Pointer) == whole
	}))
}

// reportAtPosition says in settled, by pending keep, that chosenPart's pending
// keeps report at the position where tied says nothing but order tells
// chosenPart from another conjunct of its value.
func reportAtPosition(settled []pendingKeepSettlement, chosenPart *conjunctPart, tied bool) {
	for _, i := range chosenPart.members {
		settled[i].atPosition = tied
	}
}

// renderedWhole is the Whole of the entry written at pointer as rendered for
// comparison (CanonicalRendering), rendered once per settlement.
func (keepSettlement *settlement) renderedWhole(pointer jsontext.Pointer) string {
	if rendered, seen := keepSettlement.wholeRendering[pointer]; seen {
		return rendered
	}
	rendered := CanonicalRendering(keepSettlement.entries[pointer].Whole)
	keepSettlement.wholeRendering[pointer] = rendered
	return rendered
}

// useBinding reports whether keyword binds a use, kept at the nearest entry
// writing it where several write it alike: a use-bound keyword, and the xml a
// parameter, which holds no XML field, keeps beside it.
func useBinding(keyword string) bool {
	return keyword == "default" || keyword == "readOnly" || keyword == "writeOnly" || keyword == "xml"
}

// outermost returns the part of parts whose conjunct surrounds every other, nil
// where none does: the position's, else the one nearest the position of
// conjuncts each surrounding those below it.
func outermost(parts []*conjunctPart) *conjunctPart {
	if len(parts) == 1 {
		return parts[0]
	}
	var candidate *conjunctPart
	for _, part := range parts {
		switch {
		case part.site.Role == WritesAtPosition:
			return part
		case candidate == nil || len(part.site.Pointer) < len(candidate.site.Pointer):
			candidate = part
		}
	}
	if slices.ContainsFunc(parts, func(other *conjunctPart) bool { return !candidate.site.contains(other.site) }) {
		return nil
	}
	return candidate
}

// groupByRender groups parts by the value each writes, in the order first met.
func groupByRender(parts []*conjunctPart) [][]*conjunctPart {
	var out [][]*conjunctPart
	at := make(map[string]int, len(parts))
	for _, part := range parts {
		i, seen := at[part.render]
		if !seen {
			at[part.render] = len(out)
			out = append(out, []*conjunctPart{part})
			continue
		}
		out[i] = append(out[i], part)
	}
	return out
}

// place settles each pending keep of part as where.
func (keepSettlement *settlement) place(part *conjunctPart, where placement) {
	for _, i := range part.members {
		keepSettlement.settled[i].placed = where
	}
}

// buildSettlementPlan materializes the pure SettlementPlan from keepSettlement
// at position.
func buildSettlementPlan(keepSettlement *settlement, position ir.Provenance) SettlementPlan {
	builder := &planBuilder{
		entries:          keepSettlement.entries,
		bySite:           keepSettlement.bySite,
		whole:            keepSettlement.whole,
		collided:         keepSettlement.collided,
		collidedWithKept: keepSettlement.collidedWithKept,
		pendingKeeps:     keepSettlement.pendingKeeps,
		order:            keepSettlement.order,
		settled:          keepSettlement.settled,
		written:          map[jsontext.Pointer]bool{},
		plan:             SettlementPlan{Position: position},
	}
	builder.index()
	for i := range builder.pendingKeeps {
		builder.writePendingKeep(i)
	}
	for _, pointer := range builder.order {
		if builder.whole[pointer] && !builder.written[pointer] {
			builder.writeEntry(builder.entries[pointer].Site)
		}
	}
	builder.recordRelocations()
	return builder.plan
}

// index settles what a reading pending keeps as nowhere, lists the pending
// keeps kept apart by the entry key holding them, and groups the keywords each
// KeepingID keeps plain.
func (builder *planBuilder) index() {
	builder.pending = map[pendingKeeping][]string{}
	builder.apartBy = map[jsontext.Pointer][]int{}
	for i, pendingKeep := range builder.pendingKeeps {
		if pendingKeep.Source == ConsumedIntoNode {
			builder.settled[i].placed = placedNowhere
		}
		switch {
		case builder.settled[i].placed == placedApart:
			builder.apartBy[builder.settled[i].apartAt] = append(builder.apartBy[builder.settled[i].apartAt], i)
		case builder.settled[i].placed == placedPlain && pendingKeep.Keeping != 0:
			key := pendingKeeping{keeping: pendingKeep.Keeping, atPosition: builder.settled[i].atPosition}
			builder.pending[key] = appendNew(builder.pending[key], pendingKeep.Keyword)
		default:
		}
	}
}

// writePendingKeep records the settled outcome for pending keep index onto
// builder.plan: direct write + diagnostics step, keeping step, or entry write
// + build diagnostics.
func (builder *planBuilder) writePendingKeep(index int) {
	pendingKeep := builder.pendingKeeps[index]
	switch builder.settled[index].placed {
	case placedPlain:
		if pendingKeep.Keeping == 0 {
			KeepInto(&builder.plan.Unmodeled, pendingKeep.Key, pendingKeep.Value, pendingKeep.Reason, pendingKeep.Provenance)
			builder.appendDiagnostics(pendingKeep.Report, pendingKeep.Mute, builder.settled[index].atPosition)
			return
		}
		key := pendingKeeping{keeping: pendingKeep.Keeping, atPosition: builder.settled[index].atPosition}
		keys, waiting := builder.pending[key]
		if !waiting {
			return
		}
		delete(builder.pending, key)
		builder.plan.Steps = append(builder.plan.Steps, SettlementStep{
			Kind:       SettlementKeeping,
			Keeping:    pendingKeep.Keeping,
			Keywords:   keys,
			Mute:       pendingKeep.Mute,
			AtPosition: builder.settled[index].atPosition,
		})
	case placedApart, placedWhole:
		site := pendingKeep.WrittenBy
		if builder.settled[index].placed == placedApart {
			site = ConjunctSite{Pointer: builder.settled[index].apartAt}
			if entry, known := builder.entries[site.Pointer]; known {
				site = entry.Site
			}
		}
		if own := builder.settled[index].placed == placedApart || builder.whole[site.Pointer]; own && !builder.written[site.Pointer] {
			builder.written[site.Pointer] = true
			builder.writeEntry(site)
		}
		if pendingKeep.Source == KeptByBuild {
			builder.appendDiagnostics(pendingKeep.Report, pendingKeep.Mute, false)
		}
	default:
	}
}

// appendDiagnostics appends a SettlementDiagnostics step with a cloned copy of
// diags when non-empty.
func (builder *planBuilder) appendDiagnostics(diags []ir.Diagnostic, mute MuteGroup, atPosition bool) {
	if len(diags) == 0 {
		return
	}
	builder.plan.Steps = append(builder.plan.Steps, SettlementStep{
		Kind:        SettlementDiagnostics,
		Diagnostics: slices.Clone(diags),
		Mute:        mute,
		AtPosition:  atPosition,
	})
}

// recordRelocations moves Provenance directly on plan.Unmodeled for relocated
// non-keeping entries and records relocated keeping-owned keys on
// plan.RelocatedKeys for the caller to apply after executing keeping steps.
func (builder *planBuilder) recordRelocations() {
	for i, pendingKeep := range builder.pendingKeeps {
		if !builder.settled[i].relocated {
			continue
		}
		if entry, ok := builder.plan.Unmodeled[pendingKeep.Key]; ok {
			entry.Provenance = builder.plan.Position
			builder.plan.Unmodeled[pendingKeep.Key] = entry
		}
		if pendingKeep.Keeping != 0 {
			builder.plan.RelocatedKeys = appendNew(builder.plan.RelocatedKeys, pendingKeep.Key)
		}
	}
}

// appendNew appends keyword to keywords where it is not there already.
func appendNew(keywords []string, keyword string) []string {
	if slices.Contains(keywords, keyword) {
		return keywords
	}
	return append(keywords, keyword)
}

// writeEntry writes under site's entry key what its entry holds: the entry
// whole where kept so, else the keywords it keeps apart, and appends the
// corresponding steps to builder.plan.
func (builder *planBuilder) writeEntry(site ConjunctSite) {
	entry, known := builder.entries[site.Pointer]
	if !known {
		builder.appendDiagnostics([]ir.Diagnostic{diag.Newf(ir.SeverityError, diag.InternalInvariant, builder.plan.Position,
			"internal: a keyword kept apart from %s names no entry the node holds", site.Pointer)}, 0, false)
		return
	}
	if builder.whole[site.Pointer] {
		_, held, reason := builder.keywordsOf(site, placedWhole)
		held = append(held, readAt(builder.pendingKeeps, builder.bySite[site.Pointer], held)...)
		KeepInto(&builder.plan.Unmodeled, site.EntryKey, entry.Whole, reason, entry.Provenance)
		if entry.WholeReport != 0 {
			written, _ := wholeMembers(entry.Whole)
			builder.plan.Steps = append(builder.plan.Steps, SettlementStep{
				Kind:             SettlementReportWhole,
				Entry:            entry.WholeReport,
				Keywords:         orderedBy(held, written),
				Reason:           reason,
				Mute:             entry.Mute,
				CollidedWithNode: builder.collided[site.Pointer] && !builder.collidedWithKept[site.Pointer],
			})
		}
		builder.appendDiagnostics(DroppedExtensionDiags(entry.Provenance, entry.Dropped), 0, false)
		return
	}
	apart, _, reason := builder.keywordsOf(site, placedApart)
	members, err := builder.apartObject(site, apart, entry.Whole)
	if err != nil {
		builder.appendDiagnostics([]ir.Diagnostic{unpreservableDiag(site.EntryKey, entry.Provenance, err)}, 0, false)
		return
	}
	KeepInto(&builder.plan.Unmodeled, site.EntryKey, members, reason, entry.Provenance)
	builder.appendDiagnostics(builder.droppedApart(site, entry.Provenance), 0, false)
	if entry.ApartReport == 0 {
		return
	}
	written, _ := wholeMembers(entry.Whole)
	for _, keys := range builder.apartReadings(site) {
		builder.plan.Steps = append(builder.plan.Steps, SettlementStep{
			Kind:     SettlementReportApart,
			Entry:    entry.ApartReport,
			Keywords: orderedBy(keys, written),
			Mute:     entry.Mute,
		})
	}
}

// droppedApart warns of each vendor extension that a pending keep kept apart
// under site's key leaves out of the value written, at the keyword its conjunct
// writes, credited as held, the entry it settled under, is.
func (builder *planBuilder) droppedApart(site ConjunctSite, held ir.Provenance) []ir.Diagnostic {
	apart := builder.pendingKeepsAt(site, placedApart)
	diags := make([]ir.Diagnostic, 0, len(apart))
	for _, i := range apart {
		pendingKeep := builder.pendingKeeps[i]
		at := held
		at.Pointer = jsonpointer.Append(pendingKeep.WrittenBy.Pointer, pendingKeep.Keyword)
		diags = append(diags, DroppedExtensionDiags(at, builder.settled[i].dropped)...)
	}
	return diags
}

// apartReadings returns the keywords site keeps apart that no chosen part
// reported where kept, by the reading keeping them, in the order added: each
// keeping's own, and the rest as one.
func (builder *planBuilder) apartReadings(site ConjunctSite) [][]string {
	var out [][]string
	at := map[apartGroup]int{}
	for _, i := range builder.pendingKeepsAt(site, placedApart) {
		pendingKeep := builder.pendingKeeps[i]
		if builder.settled[i].placed != placedApart || pendingKeep.Source == KeptByBuild {
			continue
		}
		group := apartGroup{keeping: pendingKeep.Keeping}
		if pendingKeep.reading != nil {
			group = apartGroup{reading: pendingKeep.reading}
		}
		order, seen := at[group]
		if !seen {
			order = len(out)
			at[group] = order
			out = append(out, nil)
		}
		out[order] = appendNew(out[order], pendingKeep.Keyword)
	}
	return out
}

// keywordsOf returns the keywords of the pending keeps site settled as where,
// in the order pending, all of them and those no chosen part reported where
// kept, and the reason they share, else degraded_lowering: of an entry kept
// whole, the reason what it leaves unread shares, what its fold keeps typed as
// any entry's is.
func (builder *planBuilder) keywordsOf(site ConjunctSite, where placement) (all, unreported []string, reason ir.UnmodeledReason) {
	counted := 0
	for _, i := range builder.pendingKeepsAt(site, where) {
		pendingKeep := builder.pendingKeeps[i]
		if builder.settled[i].placed != where {
			continue
		}
		all = appendNew(all, pendingKeep.Keyword)
		if pendingKeep.Source != KeptByBuild {
			unreported = appendNew(unreported, pendingKeep.Keyword)
		}
		if where == placedWhole && pendingKeep.Source == KeptByFold {
			continue
		}
		switch {
		case counted == 0:
			reason = pendingKeep.Reason
		case reason != pendingKeep.Reason:
			reason = ir.ReasonDegradedLowering
		}
		counted++
	}
	if counted == 0 {
		reason = ir.ReasonDegradedLowering
	}
	return all, unreported, reason
}

// readAt returns the keywords the pending keeps at, indices into pending keeps
// of one conjunct's, read into the node, but those of named: the conjunct's
// entry kept whole holds them too, so its report names them.
func readAt(pendingKeeps []PendingKeep, at []int, named []string) []string {
	var out []string
	for _, i := range at {
		if keyword := pendingKeeps[i].Keyword; pendingKeeps[i].Source == ConsumedIntoNode && !slices.Contains(named, keyword) {
			out = appendNew(out, keyword)
		}
	}
	return out
}

// pendingKeepsAt returns the indices of the pending keeps site holds as where:
// its own kept whole, or those kept apart under its key, its own and another
// conjunct's it takes the place of (placeFor).
func (builder *planBuilder) pendingKeepsAt(site ConjunctSite, where placement) []int {
	if where != placedApart {
		return builder.bySite[site.Pointer]
	}
	return builder.apartBy[site.Pointer]
}

// apartObject renders the keywords apart that site keeps as one object, each
// member spelled as whole, the entry as written, holds it, though another
// conjunct's alike reading takes the place of it there (placeFor), else as
// pending, in the order whole writes them.
func (builder *planBuilder) apartObject(site ConjunctSite, apart []string, whole jsontext.Value) (jsontext.Value, error) {
	written, members := wholeMembers(whole)
	for _, i := range builder.pendingKeepsAt(site, placedApart) {
		pendingKeep := builder.pendingKeeps[i]
		if _, held := members[pendingKeep.Keyword]; !held {
			members[pendingKeep.Keyword] = pendingKeep.Value
		}
	}
	rendered := []byte{'{'}
	for index, keyword := range orderedBy(apart, written) {
		name, err := jsontext.AppendQuote(nil, keyword)
		if err != nil {
			return nil, fmt.Errorf("render kept keyword %q: %w", keyword, err)
		}
		if index > 0 {
			rendered = append(rendered, ',')
		}
		rendered = append(append(append(rendered, name...), ':'), members[keyword]...)
	}
	return jsontext.Value(append(rendered, '}')), nil
}
