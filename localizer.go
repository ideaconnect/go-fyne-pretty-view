package prettyview

import (
	"fmt"

	"fyne.io/fyne/v2"
	"github.com/ideaconnect/go-fyne-pretty-view/v2/internal/model"
	"github.com/ideaconnect/go-fyne-pretty-view/v2/internal/parse"
)

// Strings is the set of user-facing texts of the widget's chrome (toolbar and search-bar
// tooltips, the search placeholder and match counter, the context menu, the bundled file
// picker's errors) and of its collapsed-fold summaries. Each field is one message key of
// docs/I18N.md's chrome and summary tables; the keep-literal glyphs and format names are
// not part of it.
//
// It exists so that the host app owns the language. Fyne's lang package keeps its
// translation bundle and localizer in package globals, so a library that added its own
// translations there would change the host's catalog. Instead the host builds a Strings
// from whatever catalog it uses and passes it with WithLocalizer or SetLocalizer; without
// one the widget uses DefaultStrings (English).
//
// A zero field (an empty string, a nil func) falls back to its English default, so a host
// may translate only some keys. The func fields own their plural and number formatting:
// a host applies its own language's rules to the count.
//
// The fold summaries (ItemsSummary, ChildrenSummary) are written into the document when it
// is built: by SetData, and again by SetLocalizer on a viewer whose document has folds.
// Those two funcs run during that build, once per fold head, and must not panic: SetData
// recovers from a panic by showing the source as raw text, and reports no parse error;
// SetLocalizer leaves the document as it was, with the previous summaries.
//
// MatchCount, FileTooLarge and FileTooLargeDefault run on the Fyne goroutine whenever a
// control shows their text; they must not panic either, and nothing recovers from them.
type Strings struct {
	OpenFile       string // tooltip of the toolbar's open-file button
	ExpandAll      string // tooltip of the expand-all button
	CollapseAll    string // tooltip of the collapse-all button
	ToggleSoftWrap string // tooltip of the soft-wrap toggle

	SearchPlaceholder string // placeholder of the search entry
	BadRegex          string // match-counter text for an invalid regular expression
	CaseSensitive     string // tooltip of the case-sensitive toggle
	RegularExpression string // tooltip of the regular-expression toggle
	PreviousMatch     string // tooltip of the previous-match button
	FindNext          string // tooltip of the next-match button
	Search            string // tooltip of the search bar's magnifier icon

	Copy        string // context-menu item: copy the selection
	CopySubtree string // context-menu item: copy the clicked node's subtree
	CopyKeyPath string // context-menu item: copy the clicked node's key path
	SelectAll   string // context-menu item: select the whole document

	// FileTooLarge is the bundled file picker's error for a file larger than the
	// WithMaxInputBytes limit, which it receives in bytes.
	FileTooLarge func(limit int) string
	// FileTooLargeDefault is the bundled file picker's error for a file larger than its
	// own default limit (no WithMaxInputBytes set), which it receives in bytes.
	FileTooLargeDefault func(limit int) string

	// MatchCount is the search bar's counter for a non-empty query: the 1-based active
	// match (0 when none is active), the number of matches, and whether the scan stopped
	// at the match cap (so the real total may be higher). With no match both numbers are
	// zero.
	MatchCount func(active, total int, capped bool) string

	// ItemsSummary is the collapsed-fold summary of a JSON/JSONC object or array with n
	// children, e.g. "6 items".
	ItemsSummary func(n int) string
	// ChildrenSummary is the collapsed-fold summary of an XML/HTML element with n child
	// nodes, e.g. "6 children".
	ChildrenSummary func(n int) string
}

// DefaultStrings returns the widget's built-in English texts, the ones it uses when no
// localizer is set. Each call returns a new value, so a host may copy it and change some
// fields; a field it leaves as it is keeps the English text.
func DefaultStrings() Strings {
	return Strings{
		OpenFile:       "Open file…",
		ExpandAll:      "Expand all",
		CollapseAll:    "Collapse all",
		ToggleSoftWrap: "Toggle soft-wrap",

		SearchPlaceholder: "search…",
		BadRegex:          "bad regex",
		CaseSensitive:     "Case-sensitive",
		RegularExpression: "Regular expression",
		PreviousMatch:     "Previous match",
		FindNext:          "Find next",
		Search:            "Search",

		Copy:        "Copy",
		CopySubtree: "Copy subtree",
		CopyKeyPath: "Copy key path",
		SelectAll:   "Select all",

		FileTooLarge:        defaultFileTooLarge,
		FileTooLargeDefault: defaultFileTooLargeDefault,
		MatchCount:          defaultMatchCount,

		// The fold summaries delegate to the model, so the English plural rule has
		// one home and the summary rows the model builds stay as they are.
		ItemsSummary:    model.ItemsSummary,
		ChildrenSummary: model.ChildrenSummary,
	}
}

