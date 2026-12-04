// Package prettyview provides a memory-efficient, virtualized Fyne widget for
// viewing structured data — JSON, JSONC, XML, HTML, and raw text — in the style
// of Bruno's response viewer: syntax highlighting, per-node expand/fold with
// collapse summaries, copy-subtree, true character-level free-text selection,
// and incremental search.
//
// The widget is built around a hard memory bound: only the rows currently
// visible in the viewport ever exist as live fyne.CanvasObjects. Everything
// else lives in a compact struct-of-arrays document model, and selection,
// search, and copy all operate on that model rather than on widgets. As a
// result a multi-megabyte document occupies a small, predictable number of
// canvas objects regardless of its size.
//
// # Threading
//
// PrettyView follows the standard Fyne widget threading model: it is NOT safe for
// concurrent use. Every method — including the data, fold, selection, and search
// mutators (SetData, SetText, Reparse, ExpandAll, CollapseAll, ExpandTo, Search,
// SearchNext/Prev, ClearSearch, SelectAll, ClearSelection, SetTheme, …) — must be
// called on the goroutine that runs the Fyne event loop (the "main"/Fyne
// goroutine), exactly like any other Fyne widget. To drive the widget from another
// goroutine (e.g. after a network fetch), marshal the call with fyne.Do:
//
//	go func() {
//	    data := fetch()
//	    fyne.Do(func() { pv.SetData(data, prettyview.FormatAuto) })
//	}()
//
// The widget intentionally holds no locks: all of its state (the document, the
// fold index, and the selection/search state) is owned by the Fyne goroutine, so
// single-threaded access is a precondition rather than something guarded at
// runtime. The only work that runs off that goroutine is its two debounce timers
// (time.AfterFunc): the keystroke-driven search scan, and — in edit mode only — the
// post-edit settle that refreshes live validity and fires OnChanged. Each marshals
// its result back via fyne.Do, drops superseded work via a generation counter, and is
// canceled on teardown via a shared flag, so neither touches widget state concurrently.
//
// # Stability
//
// The module is on the /v2 major and follows semantic versioning. The exported surface is
// frozen under semantic import versioning: additions ship as a minor, fixes as a patch, and
// any breaking change ships under a new major module path (.../v3), never as a minor bump.
// The frozen surface is pinned by TestExportedSurfaceGolden; see CHANGELOG.md for every
// change. Releases before v2.7.0 carried an -alpha suffix that marked pre-production
// maturity, not API churn.
package prettyview

import (
	"image/color"
	"sync/atomic"
	"time"

	"github.com/ideaconnect/go-fyne-pretty-view/v2/internal/geometry"
	"github.com/ideaconnect/go-fyne-pretty-view/v2/internal/parse"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"github.com/ideaconnect/go-fyne-pretty-view/v2/internal/model"
)

