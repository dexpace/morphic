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
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/ir"
)

// ConjunctRole is how one conjunct writing a node relates to the position the
// node lowers (docs/compilers/openapi.md#allof-inline-residue).
type ConjunctRole uint8

const (
	// WritesAtPosition is the schema written at the position, or the carrier
	// holding it: the outermost conjunct of every node.
	WritesAtPosition ConjunctRole = iota
	// WritesLoweredFrom is an inline allOf entry the position lowers from: its
	// inline principal, or a wrapper out of whose allOf the principal is
	// flattened, each around the entries written inside it.
	WritesLoweredFrom
	// WritesBeside is any other allOf entry: one the position composes or
	// refines beside its principal, or a $ref entry naming nothing.
	WritesBeside
)

// ConjunctIndex is where a conjunct site is among the conjuncts of the allOf
// its position writes: BesideAllOf for the keywords written beside the allOf,
// else the index of its entry among the allOf's entries as flattened, the
// lowest being the nearest, or UnlistedEntry for an entry they do not list.
type ConjunctIndex int

const (
	// BesideAllOf is the place of the keywords written beside the allOf: the
	// position's own.
	BesideAllOf ConjunctIndex = -1
	// UnlistedEntry is the place of an allOf entry the flattened entries do
	// not list. It names no index, and sorts before every place that does.
	UnlistedEntry ConjunctIndex = -2
)

// Entry returns the index of the entry place names among the allOf's entries
// as flattened, and whether it names one: BesideAllOf and UnlistedEntry name
// none.
func (place ConjunctIndex) Entry() (int, bool) {
	return int(place), place >= 0
}