func defaultFileTooLarge(limit int) string {
	return fmt.Sprintf("file exceeds the %d-byte limit set via WithMaxInputBytes", limit)
}

func defaultFileTooLargeDefault(limit int) string {
	return fmt.Sprintf("file exceeds the bundled picker's default %d-byte limit; set WithMaxInputBytes to change it", limit)
}

func defaultMatchCount(active, total int, capped bool) string {
	switch {
	case total == 0:
		return "0/0"
	case capped:
		return fmt.Sprintf("%d/%d+", active, total)
	default:
		return fmt.Sprintf("%d/%d", active, total)
	}
}

// resolve returns s with every zero field replaced by its English default, so readers of
// the active set never see an empty string or a nil func.
func (s Strings) resolve() Strings {
	d := DefaultStrings()
	str := func(v *string, def string) {
		if *v == "" {
			*v = def
		}
	}
	str(&s.OpenFile, d.OpenFile)
	str(&s.ExpandAll, d.ExpandAll)
	str(&s.CollapseAll, d.CollapseAll)
	str(&s.ToggleSoftWrap, d.ToggleSoftWrap)
	str(&s.SearchPlaceholder, d.SearchPlaceholder)
	str(&s.BadRegex, d.BadRegex)
	str(&s.CaseSensitive, d.CaseSensitive)
	str(&s.RegularExpression, d.RegularExpression)
	str(&s.PreviousMatch, d.PreviousMatch)
	str(&s.FindNext, d.FindNext)
	str(&s.Search, d.Search)
	str(&s.Copy, d.Copy)
	str(&s.CopySubtree, d.CopySubtree)
	str(&s.CopyKeyPath, d.CopyKeyPath)
	str(&s.SelectAll, d.SelectAll)
	if s.FileTooLarge == nil {
		s.FileTooLarge = d.FileTooLarge
	}
	if s.FileTooLargeDefault == nil {
		s.FileTooLargeDefault = d.FileTooLargeDefault
	}
	if s.MatchCount == nil {
		s.MatchCount = d.MatchCount
	}
	if s.ItemsSummary == nil {
		s.ItemsSummary = d.ItemsSummary
	}
	if s.ChildrenSummary == nil {
		s.ChildrenSummary = d.ChildrenSummary
	}
	return s
}

// WithLocalizer sets the texts the widget's chrome and fold summaries use (see Strings).
// It replaces the active set rather than merging with an earlier one: a field s leaves
// zero shows the English default. Without it the widget uses DefaultStrings.
func WithLocalizer(s Strings) Option {
	return func(c *config) { c.strings = s.resolve() }
}

// SetLocalizer replaces the texts the widget's chrome and fold summaries use (see
// Strings), e.g. when the host app switches language. Like WithLocalizer it replaces the
// whole set: a field s leaves zero shows the English default, never the previous
// localizer's text, and SetLocalizer(Strings{}) returns to English. Call it on the Fyne
// goroutine.
//
// Every control that `NewToolbar`, `NewFoldButtons`, `NewWrapToggle` or `NewSearchBar`
// builds refreshes: tooltips, the search placeholder and the match counter. A
// file-picker error dialog already on screen, and an open context menu, keep the text
// they were shown with; only the next open or right-click reads the new set.
//
// The fold summaries are part of the built document, so on a read-only viewer whose
// document has folds the call builds the document again from its source with the new
// summaries: one parse of the source per call, the cost of a SetData. It is a language
// switch, not a new document: every fold keeps its state, the selection, the search and
// the line at the top of the view are kept, and the SetOnDataChanged callback does not
// fire. An editable widget, raw text and a document without folds show no summary, so the
// call rebuilds nothing there: the buffer, the caret and the undo history stay as they are.
func (pv *PrettyView) SetLocalizer(s Strings) {
	pv.cfg.strings = s.resolve()
	for _, h := range pv.onLocalizerChangedHooks {
		h()
	}
}