// PrettyView is the virtualized structured-data viewer widget.
//
// All state is unexported. Construct one with New or NewWithData and feed it
// content with SetData / SetText.
//
// PrettyView is not safe for concurrent use: call its methods on the Fyne
// goroutine (see the package doc's Threading section).
type PrettyView struct {
	widget.BaseWidget

	cfg config
	doc *model.Document

	// edit state (nil/zero unless the widget is an editor: WithEditable, or SetEditable(true)).
	// buf is the mutable source-of-truth; in edit mode the displayed doc is the colorized-raw
	// projection of buf, so display lines map 1:1 to buffer lines and the caret is a buffer
	// position.
	buf *model.TextBuffer

	// pool reuses the projection's arenas + buffer snapshot across keystroke reprojects so a
	// live edit allocates ~nothing instead of rebuilding the whole Document each time (#80).
	// Lazily created on the first reproject; nil for a read-only widget.
	pool *parse.EditPool
	// editIndentUnit is the indent unit (columns per guide level) detected from the edit
	// buffer on every reproject; the editable rows draw their indent guides at multiples of
	// it, since the projection keeps indentation as literal whitespace at depth 0.
	editIndentUnit int

	// live-format engine. The displayed doc is always the colorized-raw projection of buf,
	// so the caret is an exact buffer (line, col) — no separate structured display mode.
	// editDeb drives the debounced settle (live validity refresh + onChanged); an explicit
	// Reformat rewrites the buffer bytes to the pretty form (format_engine.go).
	editDeb   debouncer
	curFormat Format       // active content format (last SetData/Reparse); drives edit-mode coloring + validity
	onChanged func(string) // fired (debounced) after the edited text settles, and after Reformat

	// undo/redo history (#42): inverse byte-splice operations, capped by cfg.undoLimit.
	hist          editHistory
	coalesceBreak bool // set after nav/undo/redo/reformat so the next insert starts a fresh undo unit

	// live parse-status feedback (#45): the validity of the last structured reformat.
	parseStatus  ParseStatus
	onValidation func(ParseStatus)

	// view state, owned by the Fyne goroutine
	r          *prettyViewRenderer
	met        geometry.Metrics
	palette    []color.Color
	guideColor color.Color
	selColor   color.Color
	caretColor color.Color
	errorColor color.Color
	viewOffX   float32 // current horizontal scroll offset (content space)
	viewW      float32 // current viewport width

	// recomputeMetrics memo: the measured cell + palette only change with the text
	// size / theme variant / theme override, not on every data/fold/search refresh.
	metricsReady bool
	lastTextSize float32
	lastVariant  fyne.ThemeVariant

	// gutter-width memo (#77): the digit count only changes with the line count, so skip the
	// strconv.Itoa on a metrics pass when TotalLines is unchanged (line numbers on only).
	lastGutterLines int
	gutterDigits    int

	// selection state (4 positions + flags, all model-based)
	sel          selection
	focused      bool
	overTriangle bool
	shiftHeld    bool // tracked via KeyDown/KeyUp; Shift+arrows extend the keyboard selection

	// search state
	search            searchState
	searchDeb         debouncer   // debounce engine for keystroke-driven search (see debounce.go)
	destroyed         atomic.Bool // set on renderer teardown; guards the debounce callbacks
	matchColor        color.Color
	activeMatchColor  color.Color
	onSearchRequested func()         // invoked on Ctrl+F (e.g. to focus a search box)
	onSearchChanged   func()         // invoked after the match set / active match changes
	onDataChanged     func()         // invoked after SetData/Reparse swaps the document
	onWrapChanged     func(WrapMode) // invoked when SetWrap changes the long-line handling mode
	onEditModeChanged func(bool)     // invoked when SetEditable switches between viewer and editor

	// Internal control-sync hooks. The bundled controls (NewFormatSelect, NewSearchBar)
	// subscribe through these so they fire ALONGSIDE — never instead of — a host's own
	// SetOnDataChanged/SetOnSearchChanged/SetOnSearchRequested callback. That lets an app
	// use a built-in control and its own hook at the same time, instead of the control
	// silently clobbering the single public slot (#99). Append-only; unexported.
	onDataChangedHooks     []func()
	onSearchChangedHooks   []func()
	onSearchRequestedHooks []func()
	// onLocalizerChangedHooks run after SetLocalizer stores a new set, so the parts that
	// show its texts can refresh (see addOnLocalizerChangedHook). Append-only; unexported.
	onLocalizerChangedHooks []func()

	// hostShortcuts, set via SetHostShortcuts, lets a host window's own keyboard
	// shortcuts keep firing while this viewer holds keyboard focus. Fyne only
	// dispatches a shortcut to the canvas's registered handlers when the
	// focused widget does NOT itself implement fyne.Shortcutable — and
	// PrettyView does (see TypedShortcut in selection.go) — so a host's
	// Canvas.AddShortcut binding is otherwise silently skipped whenever this
	// viewer has focus. Keyed by the shortcut's ShortcutName() (e.g.
	// "CustomDesktop:Control+S"), same convention as fyne.ShortcutHandler.
	hostShortcuts map[string]func()

	// multi-click tracking for word/line selection
	lastClickAt  time.Time
	lastClickPos fyne.Position
	clickCount   int
	wordScratch  []rune // reused decode buffer for wordBounds (avoids per-drag alloc)

	// soft-wrap state (owned by the Fyne goroutine). wrapColsKey is the depth-0
	// column budget the model was last projected at; a resize reprojects only when
	// it changes. wrapCols is the reused per-depth budget table passed to the model.
	wrapColsKey int
	wrapCols    []int
}