// ConjunctSite is one conjunct writing a node: where it is written, which no
// other conjunct of the node shares, how it relates to the position (Role),
// the key what it keeps apart from another conjunct is held under (EntryKey,
// "" for the position) and where it is among the allOf's conjuncts (Order).
type ConjunctSite struct {
	Pointer  jsontext.Pointer
	EntryKey string
	Role     ConjunctRole
	Order    ConjunctIndex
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

// KeptKeywordKeeping is one reading of one writer that keeps several keywords
// and reports them together: Keep writes each of keys, the keywords it keeps
// once the node settles, onto unmodeled as written flat, and returns their
// reports. KeepAtPosition is Keep for keys the node reports at its position,
// as several entries keep them alike, worded as the same keys written beside
// the allOf are, nil where Keep's reports read alike there. Claims share a
// keeping by pointing at one.
type KeptKeywordKeeping struct {
	Keep           func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic
	KeepAtPosition func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic
}

// pendingKeeping keys the keywords a keeping keeps plain, apart from those
// it keeps for the position to report (KeptKeywordKeeping.KeepAtPosition).
type pendingKeeping struct {
	keeping    *KeptKeywordKeeping
	atPosition bool
}

// KeptKeywordSource is where a pending keep comes from, which says how the
// node settling it places and reports its value: a reader's keep
// (KeptByReader), what the build of the node kept on it (KeptByBuild), what a
// folded allOf entry keeps (KeptByFold), or a value the node holds in a field
// (ConsumedIntoNode). Its members are the types declaring its marker method,
// each named by its Kind.
type KeptKeywordSource interface {
	// Kind names the member, for a switch over them.
	Kind() KeptKeywordSourceKind
	keptKeywordSource()
}

// KeptKeywordSourceKind names a member of KeptKeywordSource.
type KeptKeywordSourceKind string

const (
	// KindKeptByReader names KeptByReader.
	KindKeptByReader KeptKeywordSourceKind = "kept_by_reader"
	// KindKeptByBuild names KeptByBuild.
	KindKeptByBuild KeptKeywordSourceKind = "kept_by_build"
	// KindKeptByFold names KeptByFold.
	KindKeptByFold KeptKeywordSourceKind = "kept_by_fold"
	// KindConsumedIntoNode names ConsumedIntoNode.
	KindConsumedIntoNode KeptKeywordSourceKind = "consumed_into_node"
)

// KeptByReader is a reader's keep of a keyword: its own report draws it where
// the value is kept under its own key, and the report of the allOf entry
// writing it names it where that entry holds it apart or whole.
type KeptByReader struct{}

// KeptByBuild is what the build of the node kept on it: the report the build
// drew is drawn wherever the value is kept, apart or whole too, so no report
// of the allOf entry writing it names it again.
type KeptByBuild struct{}

// KeptByFold is a folded allOf entry's keep, of a value read as written beside
// the allOf: the entry kept whole holds it and names it, and reads no reason
// from it, since what the entry folds is typed as any entry's is.
type KeptByFold struct{}

// ConsumedIntoNode is no keep but a value read into the node, which holds its
// key's one value: a value written otherwise is kept apart, and this one is
// written nowhere.
type ConsumedIntoNode struct{}

var (
	_ KeptKeywordSource = KeptByReader{}
	_ KeptKeywordSource = KeptByBuild{}
	_ KeptKeywordSource = KeptByFold{}
	_ KeptKeywordSource = ConsumedIntoNode{}
)

func (KeptByReader) keptKeywordSource() {}

// Kind reports the KeptKeywordSourceKind of a KeptByReader.
func (KeptByReader) Kind() KeptKeywordSourceKind { return KindKeptByReader }

func (KeptByBuild) keptKeywordSource() {}

// Kind reports the KeptKeywordSourceKind of a KeptByBuild.
func (KeptByBuild) Kind() KeptKeywordSourceKind { return KindKeptByBuild }

func (KeptByFold) keptKeywordSource() {}

// Kind reports the KeptKeywordSourceKind of a KeptByFold.
func (KeptByFold) Kind() KeptKeywordSourceKind { return KindKeptByFold }

func (ConsumedIntoNode) keptKeywordSource() {}

// Kind reports the KeptKeywordSourceKind of a ConsumedIntoNode.
func (ConsumedIntoNode) Kind() KeptKeywordSourceKind { return KindConsumedIntoNode }

// KeptKeywordClaim is what one writer of a node keeps of one key, until the
// node settles (KeptKeywordClaims): kept as written where the writer is the
// node's only one, and otherwise as the settlement places it, under its own
// key, apart under its writer's entry key, or in its writer's entry kept
// whole.
type KeptKeywordClaim struct {
	// Key is the Unmodeled key the value is kept under where kept as written
	// (EntryKey).
	Key string
	// Keyword is the keyword the value is written under.
	Keyword string
	// Modifies is the key of the bound a boolean exclusive flag modifies, with
	// whose pending keeps it settles as one, and empty for any other value.
	Modifies string
	// Value is the value as the writer keeps it written flat, empty where
	// Written alone holds it.
	Value jsontext.Value
	// Written is the node the value is written as, nil where unknown: the
	// settlement renders it into an empty Value, and warns of each vendor
	// extension it leaves out where the value is kept apart.
	Written *yaml.Node
	// Reason is why the value is kept.
	Reason ir.UnmodeledReason
	// Report is what the writer reports of the value kept as written, unless
	// KeptBy reports it.
	Report []ir.Diagnostic
	// Source is where the value comes from, which says how the settlement
	// places and reports it. Add records a pending keep naming none as KeptByReader.
	Source KeptKeywordSource
	// KeptBy is the keeping that writes the value and reports it with the
	// others it keeps, nil where the value is kept under Key as written.
	KeptBy *KeptKeywordKeeping
	// Provenance is where the value is written, which the entry keeping it
	// carries.
	Provenance ir.Provenance
	// WrittenBy is the conjunct of the node that keeps the value.
	WrittenBy ConjunctSite
	// KeptAtEveryConjunctSite says the value is kept wherever a conjunct
	// writes it, never dropped because another conjunct's entry, kept whole or
	// lying around it, holds the same value: a promotion reads its key at each.
	KeptAtEveryConjunctSite bool
	// reading names the one reading the pending keep is reported with where kept
	// apart (AsOneReading), nil for its keeping's own.
	reading *reading
	// muted holds the reports another report stands for (DropReports).
	muted func(ir.Diagnostic) bool
}

// reading is one reading of one writer, the pending keeps of which are reported
// together where kept apart.
type reading struct{ _ byte }

// AsOneReading marks every pending keep in pendingKeeps as one reading of its writer,
// reported together where kept apart.
func (pendingKeeps *KeptKeywordClaims) AsOneReading() {
	one := &reading{}
	for i := range pendingKeeps.pendingKeeps {
		pendingKeeps.pendingKeeps[i].reading = one
	}
}

// KeptEntry is an allOf entry writing to a node: the entry as written (Whole,
// nil where no JSON holds it), kept whole under its site's key where KeptWhole
// says a cause read before lowering does or a keyword it keeps collides with
// another writer's, only one another writer keeps where AgainstKept says so,
// and the reports of what its key holds, whole or apart. Dropped lists the
// vendor extensions Whole leaves out that no reading of the entry reports,
// pointers from it, each warned of where the entry is kept whole.
type KeptEntry struct {
	Site        ConjunctSite
	Whole       jsontext.Value
	Dropped     []jsontext.Pointer
	Provenance  ir.Provenance
	KeptWhole   bool
	AgainstKept bool
	ReportWhole func(held []string, reason ir.UnmodeledReason) []ir.Diagnostic
	ReportApart func(apart []string) []ir.Diagnostic
	// muted holds the reports another report stands for (DropReports).
	muted func(ir.Diagnostic) bool
}

// KeptKeywordClaims is a node's pending keeps: what each of its writers keeps,
// settled once into the node's Unmodeled and the reports of what it holds
// (docs/compilers/openapi.md#allof-inline-residue). The zero value is empty.
// It settles once: Add and AddEntry record nothing after Settle.
type KeptKeywordClaims struct {
	pendingKeeps []KeptKeywordClaim
	entries      []KeptEntry
	settled      bool
}

// Add records pendingKeep, one naming no Source as KeptByReader. A pending keep with no
// value keeps nothing and is refused, and so is every pending keep once pendingKeeps has
// settled.
func (pendingKeeps *KeptKeywordClaims) Add(pendingKeep KeptKeywordClaim) {
	if pendingKeeps.settled || len(pendingKeep.Value) == 0 && pendingKeep.Written == nil || pendingKeep.Key == "" {
		return
	}
	if pendingKeep.Source == nil {
		pendingKeep.Source = KeptByReader{}
	}
	pendingKeeps.pendingKeeps = append(pendingKeeps.pendingKeeps, pendingKeep)
}

// AddEntry records entry, unless pendingKeeps has settled. A second record of one
// site completes the first where the pending keeps settle, which merges the records
// by pointer once (completeEntry): scanning the entries for each record's site
// is quadratic in them.
func (pendingKeeps *KeptKeywordClaims) AddEntry(entry KeptEntry) {
	if pendingKeeps.settled {
		return
	}
	pendingKeeps.entries = append(pendingKeeps.entries, entry)
}

// completeEntry is held, a record of one site, completed by entry, a later
// one: kept whole where either says, with the reports the later one gives.
func completeEntry(held, entry KeptEntry) KeptEntry {
	held.KeptWhole = held.KeptWhole || entry.KeptWhole
	held.AgainstKept = held.AgainstKept || entry.AgainstKept
	if len(held.Whole) == 0 {
		held.Whole = entry.Whole
	}
	if len(entry.Dropped) > 0 {
		held.Dropped = entry.Dropped
	}
	if entry.ReportWhole != nil {
		held.ReportWhole = entry.ReportWhole
	}
	if entry.ReportApart != nil {
		held.ReportApart = entry.ReportApart
	}
	if entry.muted != nil {
		held.muted = entry.muted
	}
	return held
}

// AddAll records what other holds after what pendingKeeps holds, in order: each of
// its entries as AddEntry records one, and each of its pending keeps as Add does.
func (pendingKeeps *KeptKeywordClaims) AddAll(other KeptKeywordClaims) {
	for _, entry := range other.entries {
		pendingKeeps.AddEntry(entry)
	}
	for _, pendingKeep := range other.pendingKeeps {
		pendingKeeps.Add(pendingKeep)
	}
}

// DropReports drops each report drop holds of what pendingKeeps would report once
// settled, for a writer whose reports another report stands for.
func (pendingKeeps *KeptKeywordClaims) DropReports(drop func(ir.Diagnostic) bool) {
	for i := range pendingKeeps.pendingKeeps {
		pendingKeeps.pendingKeeps[i].muted = drop
	}
	for i := range pendingKeeps.entries {
		pendingKeeps.entries[i].muted = drop
	}
}

// unmuted returns diags less what muted, a writer's dropped reports
// (DropReports), holds.
func unmuted(diags []ir.Diagnostic, muted func(ir.Diagnostic) bool) []ir.Diagnostic {
	if muted == nil {
		return diags
	}
	return slices.DeleteFunc(slices.Clone(diags), muted)
}

// Keywords returns the keywords pendingKeeps keeps, by its writers' pending keeps, each
// once, in the order first added.
func (pendingKeeps *KeptKeywordClaims) Keywords() []string {
	var out []string
	seen := map[string]bool{}
	for _, pendingKeep := range pendingKeeps.pendingKeeps {
		if pendingKeep.Source.Kind() != KindConsumedIntoNode && !seen[pendingKeep.Keyword] {
			seen[pendingKeep.Keyword] = true
			out = append(out, pendingKeep.Keyword)
		}
	}
	return out
}

// KeptUnderOwnKeyAt returns the keywords pendingKeeps holds written on the schema at
// pointer and kept there under their own key, each once, in the order first
// pending: a writer's own reading of a keyword is no keep.
func (pendingKeeps *KeptKeywordClaims) KeptUnderOwnKeyAt(pointer jsontext.Pointer) []string {
	var out []string
	for _, pendingKeep := range pendingKeeps.pendingKeeps {
		if pendingKeep.Source.Kind() != KindConsumedIntoNode && pendingKeep.Key == EntryKey("", pendingKeep.Keyword) && pendingKeep.Provenance.Pointer == pointer+ids.Ptr(pendingKeep.Keyword) &&
			!slices.Contains(out, pendingKeep.Keyword) {
			out = append(out, pendingKeep.Keyword)
		}
	}
	return out
}

// keepPlain keeps pendingKeep under its key, as written, or by its keeping with
// the others it keeps, which pending holds until kept, and returns the
// reports drawn: at position where it is not nil, as the node reports there a
// value several entries keep alike (settlement.settleAlike).
func keepPlain(out *ir.Unmodeled, pendingKeep KeptKeywordClaim, pending map[pendingKeeping][]string, position *ir.Provenance) []ir.Diagnostic {
	if pendingKeep.KeptBy == nil {
		PreserveInto(out, pendingKeep.Key, pendingKeep.Value, pendingKeep.Reason, pendingKeep.Provenance)
		return reportedAt(unmuted(pendingKeep.Report, pendingKeep.muted), position)
	}
	key := pendingKeeping{keeping: pendingKeep.KeptBy, atPosition: position != nil}
	keys, waiting := pending[key]
	if !waiting {
		return nil
	}
	delete(pending, key)
	keep := pendingKeep.KeptBy.Keep
	if position != nil && pendingKeep.KeptBy.KeepAtPosition != nil {
		keep = pendingKeep.KeptBy.KeepAtPosition
	}
	return reportedAt(unmuted(keep(out, keys), pendingKeep.muted), position)
}

// reportedAt returns diags drawn at position, a copy, or diags where position
// is nil.
func reportedAt(diags []ir.Diagnostic, position *ir.Provenance) []ir.Diagnostic {
	if position == nil {
		return diags
	}
	out := slices.Clone(diags)
	for i := range out {
		out[i].Provenance = *position
	}
	return out
}

// Empty reports whether pendingKeeps holds nothing.
func (pendingKeeps *KeptKeywordClaims) Empty() bool {
	return len(pendingKeeps.pendingKeeps) == 0 && len(pendingKeeps.entries) == 0
}

// Settle groups the pending keeps by key, a bound with its boolean flag as one unit,
// and compares the writers' values by rendering, member order aside. One value
// is one entry, the outermost writer's, at position where no writer stands
// around the others; several are the outermost's under the plain key and each
// other writer's under its entry key, whole for an entry nothing lowers from.
// It returns the Unmodeled entries and the reports of what they hold, and
// leaves pendingKeeps settled, refusing what is added to it after.
func (pendingKeeps *KeptKeywordClaims) Settle(position ir.Provenance) (ir.Unmodeled, []ir.Diagnostic) {
	pendingKeeps.settled = true
	if pendingKeeps.Empty() {
		return nil, nil
	}
	keepSettlement := newSettlement(pendingKeeps, position)
	keepSettlement.markWhole()
	for _, unit := range keepSettlement.units {
		keepSettlement.settleUnit(unit)
	}
	return keepSettlement.write()
}

// settlement is one Settle's working state: the writings of each unit, in the
// order first added, the entries by pointer, the pending keeps each site makes,
// which sites are kept whole, and what each pending keep settled as (settled, by the
// pending keep's index).
type settlement struct {
	pendingKeeps []KeptKeywordClaim
	entries      map[jsontext.Pointer]KeptEntry
	order        []jsontext.Pointer
	units        [][]*writing
	bySite       map[jsontext.Pointer][]int
	whole        map[jsontext.Pointer]bool
	collided     map[jsontext.Pointer]bool
	wholeLowered []ConjunctSite
	settled      []pendingKeepSettlement
	apartBy      map[jsontext.Pointer][]int
	// wholeRendering is each entry's Whole as rendered for comparison, by
	// its site's pointer, rendered where first compared (renderedWhole).
	wholeRendering map[jsontext.Pointer]string
	position       ir.Provenance
}

// pendingKeepSettlement is what one pending keep settled as: its placement, the pointer
// of the entry whose key holds it where placed apart, whether its reports are
// drawn at the position (reportAtPosition) and its entry placed there
// (relocate), whether no JSON holds its value, and the vendor extensions its
// value, rendered from the node it is written as, leaves out.
type pendingKeepSettlement struct {
	apartAt    jsontext.Pointer
	dropped    []jsontext.Pointer
	placed     placement
	atPosition bool
	relocated  bool
	unrendered bool
}

// writing is what one writer writes of one unit: the pending keeps, by index, and
// their rendering, member order aside.
type writing struct {
	site     ConjunctSite
	members  []int
	render   string
	every    bool
	consumed bool
}

// placement is what a pending keep settled as.
type placement uint8

const (
	// placedNowhere is a pending keep dropped as one writing of a value kept elsewhere.
	placedNowhere placement = iota
	// placedPlain is a pending keep kept under its own key.
	placedPlain
	// placedApart is a pending keep kept under its writer's entry key.
	placedApart
	// placedWhole is a pending keep its writer's entry holds, kept whole.
	placedWhole
)

// unitSite keys the writing of one unit by one writer.
type unitSite struct {
	unit string
	site jsontext.Pointer
}

// newSettlement groups pending keeps into writings by unit and writer.
func newSettlement(pendingKeeps *KeptKeywordClaims, position ir.Provenance) *settlement {
	keepSettlement := &settlement{
		pendingKeeps:   pendingKeeps.pendingKeeps,
		entries:        make(map[jsontext.Pointer]KeptEntry, len(pendingKeeps.entries)),
		bySite:         map[jsontext.Pointer][]int{},
		whole:          map[jsontext.Pointer]bool{},
		collided:       map[jsontext.Pointer]bool{},
		settled:        make([]pendingKeepSettlement, len(pendingKeeps.pendingKeeps)),
		wholeRendering: map[jsontext.Pointer]string{},
		position:       position,
	}
	for _, entry := range pendingKeeps.entries {
		if held, seen := keepSettlement.entries[entry.Site.Pointer]; seen {
			keepSettlement.entries[entry.Site.Pointer] = completeEntry(held, entry)
			continue
		}
		keepSettlement.entries[entry.Site.Pointer] = entry
		keepSettlement.order = append(keepSettlement.order, entry.Site.Pointer)
	}
	byUnit := map[string]int{}
	writings := map[unitSite]*writing{}
	for i, pendingKeep := range pendingKeeps.pendingKeeps {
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
		if written, held := writings[key]; held {
			keepSettlement.join(written, i)
			continue
		}
		written := &writing{site: pendingKeep.WrittenBy, members: []int{i}, every: pendingKeep.KeptAtEveryConjunctSite, consumed: pendingKeep.Source.Kind() == KindConsumedIntoNode}
		writings[key] = written
		keepSettlement.units[at] = append(keepSettlement.units[at], written)
	}
	for i, pendingKeep := range keepSettlement.pendingKeeps {
		if pendingKeep.Written == nil {
			continue
		}
		raw, dropped, err := RenderDroppingExtensions(pendingKeep.Written)
		keepSettlement.settled[i].dropped = dropped
		if len(pendingKeep.Value) == 0 {
			keepSettlement.pendingKeeps[i].Value, keepSettlement.settled[i].unrendered = raw, err != nil || len(raw) == 0
		}
	}
	for _, unit := range keepSettlement.units {
		for _, written := range unit {
			written.render = keepSettlement.renderOf(written)
		}
	}
	return keepSettlement
}

// join adds the pending keep at index i to w, its writer's writing of the pending keep's
// unit: what a writer keeps of a key stands for what it reads of it, and a
// second reading of a key it holds already adds nothing.
func (keepSettlement *settlement) join(written *writing, i int) {
	pendingKeep := keepSettlement.pendingKeeps[i]
	at := slices.IndexFunc(written.members, func(j int) bool { return keepSettlement.pendingKeeps[j].Key == pendingKeep.Key })
	switch {
	case at < 0:
		written.members = append(written.members, i)
		written.every = written.every && pendingKeep.KeptAtEveryConjunctSite
		written.consumed = written.consumed && pendingKeep.Source.Kind() == KindConsumedIntoNode
	case keepSettlement.pendingKeeps[written.members[at]].Source.Kind() == KindConsumedIntoNode && pendingKeep.Source.Kind() != KindConsumedIntoNode:
		written.members[at] = i
		written.consumed = !slices.ContainsFunc(written.members, func(j int) bool { return keepSettlement.pendingKeeps[j].Source.Kind() != KindConsumedIntoNode })
	default:
	}
}

// renderOf renders w's members, each as key and canonical value, by key.
func (keepSettlement *settlement) renderOf(written *writing) string {
	if len(written.members) == 1 {
		pendingKeep := keepSettlement.pendingKeeps[written.members[0]]
		return pendingKeep.Key + "=" + CanonicalRendering(pendingKeep.Value)
	}
	parts := make([]string, 0, len(written.members))
	for _, i := range written.members {
		pendingKeep := keepSettlement.pendingKeeps[i]
		parts = append(parts, pendingKeep.Key+"="+CanonicalRendering(pendingKeep.Value))
	}
	slices.Sort(parts)
	return strings.Join(parts, "\x00")
}

// markWhole marks each entry kept whole: for a cause read before lowering, or
// as an entry nothing lowers from keeping a unit another writer writes
// otherwise, where JSON holds it whole. An entry kept whole writes no keyword
// for anyone else, and one folding writes what every conjunct agrees on.
func (keepSettlement *settlement) markWhole() {
	for _, pointer := range keepSettlement.order {
		if entry := keepSettlement.entries[pointer]; entry.KeptWhole && len(entry.Whole) > 0 {
			keepSettlement.whole[pointer] = true
		}
	}
	keepSettlement.noteWholeLowered()
	var collided []jsontext.Pointer
	for _, unit := range keepSettlement.units {
		live := slices.DeleteFunc(slices.Clone(unit), func(written *writing) bool { return keepSettlement.heldWhole(written.site) })
		if distinctRenders(live) < 2 {
			continue
		}
		kept := slices.DeleteFunc(slices.Clone(live), func(written *writing) bool { return written.consumed })
		for _, written := range kept {
			entry, ok := keepSettlement.entries[written.site.Pointer]
			if !ok || written.site.Role != WritesBeside || len(entry.Whole) == 0 || foldedOnly(keepSettlement.pendingKeeps, written) || entry.AgainstKept && distinctRenders(kept) < 2 {
				continue
			}
			collided = append(collided, written.site.Pointer)
		}
	}
	for _, pointer := range collided {
		keepSettlement.whole[pointer] = true
		keepSettlement.collided[pointer] = true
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

// foldedOnly reports whether every pending keep of w, indices into pending keeps, is its
// writer's fold's.
func foldedOnly(pendingKeeps []KeptKeywordClaim, written *writing) bool {
	return !slices.ContainsFunc(written.members, func(i int) bool { return pendingKeeps[i].Source.Kind() != KindKeptByFold })
}

// distinctRenders counts the values the writings of unit write.
func distinctRenders(unit []*writing) int {
	if len(unit) < 2 {
		return len(unit)
	}
	seen := make(map[string]bool, len(unit))
	for _, written := range unit {
		seen[written.render] = true
	}
	return len(seen)
}

// heldWhole reports whether what site writes is held by an entry kept whole:
// its own, or one it lowers from that stands around it.
func (keepSettlement *settlement) heldWhole(site ConjunctSite) bool {
	if keepSettlement.whole[site.Pointer] {
		return true
	}
	return slices.ContainsFunc(keepSettlement.wholeLowered, func(around ConjunctSite) bool { return around.contains(site) })
}

// settleUnit places each writing of unit (Settle).
func (keepSettlement *settlement) settleUnit(unit []*writing) {
	var live, held []*writing
	for _, written := range unit {
		if slices.ContainsFunc(written.members, func(i int) bool { return keepSettlement.settled[i].unrendered }) {
			// A value no JSON holds is alike to nothing: its chosen writing refuses it
			// as written flat.
			keepSettlement.place(written, placedPlain)
			continue
		}
		if keepSettlement.heldWhole(written.site) && !written.every {
			held = append(held, written)
			keepSettlement.place(written, placedWhole)
			continue
		}
		live = append(live, written)
	}
	live = keepSettlement.leftAround(keepSettlement.unheld(live), held)
	if len(live) == 0 {
		return
	}
	// An entry kept whole for what it writes otherwise still writes it; one
	// kept whole for another cause writes it for no one else.
	writers := slices.Concat(live, slices.DeleteFunc(slices.Clone(held), func(written *writing) bool { return !keepSettlement.collided[written.site.Pointer] }))
	if distinctRenders(writers) == 1 {
		keepSettlement.settleAlike(live)
		return
	}
	outer := outermost(writers)
	for _, group := range groupByRender(live) {
		chosenWriting := outermost(group)
		switch {
		case chosenWriting == nil:
			// No writer of the value stands around the others, so none holds
			// another's writing: each keeps its own.
			for _, written := range group {
				keepSettlement.placeFor(written, []*writing{written}, placedApart)
			}
		case outer != nil && chosenWriting.site.Pointer == outer.site.Pointer, chosenWriting.site.Role == WritesAtPosition:
			keepSettlement.placeFor(chosenWriting, group, placedPlain)
		default:
			keepSettlement.placeFor(chosenWriting, group, placedApart)
		}
	}
}

// placeFor settles chosen writing, the writing group keeps its one value by, as p:
// where chosen writing reads the value into the node, by the first writing of group
// keeping it, under chosen writing's key, so a value a field holds is written nowhere
// and one written alike by a writer that reads it is kept where that writer
// stands.
func (keepSettlement *settlement) placeFor(chosenWriting *writing, group []*writing, where placement) {
	if !chosenWriting.consumed {
		keepSettlement.place(chosenWriting, where)
		return
	}
	at := slices.IndexFunc(group, func(written *writing) bool { return !written.consumed })
	if at < 0 {
		return
	}
	keepSettlement.place(group[at], where)
	for _, i := range group[at].members {
		keepSettlement.settled[i].apartAt = chosenWriting.site.Pointer
	}
}

// unheld returns live less what a writer kept whole writes, kept at every
// writer, where another writer writes the unit too: an entry kept whole is no
// writer of what it folds, which it holds, but a key no other writer writes.
func (keepSettlement *settlement) unheld(live []*writing) []*writing {
	whole := func(written *writing) bool { return keepSettlement.heldWhole(written.site) }
	if !slices.ContainsFunc(live, whole) || !slices.ContainsFunc(live, func(written *writing) bool { return !whole(written) }) {
		return live
	}
	return slices.DeleteFunc(live, whole)
}

// leftAround returns live less each writing an entry it stands around, one
// the position lowers from, holds kept whole alike, but a key kept at every
// writer: that entry holds the one writing
// (docs/compilers/openapi.md#allof-refinement).
func (keepSettlement *settlement) leftAround(live, held []*writing) []*writing {
	if len(keepSettlement.wholeLowered) == 0 {
		return live
	}
	inside := map[string][]ConjunctSite{}
	for _, heldWriting := range held {
		if heldWriting.site.Role == WritesLoweredFrom {
			inside[heldWriting.render] = append(inside[heldWriting.render], heldWriting.site)
		}
	}
	if len(inside) == 0 {
		return live
	}
	return slices.DeleteFunc(live, func(written *writing) bool {
		return !written.every && !written.consumed && slices.ContainsFunc(inside[written.render], func(conjunctSite ConjunctSite) bool { return written.site.contains(conjunctSite) })
	})
}

// settleAlike places live, writings of one value, as one entry: the outermost
// writer's, else, written by entries none of which stands around another, the
// nearest's for a keyword binding a use and the first's at the position for any
// other. Its one report is the chosen writing's, at the position where nothing but
// order tells the chosen writing from another writer: it binds a use, or another
// entry is written alike.
func (keepSettlement *settlement) settleAlike(live []*writing) {
	if chosenWriting := outermost(live); chosenWriting != nil {
		keepSettlement.placeFor(chosenWriting, live, placedPlain)
		return
	}
	live = slices.DeleteFunc(slices.Clone(live), func(written *writing) bool { return written.consumed })
	if len(live) == 0 {
		return
	}
	chosenWriting := live[0]
	if useBinding(keepSettlement.pendingKeeps[chosenWriting.members[0]].Keyword) {
		for _, written := range live {
			if written.site.Order < chosenWriting.site.Order {
				chosenWriting = written
			}
		}
		keepSettlement.place(chosenWriting, placedPlain)
		reportAtPosition(keepSettlement.settled, chosenWriting, len(live) > 1)
		return
	}
	// Which of several alike reports the one writing turns on the entries as
	// written, and where two are written alike, on the position.
	chosenWriting = slices.MinFunc(live, func(a, b *writing) int {
		return cmp.Or(strings.Compare(keepSettlement.renderedWhole(a.site.Pointer), keepSettlement.renderedWhole(b.site.Pointer)),
			strings.Compare(string(a.site.Pointer), string(b.site.Pointer)))
	})
	keepSettlement.place(chosenWriting, placedPlain)
	for _, i := range chosenWriting.members {
		keepSettlement.settled[i].relocated = true
	}
	whole := keepSettlement.renderedWhole(chosenWriting.site.Pointer)
	reportAtPosition(keepSettlement.settled, chosenWriting, slices.ContainsFunc(live, func(written *writing) bool {
		return written != chosenWriting && keepSettlement.renderedWhole(written.site.Pointer) == whole
	}))
}

// reportAtPosition says in settled, by pending keep, that chosen writing's pending keeps report at
// the position where tied says nothing but order tells chosen writing from another
// writer of its value.
func reportAtPosition(settled []pendingKeepSettlement, chosenWriting *writing, tied bool) {
	for _, i := range chosenWriting.members {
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
// writing it where several write it alike: a residue keyword, and the xml a
// parameter, which holds no XML field, keeps beside it.
func useBinding(keyword string) bool {
	return keyword == "default" || keyword == "readOnly" || keyword == "writeOnly" || keyword == "xml"
}

// outermost returns the writing of ws whose writer stands around every other,
// nil where none does: the position's, else the one nearest the position of
// writers each standing around those below it.
func outermost(writings []*writing) *writing {
	if len(writings) == 1 {
		return writings[0]
	}
	var candidate *writing
	for _, written := range writings {
		switch {
		case written.site.Role == WritesAtPosition:
			return written
		case candidate == nil || len(written.site.Pointer) < len(candidate.site.Pointer):
			candidate = written
		}
	}
	if slices.ContainsFunc(writings, func(other *writing) bool { return !candidate.site.contains(other.site) }) {
		return nil
	}
	return candidate
}

// groupByRender groups ws by the value each writes, in the order first met.
func groupByRender(writings []*writing) [][]*writing {
	var out [][]*writing
	at := make(map[string]int, len(writings))
	for _, written := range writings {
		i, seen := at[written.render]
		if !seen {
			at[written.render] = len(out)
			out = append(out, []*writing{written})
			continue
		}
		out[i] = append(out[i], written)
	}
	return out
}

// place settles each pending keep of w as p.
func (keepSettlement *settlement) place(written *writing, where placement) {
	for _, i := range written.members {
		keepSettlement.settled[i].placed = where
	}
}

// write writes what settled and draws its reports, in the order added: each
// pending keep kept plain under its key with its reports, or by its keeping with the
// others it keeps, and each entry kept whole or apart under its entry key with
// its own.
func (keepSettlement *settlement) write() (ir.Unmodeled, []ir.Diagnostic) {
	out := ir.Unmodeled{}
	pending := keepSettlement.index()
	written := map[jsontext.Pointer]bool{}
	var diags []ir.Diagnostic
	for i := range keepSettlement.pendingKeeps {
		diags = append(diags, keepSettlement.writePendingKeep(&out, i, pending, written)...)
	}
	for _, pointer := range keepSettlement.order {
		if keepSettlement.whole[pointer] && !written[pointer] {
			diags = append(diags, keepSettlement.writeEntry(&out, keepSettlement.entries[pointer].Site)...)
		}
	}
	relocate(out, keepSettlement.pendingKeeps, keepSettlement.settled, keepSettlement.position)
	return out, diags
}

// index settles what a reading pending keeps as nowhere, lists the pending keeps kept apart
// by the entry key holding them, and returns the keywords each keeping keeps
// plain.
func (keepSettlement *settlement) index() map[pendingKeeping][]string {
	pending := map[pendingKeeping][]string{}
	keepSettlement.apartBy = map[jsontext.Pointer][]int{}
	for i, pendingKeep := range keepSettlement.pendingKeeps {
		if pendingKeep.Source.Kind() == KindConsumedIntoNode {
			keepSettlement.settled[i].placed = placedNowhere
		}
		switch {
		case keepSettlement.settled[i].placed == placedApart:
			keepSettlement.apartBy[keepSettlement.settled[i].apartAt] = append(keepSettlement.apartBy[keepSettlement.settled[i].apartAt], i)
		case keepSettlement.settled[i].placed == placedPlain && pendingKeep.KeptBy != nil:
			key := pendingKeeping{keeping: pendingKeep.KeptBy, atPosition: keepSettlement.settled[i].atPosition}
			pending[key] = appendNew(pending[key], pendingKeep.Keyword)
		default:
		}
	}
	return pending
}

// writePendingKeep writes the pending keep at index i as it settled: plain (keepPlain),
// or with the entry its key holds, which written says is written already. A
// writer held by an entry around it kept whole writes nothing of its own.
func (keepSettlement *settlement) writePendingKeep(out *ir.Unmodeled, i int, pending map[pendingKeeping][]string, written map[jsontext.Pointer]bool) []ir.Diagnostic {
	pendingKeep := keepSettlement.pendingKeeps[i]
	switch keepSettlement.settled[i].placed {
	case placedPlain:
		var position *ir.Provenance
		if keepSettlement.settled[i].atPosition {
			position = &keepSettlement.position
		}
		return keepPlain(out, pendingKeep, pending, position)
	case placedApart, placedWhole:
		var diags []ir.Diagnostic
		site := pendingKeep.WrittenBy
		if keepSettlement.settled[i].placed == placedApart {
			site = ConjunctSite{Pointer: keepSettlement.settled[i].apartAt}
			if entry, known := keepSettlement.entries[site.Pointer]; known {
				site = entry.Site
			}
		}
		if own := keepSettlement.settled[i].placed == placedApart || keepSettlement.whole[site.Pointer]; own && !written[site.Pointer] {
			written[site.Pointer] = true
			diags = keepSettlement.writeEntry(out, site)
		}
		if pendingKeep.Source.Kind() == KindKeptByBuild {
			diags = append(diags, unmuted(pendingKeep.Report, pendingKeep.muted)...)
		}
		return diags
	default:
		return nil
	}
}

// relocate places at position each entry of out a pending keep settled relocated
// writes, one written alike by entries none of which stands around another,
// as no one writer's (settleAlike).
func relocate(out ir.Unmodeled, pendingKeeps []KeptKeywordClaim, settled []pendingKeepSettlement, position ir.Provenance) {
	for i, pendingKeep := range pendingKeeps {
		if entry, ok := out[pendingKeep.Key]; ok && settled[i].relocated {
			entry.Provenance = position
			out[pendingKeep.Key] = entry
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
// whole where kept so, else the keywords it keeps apart, and draws the report
// of that one writing.
func (keepSettlement *settlement) writeEntry(out *ir.Unmodeled, site ConjunctSite) []ir.Diagnostic {
	entry, known := keepSettlement.entries[site.Pointer]
	if !known {
		return []ir.Diagnostic{diag.Newf(ir.SeverityError, diag.InternalInvariant, keepSettlement.position,
			"internal: a keyword kept apart from %s names no entry the node holds", site.Pointer)}
	}
	if keepSettlement.whole[site.Pointer] {
		_, held, reason := keepSettlement.keywordsOf(site, placedWhole)
		held = append(held, readAt(keepSettlement.pendingKeeps, keepSettlement.bySite[site.Pointer], held)...)
		PreserveInto(out, site.EntryKey, entry.Whole, reason, entry.Provenance)
		var diags []ir.Diagnostic
		if entry.ReportWhole != nil {
			diags = unmuted(entry.ReportWhole(orderedBy(held, entry.Whole), reason), entry.muted)
		}
		return append(diags, DroppedExtensionDiags(entry.Provenance, entry.Dropped)...)
	}
	apart, _, reason := keepSettlement.keywordsOf(site, placedApart)
	members, err := keepSettlement.apartObject(site, apart, entry.Whole)
	if err != nil {
		return []ir.Diagnostic{unpreservableDiag(site.EntryKey, entry.Provenance, err)}
	}
	PreserveInto(out, site.EntryKey, members, reason, entry.Provenance)
	diags := droppedApart(keepSettlement, site, entry.Provenance)
	if entry.ReportApart == nil {
		return diags
	}
	var reports []ir.Diagnostic
	for _, keys := range keepSettlement.apartReadings(site) {
		reports = append(reports, entry.ReportApart(orderedBy(keys, entry.Whole))...)
	}
	return append(diags, unmuted(reports, entry.muted)...)
}

// droppedApart warns of each vendor extension that a pending keep in pendingKeeps keeps apart
// under site's key leaves out of the value written (claimSettlement.dropped),
// at the keyword its writer writes, credited as the entry kept at held, the
// entry it settled under, is.
func droppedApart(keepSettlement *settlement, site ConjunctSite, held ir.Provenance) []ir.Diagnostic {
	apart := keepSettlement.pendingKeepsAt(site, placedApart)
	diags := make([]ir.Diagnostic, 0, len(apart))
	for _, i := range apart {
		pendingKeep := keepSettlement.pendingKeeps[i]
		at := held
		at.Pointer = pendingKeep.WrittenBy.Pointer + ids.Ptr(pendingKeep.Keyword)
		diags = append(diags, DroppedExtensionDiags(at, keepSettlement.settled[i].dropped)...)
	}
	return diags
}

// apartReadings returns the keywords site keeps apart that no chosen writing reported
// where kept, by the reading keeping them, in the order added: each keeping's
// own, and the rest as one.
func (keepSettlement *settlement) apartReadings(site ConjunctSite) [][]string {
	var out [][]string
	at := map[any]int{}
	for _, i := range keepSettlement.pendingKeepsAt(site, placedApart) {
		pendingKeep := keepSettlement.pendingKeeps[i]
		if keepSettlement.settled[i].placed != placedApart || pendingKeep.Source.Kind() == KindKeptByBuild {
			continue
		}
		var group any = pendingKeep.KeptBy
		if pendingKeep.reading != nil {
			group = pendingKeep.reading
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

// keywordsOf returns the keywords of the pending keeps site settled as p, in the
// order pending, all of them and those no chosen writing reported where kept, and the
// reason they share, else degraded_lowering: of an entry kept whole, the
// reason what it leaves unread shares, what its fold keeps typed as any
// entry's is.
func (keepSettlement *settlement) keywordsOf(site ConjunctSite, where placement) (all, unreported []string, reason ir.UnmodeledReason) {
	counted := 0
	for _, i := range keepSettlement.pendingKeepsAt(site, where) {
		pendingKeep := keepSettlement.pendingKeeps[i]
		if keepSettlement.settled[i].placed != where {
			continue
		}
		all = appendNew(all, pendingKeep.Keyword)
		if pendingKeep.Source.Kind() != KindKeptByBuild {
			unreported = appendNew(unreported, pendingKeep.Keyword)
		}
		if where == placedWhole && pendingKeep.Source.Kind() == KindKeptByFold {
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

// readAt returns the keywords the pending keeps at, indices into pending keeps of one
// writer's, read into the node, but those of named: the writer's entry kept
// whole holds them too, so its report names them.
func readAt(pendingKeeps []KeptKeywordClaim, at []int, named []string) []string {
	var out []string
	for _, i := range at {
		if keyword := pendingKeeps[i].Keyword; pendingKeeps[i].Source.Kind() == KindConsumedIntoNode && !slices.Contains(named, keyword) {
			out = appendNew(out, keyword)
		}
	}
	return out
}

// pendingKeepsAt returns the indices of the pending keeps site holds as p: its own kept
// whole, or those kept apart under its key, its own and another writer's it
// stands in for (placeFor).
func (keepSettlement *settlement) pendingKeepsAt(site ConjunctSite, where placement) []int {
	if where != placedApart {
		return keepSettlement.bySite[site.Pointer]
	}
	return keepSettlement.apartBy[site.Pointer]
}

// apartObject renders the keywords apart that site keeps as one object, each
// member spelled as whole, the entry as written, holds it, though another
// writer's alike reading stands in for it there (placeFor), else as pending,
// in the order whole writes them.
func (keepSettlement *settlement) apartObject(site ConjunctSite, apart []string, whole jsontext.Value) (jsontext.Value, error) {
	members := wholeMembers(whole)
	for _, i := range keepSettlement.pendingKeepsAt(site, placedApart) {
		pendingKeep := keepSettlement.pendingKeeps[i]
		if _, held := members[pendingKeep.Keyword]; !held {
			members[pendingKeep.Keyword] = pendingKeep.Value
		}
	}
	buf := []byte{'{'}
	for index, keyword := range orderedBy(apart, whole) {
		name, err := jsontext.AppendQuote(nil, keyword)
		if err != nil {
			return nil, fmt.Errorf("render kept keyword %q: %w", keyword, err)
		}
		if index > 0 {
			buf = append(buf, ',')
		}
		buf = append(append(append(buf, name...), ':'), members[keyword]...)
	}
	return jsontext.Value(append(buf, '}')), nil
}