// activeStrings returns the resolved set the widget's texts come from: no field is zero.
func (pv *PrettyView) activeStrings() Strings { return pv.cfg.strings }

// addOnLocalizerChangedHook subscribes an internal listener that SetLocalizer runs after
// storing the new set, so the parts that show its texts can refresh themselves (built like
// addOnDataChangedHook).
func (pv *PrettyView) addOnLocalizerChangedHook(fn func()) {
	pv.onLocalizerChangedHooks = append(pv.onLocalizerChangedHooks, fn)
}

// summaries returns the active set's fold-summary funcs, for a structured build.
func (pv *PrettyView) summaries() model.Summaries {
	s := pv.activeStrings()
	return model.Summaries{Items: s.ItemsSummary, Children: s.ChildrenSummary}
}

// relocalizeSummaries is the SetLocalizer hook that rewrites the collapsed fold summaries
// of a read-only document with folds (see SetLocalizer). The summaries live in the arenas,
// which stay immutable after the build (DECISION V2-1 in docs/DESIGN.md), so it builds a
// fresh document from the same source, in the format and with the options SetData used,
// and carries the fold state over node by node. The selection and the search stay as they
// are: both are line and column positions, line indices do not change for the same source,
// and the search scans the expanded lines, which hold no summary. A selection column past
// the end of a shorter summary is clamped where it is read (snap, selectedText). The parse
// status stays too (same source), and no data-changed hook runs.
func (pv *PrettyView) relocalizeSummaries() {
	old := pv.doc
	// An editable widget shows its buffer through a projection of leaves only; the explicit
	// check keeps a structured build from ever replacing that projection.
	if pv.cfg.editable || !hasFoldHead(old) {
		return
	}
	top, shown := pv.viewTop()
	nd := parse.ParseWithColorizer(old.Src, old.Format, pv.cfg.collapseDepth, pv.cfg.tabWidth, pv.cfg.colorizer, pv.summaries())
	// The same source in the same format builds the same nodes and lines, so the copy
	// refuses only when the build fell back to raw text: a summary func panicked. The
	// selection and the search hold the old document's lines, so keep that document.
	if !nd.CopyFoldState(old) {
		return
	}
	pv.doc = nd
	pv.Refresh()
	if shown {
		pv.restoreViewTop(top)
	}
}

// hasFoldHead reports whether d has a foldable node, i.e. a collapsed summary to show.
func hasFoldHead(d *model.Document) bool {
	for i := range d.Lines {
		if d.Lines[i].Fold != model.NoNode {
			return true
		}
	}
	return false
}

// topOfView is the position at the top of the viewport: a display line, the visual sub-row
// of that line (soft-wrap), how far into that row the view starts, and the horizontal
// offset.
type topOfView struct {
	line, sub int32
	dy, x     float32
}

// viewTop records the position at the top of the viewport. It reports false before the
// widget is shown.
func (pv *PrettyView) viewTop() (topOfView, bool) {
	if pv.r == nil || pv.met.RowH <= 0 {
		return topOfView{}, false
	}
	off := pv.r.scroll.Offset
	row := int32(off.Y / pv.met.RowH)
	line, sub := pv.doc.LineAndSubRowAtRow(row)
	return topOfView{line: line, sub: sub, dy: off.Y - float32(row)*pv.met.RowH, x: off.X}, true
}

// restoreViewTop scrolls t's position back to the top of the viewport after a rebuild that
// may have changed how many visual rows the lines above it take: under soft-wrap a longer
// summary can wrap a collapsed head onto one more row, and a shorter one can leave the line
// fewer sub-rows than t.sub. container.Scroll.ScrollToOffset clamps the offset to the
// content.
func (pv *PrettyView) restoreViewTop(t topOfView) {
	sub := min(t.sub, pv.doc.RowsOfLine(t.line)-1)
	pv.r.scrollToOffset(fyne.NewPos(t.x, float32(pv.doc.RowOfLine(t.line)+sub)*pv.met.RowH+t.dy))
}