// New constructs an empty PrettyView, applying zero or more Options.
func New(opts ...Option) *PrettyView {
	pv := &PrettyView{cfg: defaultConfig()}
	// Both debounce engines share the one teardown flag, so a Destroy drops every in-flight
	// timer callback (see debounce.go). pv is heap-allocated, so &pv.destroyed is stable.
	pv.searchDeb.destroyed = &pv.destroyed
	pv.editDeb.destroyed = &pv.destroyed
	pv.parseStatus = ParseStatus{OK: true, ErrorLine: -1} // an empty doc is valid
	for _, o := range opts {
		o(&pv.cfg)
	}
	pv.curFormat = pv.cfg.format // the construction default until the first SetData
	pv.doc = model.EmptyDocument()
	if pv.cfg.editable {
		// An editable widget always owns a buffer so the first keystroke has somewhere
		// to land, even before any SetData. NewTextBuffer copies, so it never aliases
		// the document's Src.
		pv.buf = model.NewTextBuffer(pv.doc.Src)
		pv.hist.limit = pv.cfg.undoLimit
	}
	// A language switch rewrites the collapsed fold summaries of a loaded viewer.
	pv.addOnLocalizerChangedHook(pv.relocalizeSummaries)
	pv.ExtendBaseWidget(pv)
	return pv
}

// SetData parses src under format (FormatAuto detects) and refreshes the view.
//
// Parsing is SYNCHRONOUS on the calling goroutine (the Fyne goroutine), and builds a
// compact model ≈5–7× the source size. That is fast for multi-megabyte input but is
// still O(source) work done before this call returns; to load a large document
// without a UI hitch, parse off-thread is not supported, so either keep inputs
// bounded (see WithMaxInputBytes) or accept a brief synchronous cost. Input longer
// than WithMaxInputBytes (if set) is truncated before parsing.
//
// The src slice is retained: the model holds zero-copy byte ranges into it, so
// callers must not mutate src after this call (copy it first if it may change).
func (pv *PrettyView) SetData(src []byte, format Format) {
	if max := pv.cfg.maxInputBytes; max > 0 && len(src) > max {
		src = src[:max] // tolerant parsers render a truncated document
	}
	pv.load(src, format)
}

// load is SetData without the WithMaxInputBytes cap: it parses src under format in the
// current mode and refreshes the view. SetEditable and Reparse reload through it, so a switch
// or a format change takes the same path as a host's SetData, and the reload keeps every byte
// of an editor's buffer (the cap bounds loaded input, not the user's edits; CODE_BIBLE rule 7).
func (pv *PrettyView) load(src []byte, format Format) {
	if format == FormatAuto {
		format = pv.cfg.format
	}
	pv.curFormat = format // honor an explicit SetData/Reparse format for edit-mode coloring + validity
	if pv.cfg.editable {
		// A programmatic load supersedes any in-flight settle from prior keystrokes: cancel
		// the timer and bump the generation so an already-queued fyne.Do recognizes itself
		// as stale and does not fire onChanged/validity against the freshly loaded buffer.
		pv.editDeb.supersede()
		// The undo/redo history references the buffer being replaced; replaying it against the
		// freshly seeded buffer would splice at stale offsets and corrupt the new content, so
		// drop it (#66). The next edit starts a fresh undo unit.
		pv.hist.reset()
		pv.coalesceBreak = true
		// Seed the edit buffer and display its colorized-raw projection: display lines map
		// 1:1 to buffer lines so the caret stays a trivial buffer position, with live syntax
		// colors. Prettifying is on demand (Reformat); see format_engine.go.
		pv.buf = model.NewTextBuffer(src)
		pv.reprojectRaw()
		pv.setParseStatus(pv.statusFor(nil, pv.buf.Bytes())) // initial validity for the gutter/status
	} else {
		pv.doc = parse.ParseWithColorizer(src, format, pv.cfg.collapseDepth, pv.cfg.tabWidth, pv.cfg.colorizer, pv.summaries())
		// Surface validity to read-only hosts too: a tolerant parse that recovered errors
		// (KindError markers) or a forced format that fell back to raw is otherwise visible
		// only as on-screen tint, unreachable by host code (#87). Mirrors the editable branch.
		pv.setParseStatus(statusOfDoc(pv.doc))
	}
	pv.ClearSearch()
	pv.ClearSelection() // a selection from the old document is meaningless against the new one
	pv.Refresh()
	// SetData is a programmatic load, not a user edit, so it does not arm a debounced settle
	// (validity is already set synchronously above); onChanged fires only for actual edits.
	pv.notifyDataChanged()
}

