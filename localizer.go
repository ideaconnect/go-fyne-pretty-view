package prettyview

import (
	"fmt"

	"github.com/ideaconnect/go-fyne-pretty-view/v2/internal/model"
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
// The set is stored, but the bundled controls and the fold summaries do not read it yet:
// they still show the built-in English texts.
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
