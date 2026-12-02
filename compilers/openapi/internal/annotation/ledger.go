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

// WritingRole is how one writer of a node stands to the position the node
// stands for (docs/compilers/openapi.md#allof-inline-residue).
type WritingRole uint8

const (
	// WritesAtPosition is the schema written at the position, or the carrier
	// holding it: the outermost writer of every node.
	WritesAtPosition WritingRole = iota
	// WritesLoweredFrom is an inline allOf entry the position lowers from: its
	// inline principal, or a wrapper out of whose allOf the principal is
	// flattened, each standing around the entries written inside it.
	WritesLoweredFrom
	// WritesBeside is any other allOf entry: one the position composes or
	// refines beside its principal, or a $ref entry naming nothing.
	WritesBeside
)

// ConjunctIndex is where a writing site is among the conjuncts of the allOf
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

// WritingSite is one writer of a node: where it is written, which no other
// writer of the node shares, how it stands to the position, the key what it
// keeps apart from another writer is held under (EntryKey, "" for the
// position) and where it is among the allOf's conjuncts (Order).
type WritingSite struct {
	Pointer  jsontext.Pointer
	EntryKey string
	Role     WritingRole
	Order    ConjunctIndex
}

// contains reports whether s stands around other: the position around every
// writer, and an entry the position lowers from around each written inside it.
func (s WritingSite) contains(other WritingSite) bool {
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
// node settles (KeptKeywordClaims): kept as claimed where the writer is the
// node's only one, and otherwise as the settlement places it, under its own
// key, apart under its writer's entry key, or in its writer's entry kept
// whole.
type KeptKeywordClaim struct {
	// Key is the Unmodeled key the value is kept under where kept as claimed
	// (EntryKey).
	Key string
	// Keyword is the keyword the value is written under.
	Keyword string
	// Modifies is the key of the bound a boolean exclusive flag modifies, with
	// whose claims it settles as one, and empty for any other value.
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
	// Report is what the writer reports of the value kept as claimed, unless
	// KeptBy reports it.
	Report []ir.Diagnostic
	// Source is where the value comes from, which says how the settlement
	// places and reports it. Add records a claim naming none as KeptByReader.
	Source KeptKeywordSource
	// KeptBy is the keeping that writes the value and reports it with the
	// others it keeps, nil where the value is kept under Key as written.
	KeptBy *KeptKeywordKeeping
	// Provenance is where the value is written, which the entry keeping it
	// carries.
	Provenance ir.Provenance
	// WrittenBy is the writer of the node that keeps the value.
	WrittenBy WritingSite
	// KeptAtEveryWritingSite says the value is kept wherever a writer writes
	// it, never dropped because another writer's entry, kept whole or standing
	// around it, holds the same value: a promotion reads its key at each.
	KeptAtEveryWritingSite bool
	// reading names the one reading the claim is reported with where kept
	// apart (AsOneReading), nil for its keeping's own.
	reading *reading
	// muted holds the reports another report stands for (DropReports).
	muted func(ir.Diagnostic) bool
}

// reading is one reading of one writer, the claims of which are reported
// together where kept apart.
type reading struct{ _ byte }

// AsOneReading marks every claim claims holds as one reading of its writer,
// reported together where kept apart.
func (claims *KeptKeywordClaims) AsOneReading() {
	one := &reading{}
	for i := range claims.claims {
		claims.claims[i].reading = one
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
	Site        WritingSite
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

// KeptKeywordClaims is a node's ledger: what each of its writers keeps,
// settled once into the node's Unmodeled and the reports of what it holds
// (docs/compilers/openapi.md#allof-inline-residue). The zero value is empty.
// It settles once: Add and AddEntry record nothing after Settle.
type KeptKeywordClaims struct {
	claims  []KeptKeywordClaim
	entries []KeptEntry
	settled bool
}

// Add records claim, one naming no Source as KeptByReader. A claim with no
// value keeps nothing and is refused, and so is every claim once claims has
// settled.
func (claims *KeptKeywordClaims) Add(claim KeptKeywordClaim) {
	if claims.settled || len(claim.Value) == 0 && claim.Written == nil || claim.Key == "" {
		return
	}
	if claim.Source == nil {
		claim.Source = KeptByReader{}
	}
	claims.claims = append(claims.claims, claim)
}

// AddEntry records entry, unless claims has settled. A second record of one
// site completes the first where the claims settle, which merges the records
// by pointer once (completeEntry): scanning the entries for each record's site
// is quadratic in them.
func (claims *KeptKeywordClaims) AddEntry(entry KeptEntry) {
	if claims.settled {
		return
	}
	claims.entries = append(claims.entries, entry)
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

// AddAll records what other holds after what claims holds, in order: each of
// its entries as AddEntry records one, and each of its claims as Add does.
func (claims *KeptKeywordClaims) AddAll(other KeptKeywordClaims) {
	for _, entry := range other.entries {
		claims.AddEntry(entry)
	}
	for _, claim := range other.claims {
		claims.Add(claim)
	}
}

// DropReports drops each report drop holds of what claims would report once
// settled, for a writer whose reports another report stands for.
func (claims *KeptKeywordClaims) DropReports(drop func(ir.Diagnostic) bool) {
	for i := range claims.claims {
		claims.claims[i].muted = drop
	}
	for i := range claims.entries {
		claims.entries[i].muted = drop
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

// Keywords returns the keywords claims keeps, by its writers' claims, each
// once, in the order first claimed.
func (claims *KeptKeywordClaims) Keywords() []string {
	var out []string
	seen := map[string]bool{}
	for _, claim := range claims.claims {
		if claim.Source.Kind() != KindConsumedIntoNode && !seen[claim.Keyword] {
			seen[claim.Keyword] = true
			out = append(out, claim.Keyword)
		}
	}
	return out
}

// KeptUnderOwnKeyAt returns the keywords claims holds written on the schema at
// pointer and kept there under their own key, each once, in the order first
// claimed: a writer's own reading of a keyword is no keep.
func (claims *KeptKeywordClaims) KeptUnderOwnKeyAt(pointer jsontext.Pointer) []string {
	var out []string
	for _, claim := range claims.claims {
		if claim.Source.Kind() != KindConsumedIntoNode && claim.Key == EntryKey("", claim.Keyword) && claim.Provenance.Pointer == pointer+ids.Ptr(claim.Keyword) &&
			!slices.Contains(out, claim.Keyword) {
			out = append(out, claim.Keyword)
		}
	}
	return out
}

// keepPlain keeps claim under its key, as claimed, or by its keeping with
// the others it keeps, which pending holds until kept, and returns the
// reports drawn: at position where it is not nil, as the node reports there a
// value several entries keep alike (settlement.settleAlike).
func keepPlain(out *ir.Unmodeled, claim KeptKeywordClaim, pending map[pendingKeeping][]string, position *ir.Provenance) []ir.Diagnostic {
	if claim.KeptBy == nil {
		PreserveInto(out, claim.Key, claim.Value, claim.Reason, claim.Provenance)
		return reportedAt(unmuted(claim.Report, claim.muted), position)
	}
	key := pendingKeeping{keeping: claim.KeptBy, atPosition: position != nil}
	keys, waiting := pending[key]
	if !waiting {
		return nil
	}
	delete(pending, key)
	keep := claim.KeptBy.Keep
	if position != nil && claim.KeptBy.KeepAtPosition != nil {
		keep = claim.KeptBy.KeepAtPosition
	}
	return reportedAt(unmuted(keep(out, keys), claim.muted), position)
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

// Empty reports whether claims holds nothing.
func (claims *KeptKeywordClaims) Empty() bool {
	return len(claims.claims) == 0 && len(claims.entries) == 0
}

// Settle groups the claims by key, a bound with its boolean flag as one unit,
// and compares the writers' values by rendering, member order aside. One value
// is one entry, the outermost writer's, at position where no writer stands
// around the others; several are the outermost's under the plain key and each
// other writer's under its entry key, whole for an entry nothing lowers from.
// It returns the Unmodeled entries and the reports of what they hold, and
// leaves claims settled, refusing what is added to it after.
func (claims *KeptKeywordClaims) Settle(position ir.Provenance) (ir.Unmodeled, []ir.Diagnostic) {
	claims.settled = true
	if claims.Empty() {
		return nil, nil
	}
	ledger := newSettlement(claims, position)
	ledger.markWhole()
	for _, unit := range ledger.units {
		ledger.settleUnit(unit)
	}
	return ledger.write()
}

// settlement is one Settle's working state: the writings of each unit, in the
// order first claimed, the entries by pointer, the claims each site makes,
// which sites are kept whole, and what each claim settled as (settled, by the
// claim's index).
type settlement struct {
	claims       []KeptKeywordClaim
	entries      map[jsontext.Pointer]KeptEntry
	order        []jsontext.Pointer
	units        [][]*writing
	bySite       map[jsontext.Pointer][]int
	whole        map[jsontext.Pointer]bool
	collided     map[jsontext.Pointer]bool
	wholeLowered []WritingSite
	settled      []claimSettlement
	apartBy      map[jsontext.Pointer][]int
	// wholeRendering is each entry's Whole as rendered for comparison, by
	// its site's pointer, rendered where first compared (renderedWhole).
	wholeRendering map[jsontext.Pointer]string
	position       ir.Provenance
}

// claimSettlement is what one claim settled as: its placement, the pointer
// of the entry whose key holds it where placed apart, whether its reports are
// drawn at the position (reportAtPosition) and its entry placed there
// (relocate), whether no JSON holds its value, and the vendor extensions its
// value, rendered from the node it is written as, leaves out.
type claimSettlement struct {
	apartAt    jsontext.Pointer
	dropped    []jsontext.Pointer
	placed     placement
	atPosition bool
	relocated  bool
	unrendered bool
}

// writing is what one writer writes of one unit: the claims, by index, and
// their rendering, member order aside.
type writing struct {
	site     WritingSite
	members  []int
	render   string
	every    bool
	consumed bool
}

// placement is what a claim settled as.
type placement uint8

const (
	// placedNowhere is a claim dropped as one writing of a value kept elsewhere.
	placedNowhere placement = iota
	// placedPlain is a claim kept under its own key.
	placedPlain
	// placedApart is a claim kept under its writer's entry key.
	placedApart
	// placedWhole is a claim its writer's entry holds, kept whole.
	placedWhole
)

// unitSite keys the writing of one unit by one writer.
type unitSite struct {
	unit string
	site jsontext.Pointer
}

// newSettlement groups claims into writings by unit and writer.
func newSettlement(claims *KeptKeywordClaims, position ir.Provenance) *settlement {
	ledger := &settlement{
		claims:         claims.claims,
		entries:        make(map[jsontext.Pointer]KeptEntry, len(claims.entries)),
		bySite:         map[jsontext.Pointer][]int{},
		whole:          map[jsontext.Pointer]bool{},
		collided:       map[jsontext.Pointer]bool{},
		settled:        make([]claimSettlement, len(claims.claims)),
		wholeRendering: map[jsontext.Pointer]string{},
		position:       position,
	}
	for _, entry := range claims.entries {
		if held, seen := ledger.entries[entry.Site.Pointer]; seen {
			ledger.entries[entry.Site.Pointer] = completeEntry(held, entry)
			continue
		}
		ledger.entries[entry.Site.Pointer] = entry
		ledger.order = append(ledger.order, entry.Site.Pointer)
	}
	byUnit := map[string]int{}
	writings := map[unitSite]*writing{}
	for i, claim := range claims.claims {
		ledger.bySite[claim.WrittenBy.Pointer] = append(ledger.bySite[claim.WrittenBy.Pointer], i)
		ledger.settled[i].apartAt = claim.WrittenBy.Pointer
		unit := cmp.Or(claim.Modifies, claim.Key)
		at, seen := byUnit[unit]
		if !seen {
			at = len(ledger.units)
			byUnit[unit] = at
			ledger.units = append(ledger.units, nil)
		}
		key := unitSite{unit: unit, site: claim.WrittenBy.Pointer}
		if w, held := writings[key]; held {
			ledger.join(w, i)
			continue
		}
		w := &writing{site: claim.WrittenBy, members: []int{i}, every: claim.KeptAtEveryWritingSite, consumed: claim.Source.Kind() == KindConsumedIntoNode}
		writings[key] = w
		ledger.units[at] = append(ledger.units[at], w)
	}
	for i, claim := range ledger.claims {
		if claim.Written == nil {
			continue
		}
		raw, dropped, err := RenderDroppingExtensions(claim.Written)
		ledger.settled[i].dropped = dropped
		if len(claim.Value) == 0 {
			ledger.claims[i].Value, ledger.settled[i].unrendered = raw, err != nil || len(raw) == 0
		}
	}
	for _, unit := range ledger.units {
		for _, w := range unit {
			w.render = ledger.renderOf(w)
		}
	}
	return ledger
}

// join adds the claim at index i to w, its writer's writing of the claim's
// unit: what a writer keeps of a key stands for what it reads of it, and a
// second reading of a key it holds already adds nothing.
func (ledger *settlement) join(w *writing, i int) {
	claim := ledger.claims[i]
	at := slices.IndexFunc(w.members, func(j int) bool { return ledger.claims[j].Key == claim.Key })
	switch {
	case at < 0:
		w.members = append(w.members, i)
		w.every = w.every && claim.KeptAtEveryWritingSite
		w.consumed = w.consumed && claim.Source.Kind() == KindConsumedIntoNode
	case ledger.claims[w.members[at]].Source.Kind() == KindConsumedIntoNode && claim.Source.Kind() != KindConsumedIntoNode:
		w.members[at] = i
		w.consumed = !slices.ContainsFunc(w.members, func(j int) bool { return ledger.claims[j].Source.Kind() != KindConsumedIntoNode })
	default:
	}
}

// renderOf renders w's members, each as key and canonical value, by key.
func (ledger *settlement) renderOf(w *writing) string {
	if len(w.members) == 1 {
		claim := ledger.claims[w.members[0]]
		return claim.Key + "=" + CanonicalRendering(claim.Value)
	}
	parts := make([]string, 0, len(w.members))
	for _, i := range w.members {
		claim := ledger.claims[i]
		parts = append(parts, claim.Key+"="+CanonicalRendering(claim.Value))
	}
	slices.Sort(parts)
	return strings.Join(parts, "\x00")
}

// markWhole marks each entry kept whole: for a cause read before lowering, or
// as an entry nothing lowers from keeping a unit another writer writes
// otherwise, where JSON holds it whole. An entry kept whole writes no keyword
// for anyone else, and one folding writes what every conjunct agrees on.
func (ledger *settlement) markWhole() {
	for _, pointer := range ledger.order {
		if entry := ledger.entries[pointer]; entry.KeptWhole && len(entry.Whole) > 0 {
			ledger.whole[pointer] = true
		}
	}
	ledger.noteWholeLowered()
	var collided []jsontext.Pointer
	for _, unit := range ledger.units {
		live := slices.DeleteFunc(slices.Clone(unit), func(w *writing) bool { return ledger.heldWhole(w.site) })
		if distinctRenders(live) < 2 {
			continue
		}
		kept := slices.DeleteFunc(slices.Clone(live), func(w *writing) bool { return w.consumed })
		for _, w := range kept {
			entry, ok := ledger.entries[w.site.Pointer]
			if !ok || w.site.Role != WritesBeside || len(entry.Whole) == 0 || foldedOnly(ledger.claims, w) || entry.AgainstKept && distinctRenders(kept) < 2 {
				continue
			}
			collided = append(collided, w.site.Pointer)
		}
	}
	for _, pointer := range collided {
		ledger.whole[pointer] = true
		ledger.collided[pointer] = true
	}
	ledger.noteWholeLowered()
}

// noteWholeLowered lists the entries kept whole the position lowers from, each
// holding what is written inside it.
func (ledger *settlement) noteWholeLowered() {
	ledger.wholeLowered = ledger.wholeLowered[:0]
	for _, pointer := range ledger.order {
		if entry := ledger.entries[pointer]; ledger.whole[pointer] && entry.Site.Role == WritesLoweredFrom {
			ledger.wholeLowered = append(ledger.wholeLowered, entry.Site)
		}
	}
}

// foldedOnly reports whether every claim of w, indices into claims, is its
// writer's fold's.
func foldedOnly(claims []KeptKeywordClaim, w *writing) bool {
	return !slices.ContainsFunc(w.members, func(i int) bool { return claims[i].Source.Kind() != KindKeptByFold })
}

// distinctRenders counts the values the writings of unit write.
func distinctRenders(unit []*writing) int {
	if len(unit) < 2 {
		return len(unit)
	}
	seen := make(map[string]bool, len(unit))
	for _, w := range unit {
		seen[w.render] = true
	}
	return len(seen)
}

// heldWhole reports whether what site writes is held by an entry kept whole:
// its own, or one it lowers from that stands around it.
func (ledger *settlement) heldWhole(site WritingSite) bool {
	if ledger.whole[site.Pointer] {
		return true
	}
	return slices.ContainsFunc(ledger.wholeLowered, func(around WritingSite) bool { return around.contains(site) })
}

// settleUnit places each writing of unit (Settle).
func (ledger *settlement) settleUnit(unit []*writing) {
	var live, held []*writing
	for _, w := range unit {
		if slices.ContainsFunc(w.members, func(i int) bool { return ledger.settled[i].unrendered }) {
			// A value no JSON holds is alike to nothing: its keeper refuses it
			// as written flat.
			ledger.place(w, placedPlain)
			continue
		}
		if ledger.heldWhole(w.site) && !w.every {
			held = append(held, w)
			ledger.place(w, placedWhole)
			continue
		}
		live = append(live, w)
	}
	live = ledger.leftAround(ledger.unheld(live), held)
	if len(live) == 0 {
		return
	}
	// An entry kept whole for what it writes otherwise still writes it; one
	// kept whole for another cause writes it for no one else.
	writers := slices.Concat(live, slices.DeleteFunc(slices.Clone(held), func(w *writing) bool { return !ledger.collided[w.site.Pointer] }))
	if distinctRenders(writers) == 1 {
		ledger.settleAlike(live)
		return
	}
	outer := outermost(writers)
	for _, group := range groupByRender(live) {
		keeper := outermost(group)
		switch {
		case keeper == nil:
			// No writer of the value stands around the others, so none holds
			// another's writing: each keeps its own.
			for _, w := range group {
				ledger.placeFor(w, []*writing{w}, placedApart)
			}
		case outer != nil && keeper.site.Pointer == outer.site.Pointer, keeper.site.Role == WritesAtPosition:
			ledger.placeFor(keeper, group, placedPlain)
		default:
			ledger.placeFor(keeper, group, placedApart)
		}
	}
}

// placeFor settles keeper, the writing group keeps its one value by, as p:
// where keeper reads the value into the node, by the first writing of group
// keeping it, under keeper's key, so a value a field holds is written nowhere
// and one written alike by a writer that reads it is kept where that writer
// stands.
func (ledger *settlement) placeFor(keeper *writing, group []*writing, p placement) {
	if !keeper.consumed {
		ledger.place(keeper, p)
		return
	}
	at := slices.IndexFunc(group, func(w *writing) bool { return !w.consumed })
	if at < 0 {
		return
	}
	ledger.place(group[at], p)
	for _, i := range group[at].members {
		ledger.settled[i].apartAt = keeper.site.Pointer
	}
}

// unheld returns live less what a writer kept whole writes, kept at every
// writer, where another writer writes the unit too: an entry kept whole is no
// writer of what it folds, which it holds, but a key no other writer writes.
func (ledger *settlement) unheld(live []*writing) []*writing {
	whole := func(w *writing) bool { return ledger.heldWhole(w.site) }
	if !slices.ContainsFunc(live, whole) || !slices.ContainsFunc(live, func(w *writing) bool { return !whole(w) }) {
		return live
	}
	return slices.DeleteFunc(live, whole)
}

// leftAround returns live less each writing an entry it stands around, one
// the position lowers from, holds kept whole alike, but a key kept at every
// writer: that entry holds the one writing
// (docs/compilers/openapi.md#allof-refinement).
func (ledger *settlement) leftAround(live, held []*writing) []*writing {
	if len(ledger.wholeLowered) == 0 {
		return live
	}
	inside := map[string][]WritingSite{}
	for _, h := range held {
		if h.site.Role == WritesLoweredFrom {
			inside[h.render] = append(inside[h.render], h.site)
		}
	}
	if len(inside) == 0 {
		return live
	}
	return slices.DeleteFunc(live, func(w *writing) bool {
		return !w.every && !w.consumed && slices.ContainsFunc(inside[w.render], func(h WritingSite) bool { return w.site.contains(h) })
	})
}

// settleAlike places live, writings of one value, as one entry: the outermost
// writer's, else, written by entries none of which stands around another, the
// nearest's for a keyword binding a use and the first's at the position for any
// other. Its one report is the keeper's, at the position where nothing but
// order tells the keeper from another writer: it binds a use, or another
// entry is written alike.
func (ledger *settlement) settleAlike(live []*writing) {
	if keeper := outermost(live); keeper != nil {
		ledger.placeFor(keeper, live, placedPlain)
		return
	}
	live = slices.DeleteFunc(slices.Clone(live), func(w *writing) bool { return w.consumed })
	if len(live) == 0 {
		return
	}
	keeper := live[0]
	if useBinding(ledger.claims[keeper.members[0]].Keyword) {
		for _, w := range live {
			if w.site.Order < keeper.site.Order {
				keeper = w
			}
		}
		ledger.place(keeper, placedPlain)
		reportAtPosition(ledger.settled, keeper, len(live) > 1)
		return
	}
	// Which of several alike reports the one writing turns on the entries as
	// written, and where two are written alike, on the position.
	keeper = slices.MinFunc(live, func(a, b *writing) int {
		return cmp.Or(strings.Compare(ledger.renderedWhole(a.site.Pointer), ledger.renderedWhole(b.site.Pointer)),
			strings.Compare(string(a.site.Pointer), string(b.site.Pointer)))
	})
	ledger.place(keeper, placedPlain)
	for _, i := range keeper.members {
		ledger.settled[i].relocated = true
	}
	whole := ledger.renderedWhole(keeper.site.Pointer)
	reportAtPosition(ledger.settled, keeper, slices.ContainsFunc(live, func(w *writing) bool {
		return w != keeper && ledger.renderedWhole(w.site.Pointer) == whole
	}))
}

// reportAtPosition says in settled, by claim, that keeper's claims report at
// the position where tied says nothing but order tells keeper from another
// writer of its value.
func reportAtPosition(settled []claimSettlement, keeper *writing, tied bool) {
	for _, i := range keeper.members {
		settled[i].atPosition = tied
	}
}

// renderedWhole is the Whole of the entry written at pointer as rendered for
// comparison (CanonicalRendering), rendered once per settlement.
func (ledger *settlement) renderedWhole(pointer jsontext.Pointer) string {
	if rendered, seen := ledger.wholeRendering[pointer]; seen {
		return rendered
	}
	rendered := CanonicalRendering(ledger.entries[pointer].Whole)
	ledger.wholeRendering[pointer] = rendered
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
func outermost(ws []*writing) *writing {
	if len(ws) == 1 {
		return ws[0]
	}
	var candidate *writing
	for _, w := range ws {
		switch {
		case w.site.Role == WritesAtPosition:
			return w
		case candidate == nil || len(w.site.Pointer) < len(candidate.site.Pointer):
			candidate = w
		}
	}
	if slices.ContainsFunc(ws, func(other *writing) bool { return !candidate.site.contains(other.site) }) {
		return nil
	}
	return candidate
}

// groupByRender groups ws by the value each writes, in the order first met.
func groupByRender(ws []*writing) [][]*writing {
	var out [][]*writing
	at := make(map[string]int, len(ws))
	for _, w := range ws {
		i, seen := at[w.render]
		if !seen {
			at[w.render] = len(out)
			out = append(out, []*writing{w})
			continue
		}
		out[i] = append(out[i], w)
	}
	return out
}

// place settles each claim of w as p.
func (ledger *settlement) place(w *writing, p placement) {
	for _, i := range w.members {
		ledger.settled[i].placed = p
	}
}

// write writes what settled and draws its reports, in the order claimed: each
// claim kept plain under its key with its reports, or by its keeping with the
// others it keeps, and each entry kept whole or apart under its entry key with
// its own.
func (ledger *settlement) write() (ir.Unmodeled, []ir.Diagnostic) {
	out := ir.Unmodeled{}
	pending := ledger.index()
	written := map[jsontext.Pointer]bool{}
	var diags []ir.Diagnostic
	for i := range ledger.claims {
		diags = append(diags, ledger.writeClaim(&out, i, pending, written)...)
	}
	for _, pointer := range ledger.order {
		if ledger.whole[pointer] && !written[pointer] {
			diags = append(diags, ledger.writeEntry(&out, ledger.entries[pointer].Site)...)
		}
	}
	relocate(out, ledger.claims, ledger.settled, ledger.position)
	return out, diags
}

// index settles what a reading claims as nowhere, lists the claims kept apart
// by the entry key holding them, and returns the keywords each keeping keeps
// plain.
func (ledger *settlement) index() map[pendingKeeping][]string {
	pending := map[pendingKeeping][]string{}
	ledger.apartBy = map[jsontext.Pointer][]int{}
	for i, claim := range ledger.claims {
		if claim.Source.Kind() == KindConsumedIntoNode {
			ledger.settled[i].placed = placedNowhere
		}
		switch {
		case ledger.settled[i].placed == placedApart:
			ledger.apartBy[ledger.settled[i].apartAt] = append(ledger.apartBy[ledger.settled[i].apartAt], i)
		case ledger.settled[i].placed == placedPlain && claim.KeptBy != nil:
			key := pendingKeeping{keeping: claim.KeptBy, atPosition: ledger.settled[i].atPosition}
			pending[key] = appendNew(pending[key], claim.Keyword)
		default:
		}
	}
	return pending
}

// writeClaim writes the claim at index i as it settled: plain (keepPlain),
// or with the entry its key holds, which written says is written already. A
// writer held by an entry around it kept whole writes nothing of its own.
func (ledger *settlement) writeClaim(out *ir.Unmodeled, i int, pending map[pendingKeeping][]string, written map[jsontext.Pointer]bool) []ir.Diagnostic {
	claim := ledger.claims[i]
	switch ledger.settled[i].placed {
	case placedPlain:
		var position *ir.Provenance
		if ledger.settled[i].atPosition {
			position = &ledger.position
		}
		return keepPlain(out, claim, pending, position)
	case placedApart, placedWhole:
		var diags []ir.Diagnostic
		site := claim.WrittenBy
		if ledger.settled[i].placed == placedApart {
			site = WritingSite{Pointer: ledger.settled[i].apartAt}
			if entry, known := ledger.entries[site.Pointer]; known {
				site = entry.Site
			}
		}
		if own := ledger.settled[i].placed == placedApart || ledger.whole[site.Pointer]; own && !written[site.Pointer] {
			written[site.Pointer] = true
			diags = ledger.writeEntry(out, site)
		}
		if claim.Source.Kind() == KindKeptByBuild {
			diags = append(diags, unmuted(claim.Report, claim.muted)...)
		}
		return diags
	default:
		return nil
	}
}

// relocate places at position each entry of out a claim settled relocated
// writes, one written alike by entries none of which stands around another,
// as no one writer's (settleAlike).
func relocate(out ir.Unmodeled, claims []KeptKeywordClaim, settled []claimSettlement, position ir.Provenance) {
	for i, claim := range claims {
		if entry, ok := out[claim.Key]; ok && settled[i].relocated {
			entry.Provenance = position
			out[claim.Key] = entry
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
func (ledger *settlement) writeEntry(out *ir.Unmodeled, site WritingSite) []ir.Diagnostic {
	entry, known := ledger.entries[site.Pointer]
	if !known {
		return []ir.Diagnostic{diag.Newf(ir.SeverityError, diag.InternalInvariant, ledger.position,
			"internal: a keyword kept apart from %s names no entry the node holds", site.Pointer)}
	}
	if ledger.whole[site.Pointer] {
		_, held, reason := ledger.keywordsOf(site, placedWhole)
		held = append(held, readAt(ledger.claims, ledger.bySite[site.Pointer], held)...)
		PreserveInto(out, site.EntryKey, entry.Whole, reason, entry.Provenance)
		var diags []ir.Diagnostic
		if entry.ReportWhole != nil {
			diags = unmuted(entry.ReportWhole(orderedBy(held, entry.Whole), reason), entry.muted)
		}
		return append(diags, DroppedExtensionDiags(entry.Provenance, entry.Dropped)...)
	}
	apart, _, reason := ledger.keywordsOf(site, placedApart)
	members, err := ledger.apartObject(site, apart, entry.Whole)
	if err != nil {
		return []ir.Diagnostic{unpreservableDiag(site.EntryKey, entry.Provenance, err)}
	}
	PreserveInto(out, site.EntryKey, members, reason, entry.Provenance)
	diags := droppedApart(ledger, site, entry.Provenance)
	if entry.ReportApart == nil {
		return diags
	}
	var reports []ir.Diagnostic
	for _, keys := range ledger.apartReadings(site) {
		reports = append(reports, entry.ReportApart(orderedBy(keys, entry.Whole))...)
	}
	return append(diags, unmuted(reports, entry.muted)...)
}

// droppedApart warns of each vendor extension that a claim ledger keeps apart
// under site's key leaves out of the value written (claimSettlement.dropped),
// at the keyword its writer writes, credited as the entry kept at held, the
// entry it settled under, is.
func droppedApart(ledger *settlement, site WritingSite, held ir.Provenance) []ir.Diagnostic {
	apart := ledger.claimsAt(site, placedApart)
	diags := make([]ir.Diagnostic, 0, len(apart))
	for _, i := range apart {
		claim := ledger.claims[i]
		at := held
		at.Pointer = claim.WrittenBy.Pointer + ids.Ptr(claim.Keyword)
		diags = append(diags, DroppedExtensionDiags(at, ledger.settled[i].dropped)...)
	}
	return diags
}

// apartReadings returns the keywords site keeps apart that no keeper reported
// where kept, by the reading keeping them, in the order claimed: each keeping's
// own, and the rest as one.
func (ledger *settlement) apartReadings(site WritingSite) [][]string {
	var out [][]string
	at := map[any]int{}
	for _, i := range ledger.claimsAt(site, placedApart) {
		claim := ledger.claims[i]
		if ledger.settled[i].placed != placedApart || claim.Source.Kind() == KindKeptByBuild {
			continue
		}
		var group any = claim.KeptBy
		if claim.reading != nil {
			group = claim.reading
		}
		n, seen := at[group]
		if !seen {
			n = len(out)
			at[group] = n
			out = append(out, nil)
		}
		out[n] = appendNew(out[n], claim.Keyword)
	}
	return out
}

// keywordsOf returns the keywords of the claims site settled as p, in the
// order claimed, all of them and those no keeper reported where kept, and the
// reason they share, else degraded_lowering: of an entry kept whole, the
// reason what it leaves unread shares, what its fold keeps typed as any
// entry's is.
func (ledger *settlement) keywordsOf(site WritingSite, p placement) (all, unreported []string, reason ir.UnmodeledReason) {
	counted := 0
	for _, i := range ledger.claimsAt(site, p) {
		claim := ledger.claims[i]
		if ledger.settled[i].placed != p {
			continue
		}
		all = appendNew(all, claim.Keyword)
		if claim.Source.Kind() != KindKeptByBuild {
			unreported = appendNew(unreported, claim.Keyword)
		}
		if p == placedWhole && claim.Source.Kind() == KindKeptByFold {
			continue
		}
		switch {
		case counted == 0:
			reason = claim.Reason
		case reason != claim.Reason:
			reason = ir.ReasonDegradedLowering
		}
		counted++
	}
	if counted == 0 {
		reason = ir.ReasonDegradedLowering
	}
	return all, unreported, reason
}

// readAt returns the keywords the claims at, indices into claims of one
// writer's, read into the node, but those of named: the writer's entry kept
// whole holds them too, so its report names them.
func readAt(claims []KeptKeywordClaim, at []int, named []string) []string {
	var out []string
	for _, i := range at {
		if keyword := claims[i].Keyword; claims[i].Source.Kind() == KindConsumedIntoNode && !slices.Contains(named, keyword) {
			out = appendNew(out, keyword)
		}
	}
	return out
}

// claimsAt returns the indices of the claims site holds as p: its own kept
// whole, or those kept apart under its key, its own and another writer's it
// stands in for (placeFor).
func (ledger *settlement) claimsAt(site WritingSite, p placement) []int {
	if p != placedApart {
		return ledger.bySite[site.Pointer]
	}
	return ledger.apartBy[site.Pointer]
}

// apartObject renders the keywords apart that site keeps as one object, each
// member spelled as whole, the entry as written, holds it, though another
// writer's alike reading stands in for it there (placeFor), else as claimed,
// in the order whole writes them.
func (ledger *settlement) apartObject(site WritingSite, apart []string, whole jsontext.Value) (jsontext.Value, error) {
	members := wholeMembers(whole)
	for _, i := range ledger.claimsAt(site, placedApart) {
		claim := ledger.claims[i]
		if _, held := members[claim.Keyword]; !held {
			members[claim.Keyword] = claim.Value
		}
	}
	buf := []byte{'{'}
	for n, keyword := range orderedBy(apart, whole) {
		name, err := jsontext.AppendQuote(nil, keyword)
		if err != nil {
			return nil, fmt.Errorf("render kept keyword %q: %w", keyword, err)
		}
		if n > 0 {
			buf = append(buf, ',')
		}
		buf = append(append(append(buf, name...), ':'), members[keyword]...)
	}
	return jsontext.Value(append(buf, '}')), nil
}