// SetText is shorthand for SetData([]byte(s), FormatAuto).
func (pv *PrettyView) SetText(s string) { pv.SetData([]byte(s), FormatAuto) }

// Reparse re-parses the current source under a different format (e.g. when a UI lets the
// user override auto-detection). On a widget that has never been loaded, Source() is empty,
// so this produces an empty document (the nil guard below is defensive — New seeds an empty
// document, so pv.doc is never nil after construction). In edit mode it re-reads the live
// edit buffer (via Source), not a stale model snapshot. The reload is not cut at
// WithMaxInputBytes: the cap bounds loaded input, not the user's edits, and an editor's
// buffer may have grown past it (CODE_BIBLE rule 7). A viewer's Source() was already capped
// by the SetData that loaded it.
func (pv *PrettyView) Reparse(format Format) {
	if pv.doc == nil {
		return
	}
	pv.load(pv.Source(), format)
}

// Source returns the raw bytes of the current content. For a read-only viewer this is
// the originally supplied input and the returned slice ALIASES the document's retained
// buffer (treat it as read-only, copy before mutating). For an editable widget it is the
// live edit buffer — the bytes the user has typed/pasted — returned as a fresh copy that
// is safe to keep. An explicit Reformat pretty-prints the buffer in place, so afterwards
// Source() returns the indented bytes. Returns nil before any content is loaded.
//
// Round-trip: SetData(pv.Source(), pv.Format()) reproduces an equivalent document, so an
// editable widget's edits can be re-loaded into a read-only viewer losslessly.
func (pv *PrettyView) Source() []byte {
	if pv.cfg.editable && pv.buf != nil {
		return pv.buf.Bytes() // live edited bytes; a fresh, owned copy
	}
	if pv.doc == nil {
		return nil
	}
	return pv.doc.Src
}

// Text returns the text of the document as currently displayed, as a string. In edit mode
// that is the buffer's text as projected — so it is the pretty, multi-line form once a
// Reformat has baked the indentation into the buffer, and the as-typed text otherwise. In
// read-only mode it is the viewer's pretty-printed (depth-indented) rendering. Folding does
// not truncate it. Note: control bytes render as a placeholder rune here; for the literal
// bytes (including controls) use Source.
//
// Cost: synchronous and O(document) — it walks every display line and allocates the whole
// string, so on a multi-MB document it briefly blocks the calling (Fyne) goroutine. Call it
// off a hot path, like SetData (whose parse is also O(size)).
func (pv *PrettyView) Text() string {
	if pv.doc == nil {
		return ""
	}
	// One pretty-line routine (model.AppendPrettyLine) backs Text, copy-subtree, and the
	// Reformat serializer, so the indent convention can't drift. Text indents by absolute
	// depth and terminates every line (including the last) with a newline.
	var buf []byte
	for li := 0; li < pv.doc.TotalLines(); li++ {
		buf = pv.doc.AppendPrettyLine(int32(li), int(pv.doc.Lines[li].Depth)*reformatIndentUnit, buf, nil)
		buf = append(buf, '\n')
	}
	return string(buf)
}

// Format reports the format actually used for the current document.
func (pv *PrettyView) Format() Format {
	if pv.doc == nil {
		return FormatRaw
	}
	return pv.doc.Format
}

// SetOnDataChanged registers a callback invoked whenever the document is
// replaced (SetData/SetText/Reparse). Use it to keep host controls (such as a
// format selector) in sync. Setting it replaces any previous callback. It is
// independent of the bundled controls' own sync (NewFormatSelect): both run, so
// you can use a built-in format selector and your own data-changed callback at once.
func (pv *PrettyView) SetOnDataChanged(fn func()) { pv.onDataChanged = fn }

// notifyDataChanged fires the bundled controls' internal sync hooks and then the host's
// public onDataChanged, so a built-in control never clobbers a host callback (#99).
func (pv *PrettyView) notifyDataChanged() {
	for _, h := range pv.onDataChangedHooks {
		h()
	}
	if pv.onDataChanged != nil {
		pv.onDataChanged()
	}
}

// addOnDataChangedHook subscribes an internal (bundled-control) data-changed listener,
// fired alongside the host's SetOnDataChanged. See notifyDataChanged (#99).
func (pv *PrettyView) addOnDataChangedHook(fn func()) {
	pv.onDataChangedHooks = append(pv.onDataChangedHooks, fn)
}

// addOnSearchRequestedHook subscribes an internal (bundled-control) Ctrl+F listener,
// fired alongside the host's SetOnSearchRequested. See notifySearchRequested (#99).
func (pv *PrettyView) addOnSearchRequestedHook(fn func()) {
	pv.onSearchRequestedHooks = append(pv.onSearchRequestedHooks, fn)
}

// addOnSearchChangedHook subscribes an internal (bundled-control) match-changed listener,
// fired alongside the host's SetOnSearchChanged. See notifySearch (#99).
func (pv *PrettyView) addOnSearchChangedHook(fn func()) {
	pv.onSearchChangedHooks = append(pv.onSearchChangedHooks, fn)
}

// SetOnSearchChanged registers a callback invoked whenever the search match set
// or active match changes. Use it to keep a host match counter in sync. Setting
// it replaces any previous callback. It is independent of the bundled search bar's
// own counter sync (NewSearchBar): both run, so you can use a built-in search bar and
// your own search-changed callback at once.
func (pv *PrettyView) SetOnSearchChanged(fn func()) { pv.onSearchChanged = fn }

// NewWithData constructs a PrettyView and immediately parses src under format.
func NewWithData(src []byte, format Format, opts ...Option) *PrettyView {
	pv := New(opts...)
	pv.SetData(src, format)
	return pv
}

// ExpandAll expands every node.
func (pv *PrettyView) ExpandAll() {
	if pv.doc != nil {
		pv.doc.ExpandAll()
		pv.Refresh()
	}
}

// CollapseAll collapses every node below the top level.
func (pv *PrettyView) CollapseAll() {
	if pv.doc != nil {
		pv.doc.CollapseAll()
		pv.Refresh()
	}
}

// CollapseToDepth collapses every container at nesting depth >= depth (top level is
// depth 0), leaving shallower containers as they are, and refreshes. ExpandToDepth
// expands every container at depth < depth. The two compose — e.g. ExpandToDepth(d)
// then CollapseToDepth(d) shows the tree exactly down to depth d. Call on the Fyne
// goroutine.
func (pv *PrettyView) CollapseToDepth(depth int) {
	if pv.doc != nil {
		pv.doc.CollapseToDepth(depth)
		pv.Refresh()
	}
}

// ExpandToDepth expands every container at nesting depth < depth (see CollapseToDepth).
func (pv *PrettyView) ExpandToDepth(depth int) {
	if pv.doc != nil {
		pv.doc.ExpandToDepth(depth)
		pv.Refresh()
	}
}

// SetDefaultCollapseDepth sets the auto-collapse depth applied on subsequent
// SetData calls (0 disables).
func (pv *PrettyView) SetDefaultCollapseDepth(depth int) {
	if depth < 0 {
		depth = 0
	}
	pv.cfg.collapseDepth = depth
}

// ExpandTo expands every collapsed ancestor of the node owning byte offset off and
// scrolls it into view, reporting whether such a node was found. Source byte offsets
// are populated for every structured format (JSON/JSONC/XML/HTML), so this resolves a
// node on each; an out-of-range offset returns false without scrolling. See
// ScrollToLine for a line-index alternative.
func (pv *PrettyView) ExpandTo(off int) bool {
	if pv.doc == nil {
		return false
	}
	node := pv.nodeAtByteOffset(off)
	if node == model.NoNode {
		return false
	}
	line := pv.doc.Nodes[node].HeadLine
	pv.doc.RevealLine(line)
	pv.refreshContent()
	pv.centerOnLine(line, 0)
	return true
}

// ScrollToLine reveals the given display line (expanding any collapsed ancestors) and
// scrolls it to the center of the viewport, reporting whether the index is in range.
// Unlike ExpandTo it takes a display-line index in [0, TotalLines), so it works for
// every format. Call it on the Fyne goroutine.
func (pv *PrettyView) ScrollToLine(line int) bool {
	if pv.doc == nil || line < 0 || line >= pv.doc.TotalLines() {
		return false
	}
	li := int32(line)
	pv.doc.RevealLine(li)
	pv.refreshContent()
	pv.centerOnLine(li, 0)
	return true
}

// ScrollOffset returns the current content-space scroll offset (the viewport's
// top-left). Pair it with SetScrollOffset to save and restore scroll position across
// a reload or a layout change. Reports the zero position before the widget is shown.
func (pv *PrettyView) ScrollOffset() fyne.Position {
	if pv.r == nil {
		return fyne.Position{}
	}
	return pv.r.scroll.Offset
}

// SetScrollOffset scrolls so p (content space) is the viewport's top-left, clamped to
// the valid range — e.g. to restore a previously saved ScrollOffset. No-op before the
// widget is shown. Call it on the Fyne goroutine.
func (pv *PrettyView) SetScrollOffset(p fyne.Position) {
	if pv.r == nil {
		return
	}
	pv.r.scrollToOffset(p)
}

// SetWrap switches long-line handling between WrapNone (horizontal scroll) and
// WrapWord (soft-wrap to the viewport width) and refreshes. Wrapping is purely
// presentational: the model, selection, search, and copy are unchanged — a wrapped
// line still copies as one logical line. Setting the current mode is a no-op.
func (pv *PrettyView) SetWrap(mode WrapMode) {
	if mode == pv.cfg.wrap {
		return
	}
	pv.cfg.wrap = mode
	pv.refreshContent() // reflow -> syncWrap reconciles the projection + scroll direction
	if pv.onWrapChanged != nil {
		pv.onWrapChanged(mode)
	}
}

// Wrap reports the current long-line handling mode.
func (pv *PrettyView) Wrap() WrapMode { return pv.cfg.wrap }

// SetOnWrapChanged registers a callback invoked whenever the long-line handling
// mode changes via SetWrap — including through the bundled NewWrapToggle toolbar
// control, which routes its flips through SetWrap. Use it to observe or persist
// the user's soft-wrap preference. Setting it replaces any previous callback;
// it never fires for the construction-time WithWrap option or for a redundant
// SetWrap of the already-current mode.
func (pv *PrettyView) SetOnWrapChanged(fn func(WrapMode)) { pv.onWrapChanged = fn }

// wrapColsTable rebuilds (into a reused buffer) the per-depth text-column budget for
// the current viewport width and metrics, which the model consumes to wrap lines.
func (pv *PrettyView) wrapColsTable() []int {
	n := int(pv.doc.MaxDepth) + 1
	if cap(pv.wrapCols) < n {
		pv.wrapCols = make([]int, n)
	} else {
		pv.wrapCols = pv.wrapCols[:n]
	}
	for d := 0; d < n; d++ {
		pv.wrapCols[d] = pv.met.ColsForDepth(uint8(d), pv.viewW)
	}
	return pv.wrapCols
}

// syncWrap reconciles the model's wrap projection with the configured mode and the
// current viewport width. It is cheap when already in sync (a single key compare);
// it reprojects (O(n)) only on the first enable, a mode change, or a resize that
// crosses a column boundary. Called from reflow once the viewport size is known.
func (pv *PrettyView) syncWrap() {
	if pv.r == nil || pv.doc == nil {
		return
	}
	wantWrap := pv.cfg.wrap == WrapWord && pv.viewW > 0
	if !wantWrap {
		if pv.doc.WrapActive() {
			pv.doc.SetWrapColumns(nil)
			pv.wrapColsKey = 0
			pv.r.scroll.Direction = container.ScrollBoth
			pv.r.scroll.Content.Resize(pv.contentSize())
		}
		return
	}
	key := pv.met.ColsForDepth(0, pv.viewW)
	if pv.doc.WrapActive() && key == pv.wrapColsKey {
		return // already projected at this width
	}
	pv.r.scroll.Direction = container.ScrollVerticalOnly
	pv.doc.SetWrapColumns(pv.wrapColsTable())
	pv.wrapColsKey = key
	pv.r.scroll.Content.Resize(pv.contentSize())
}

// SetTheme overrides any of the viewer's colors for a theme variant and refreshes. Nil
// fields keep their defaults; calls compose with earlier WithTheme/WithSyntaxColors/SetTheme
// overrides for that variant (an override is additive — a nil field keeps the PRIOR override,
// it does not revert to the default). To clear overrides and return a variant to the built-in
// defaults (which track the host Fyne theme), use ResetTheme.
func (pv *PrettyView) SetTheme(variant fyne.ThemeVariant, t Theme) {
	pv.cfg.setThemeOverride(variant, t)
	pv.metricsReady = false // override changed: force the palette to rebuild even if the variant didn't
	pv.Refresh()
}

// SetSyntaxColors overrides just the syntax token colors for a theme variant and
// refreshes (shorthand for SetTheme with only the token fields set). Like SetTheme it is
// additive; ResetTheme clears overrides back to the defaults.
func (pv *PrettyView) SetSyntaxColors(variant fyne.ThemeVariant, c SyntaxColors) {
	pv.cfg.setThemeOverride(variant, c.asTheme())
	pv.metricsReady = false // override changed: force the palette to rebuild
	pv.Refresh()
}

// ResetTheme removes every color override previously set for variant (via WithTheme,
// WithSyntaxColors, SetTheme, or SetSyntaxColors), reverting that variant to the built-in
// defaults and refreshing. Because the overrides are additive (a nil field keeps the prior
// override, never reverts), this is the only way to fully undo them. The restored structural
// defaults track the host Fyne theme, so a later app light/dark switch is followed again —
// unlike re-applying explicit default colors, which would pin them. No-op for a variant with
// no overrides. Call it on the Fyne goroutine.
func (pv *PrettyView) ResetTheme(variant fyne.ThemeVariant) {
	if pv.cfg.themeOverride != nil {
		delete(pv.cfg.themeOverride, variant)
	}
	pv.metricsReady = false // override cleared: force the palette to rebuild
	pv.Refresh()
}

// centerOnLine scrolls so that (line, col) is centered in the viewport. Under
// soft-wrap the target may be on a continuation sub-row, so the cell's exact
// content-space origin (via geometry.CellOrigin) drives the vertical centering and
// there is no horizontal scroll. The upper-bound guard keeps a stale line index
// (e.g. from a match recorded before a fold change) from indexing out of range.
func (pv *PrettyView) centerOnLine(line int32, col int) {
	if pv.r == nil || line < 0 || int(line) >= pv.doc.TotalLines() {
		return
	}
	vp := pv.r.scroll.Size()
	cs := pv.contentSize()
	cx, cy := geometry.CellOrigin(pv.doc, pv.met, line, col)
	y := clamp(cy-(vp.Height-pv.met.RowH)/2, 0, max(0, cs.Height-vp.Height))
	x := float32(0)
	if !pv.doc.WrapActive() {
		x = clamp(cx-vp.Width/2, 0, max(0, cs.Width-vp.Width))
	}
	pv.r.scrollToOffset(fyne.NewPos(x, y))
}
