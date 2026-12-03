package prettyview

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// sortedToolTips collects every tooltip-enabled button's text in o's tree, sorted, so a
// test can compare the whole chrome against an expected set instead of just "not empty".
func sortedToolTips(o fyne.CanvasObject) []string {
	var out []string
	for _, b := range findToolTipButtons(o) {
		out = append(out, b.ToolTip())
	}
	slices.Sort(out)
	return out
}

func sortedStrings(vals ...string) []string {
	out := append([]string(nil), vals...)
	slices.Sort(out)
	return out
}

// upperFirst mirrors fyne.io/fyne/v2/dialog's NewError: it upper-cases the first rune of
// an error dialog's text, so a test comparing against a dialog's rendered message has to
// apply the same transform the dialog does.
func upperFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

// labelTexts collects the Text of every *widget.Label laid out under o, for asserting a
// dialog overlay shows a given message without depending on where in the dialog's layout
// (content vs. title) that label sits.
func labelTexts(o fyne.CanvasObject) []string {
	var out []string
	for _, c := range test.LaidOutObjects(o) {
		if l, ok := c.(*widget.Label); ok {
			out = append(out, l.Text)
		}
	}
	return out
}

// checkChromeTexts asserts that toolbar, fold and wrap carry exactly the tooltips of s, that
// toolbar's and bar's search placeholders read s.SearchPlaceholder, and that bar's match
// counter (already showing a live search) reads wantCounter.
func checkChromeTexts(t *testing.T, label string, toolbar, fold, wrap, bar fyne.CanvasObject, s Strings, wantCounter string) {
	t.Helper()
	wantToolbar := sortedStrings(s.OpenFile, s.ExpandAll, s.CollapseAll, s.ToggleSoftWrap,
		s.CaseSensitive, s.RegularExpression, s.PreviousMatch, s.FindNext, s.Search)
	if got := sortedToolTips(toolbar); !slices.Equal(got, wantToolbar) {
		t.Errorf("%s: toolbar tooltips = %v, want %v", label, got, wantToolbar)
	}
	if got := findEntry(toolbar).PlaceHolder; got != s.SearchPlaceholder {
		t.Errorf("%s: toolbar placeholder = %q, want %q", label, got, s.SearchPlaceholder)
	}
	wantFold := sortedStrings(s.ExpandAll, s.CollapseAll)
	if got := sortedToolTips(fold); !slices.Equal(got, wantFold) {
		t.Errorf("%s: fold tooltips = %v, want %v", label, got, wantFold)
	}
	wantWrap := []string{s.ToggleSoftWrap}
	if got := sortedToolTips(wrap); !slices.Equal(got, wantWrap) {
		t.Errorf("%s: wrap tooltip = %v, want %v", label, got, wantWrap)
	}
	wantBar := sortedStrings(s.CaseSensitive, s.RegularExpression, s.PreviousMatch, s.FindNext, s.Search)
	if got := sortedToolTips(bar); !slices.Equal(got, wantBar) {
		t.Errorf("%s: search bar tooltips = %v, want %v", label, got, wantBar)
	}
	if got := findEntry(bar).PlaceHolder; got != s.SearchPlaceholder {
		t.Errorf("%s: search bar placeholder = %q, want %q", label, got, s.SearchPlaceholder)
	}
	if got := findText(bar).Text; got != wantCounter {
		t.Errorf("%s: search bar counter = %q, want %q", label, got, wantCounter)
	}
}

// TestChromeUsesLocalizer checks the whole sorted tooltip list and the search placeholder
// of every bundled control bound to a localizer set at construction time, both with the
// English default and with every field marked — not just "not empty" as
// TestControlsHaveToolTips does.
func TestChromeUsesLocalizer(t *testing.T) {
	test.NewApp()
	for _, s := range []Strings{DefaultStrings(), markedStrings(t, "pl:")} {
		pv := New(WithLocalizer(s))
		win := test.NewWindow(nil)

		toolbar := NewToolbar(pv, DefaultToolbarConfig(win)) // 9 tooltips: Open needs the window
		fold := NewFoldButtons(pv)
		wrap := NewWrapToggle(pv)
		bar := NewSearchBar(pv)

		wantToolbar := sortedStrings(s.OpenFile, s.ExpandAll, s.CollapseAll, s.ToggleSoftWrap,
			s.CaseSensitive, s.RegularExpression, s.PreviousMatch, s.FindNext, s.Search)
		if got := sortedToolTips(toolbar); !slices.Equal(got, wantToolbar) {
			t.Errorf("toolbar tooltips = %v, want %v", got, wantToolbar)
		}
		if got := findEntry(toolbar).PlaceHolder; got != s.SearchPlaceholder {
			t.Errorf("toolbar placeholder = %q, want %q", got, s.SearchPlaceholder)
		}

		wantFold := sortedStrings(s.ExpandAll, s.CollapseAll)
		if got := sortedToolTips(fold); !slices.Equal(got, wantFold) {
			t.Errorf("fold tooltips = %v, want %v", got, wantFold)
		}

		wantWrap := []string{s.ToggleSoftWrap}
		if got := sortedToolTips(wrap); !slices.Equal(got, wantWrap) {
			t.Errorf("wrap tooltip = %v, want %v", got, wantWrap)
		}

		wantBar := sortedStrings(s.CaseSensitive, s.RegularExpression, s.PreviousMatch, s.FindNext, s.Search)
		if got := sortedToolTips(bar); !slices.Equal(got, wantBar) {
			t.Errorf("search bar tooltips = %v, want %v", got, wantBar)
		}
		if got := findEntry(bar).PlaceHolder; got != s.SearchPlaceholder {
			t.Errorf("search bar placeholder = %q, want %q", got, s.SearchPlaceholder)
		}
		win.Close()
	}
}

// TestMatchCounterLocalized drives the search bar's counter through every case of its
// (now de-switched) update logic with a MatchCount that counts its own calls: an empty
// query must not call it at all, and every non-empty query — including no match — must
// call it with exactly what SearchStatus reports.
func TestMatchCounterLocalized(t *testing.T) {
	test.NewApp()
	type call struct {
		active, total int
		capped        bool
	}
	var calls []call
	s := DefaultStrings()
	s.MatchCount = func(active, total int, capped bool) string {
		calls = append(calls, call{active, total, capped})
		return "marked " + strconv.Itoa(active) + "/" + strconv.Itoa(total)
	}
	s.BadRegex = "marked bad regex"

	pv := New(WithLocalizer(s), WithSearchConfig(SearchConfig{MaxMatches: 2}))
	pv.SetData([]byte(`{"a":"x x x","b":"y"}`), FormatJSON)
	bar := NewSearchBar(pv)
	entry, count, regexBtn := findEntry(bar), findText(bar), findButtonByText(bar, ".*")
	if entry == nil || count == nil || regexBtn == nil {
		t.Fatal("search bar missing entry, counter or regex toggle")
	}

	// Empty query AFTER a real one: the entry's query differs from the applied one (a
	// query of only "y" was never submitted), so submitting "" takes Search's path (not
	// find-next's), and reaches update() with entry.Text == "" for real — the counter
	// stays empty and MatchCount is never called for it.
	entry.Text = "y"
	entry.OnSubmitted("y")
	wantY := call{1, 1, false}
	if len(calls) != 1 || calls[0] != wantY {
		t.Fatalf(`after "y": calls = %v, want [%v]`, calls, wantY)
	}

	entry.Text = ""
	entry.OnSubmitted("")
	if count.Text != "" {
		t.Errorf("empty query: counter = %q, want \"\"", count.Text)
	}
	if len(calls) != 1 {
		t.Fatalf("empty query: MatchCount called again (calls=%v), want still just [%v]", calls, wantY)
	}

	entry.Text = "x"
	entry.OnSubmitted("x")
	wantX := call{1, 2, true}
	if len(calls) != 2 || calls[1] != wantX {
		t.Fatalf(`after "x": calls = %v, want ..., %v`, calls, wantX)
	}

	entry.Text = "q"
	entry.OnSubmitted("q")
	wantQ := call{0, 0, false}
	if len(calls) != 3 || calls[2] != wantQ {
		t.Fatalf(`after "q" (no match): calls = %v, want ..., %v`, calls, wantQ)
	}

	// A bad regex shows BadRegex and does not call MatchCount again.
	regexBtn.OnTapped()
	before := len(calls)
	entry.Text = "("
	entry.OnSubmitted("(")
	if count.Text != s.BadRegex {
		t.Errorf("bad regex: counter = %q, want %q", count.Text, s.BadRegex)
	}
	if len(calls) != before {
		t.Errorf("bad regex: MatchCount called again (calls=%v)", calls)
	}
}

// TestChromeRefreshOnSetLocalizer builds all four bundled controls on one PrettyView, runs
// a search, then swaps the active localizer at runtime: every tooltip, both search
// placeholders (the toolbar's own bar and the standalone one) and the on-screen counter
// must show the new set's texts, a bad regex must switch too, and SetLocalizer(Strings{})
// must bring back English.
func TestChromeRefreshOnSetLocalizer(t *testing.T) {
	test.NewApp()
	pv := NewWithData([]byte(`{"a":"x","b":"x"}`), FormatJSON)
	win := test.NewWindow(nil)
	defer win.Close()

	toolbar := NewToolbar(pv, DefaultToolbarConfig(win))
	fold := NewFoldButtons(pv)
	wrap := NewWrapToggle(pv)
	bar := NewSearchBar(pv)
	entry, regexBtn := findEntry(bar), findButtonByText(bar, ".*")
	if entry == nil || regexBtn == nil {
		t.Fatal("search bar missing entry or regex toggle")
	}

	entry.Text = "x"
	entry.OnSubmitted("x")
	if _, total, _ := pv.SearchStatus(); total != 2 {
		t.Fatalf("search setup: total = %d, want 2", total)
	}

	pl := markedStrings(t, "pl:")
	pv.SetLocalizer(pl)
	checkChromeTexts(t, "after SetLocalizer(pl)", toolbar, fold, wrap, bar, pl, pl.MatchCount(1, 2, false))

	// A bad regex on screen switches too.
	regexBtn.OnTapped()
	entry.Text = "("
	entry.OnSubmitted("(")
	if got, want := findText(bar).Text, pl.BadRegex; got != want {
		t.Errorf("bad regex counter under pl = %q, want %q", got, want)
	}

	// Clear the error and re-establish a plain, matching search before the next check.
	regexBtn.OnTapped()
	entry.Text = "x"
	entry.OnSubmitted("x")
	if _, total, _ := pv.SearchStatus(); total != 2 {
		t.Fatalf("search after clearing the bad regex: total = %d, want 2", total)
	}

	pv.SetLocalizer(Strings{})
	english := DefaultStrings()
	checkChromeTexts(t, "after SetLocalizer(Strings{})", toolbar, fold, wrap, bar, english, english.MatchCount(1, 2, false))
}

// TestContextMenuLocalized checks the right-click menu's four labels on a JSON node, both
// with the default English set and after SetLocalizer, as TestContextMenuCopyKeyPath builds
// its fixture.
func TestContextMenuLocalized(t *testing.T) {
	src := `{"users":[{"name":"ada"},{"name":"bob"}]}`
	pv, win := renderInWindow(t, []byte(src), FormatJSON, 600, 400)
	defer win.Close()

	li := lineContaining(pv.doc, "bob")
	if li < 0 {
		t.Fatal("could not find the 'bob' line")
	}
	node := pv.doc.Lines[li].Owner

	checkMenuLabels := func(label string, s Strings) {
		t.Helper()
		want := []string{s.Copy, s.CopySubtree, s.CopyKeyPath, s.SelectAll}
		var got []string
		for _, it := range pv.contextMenu(node).Items {
			got = append(got, it.Label)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: menu labels = %v, want %v", label, got, want)
		}
	}

	checkMenuLabels("default", DefaultStrings())

	pl := markedStrings(t, "pl:", "Copy", "CopySubtree", "CopyKeyPath", "SelectAll")
	pv.SetLocalizer(pl)
	checkMenuLabels("after SetLocalizer(pl)", englishExcept(pl, "Copy", "CopySubtree", "CopyKeyPath", "SelectAll"))
}

// TestPickerErrorLocalized checks that an over-cap file surfaces the localized FileTooLarge
// error, upper-cased the same way fyne.io/fyne/v2/dialog's NewError upper-cases every error
// dialog's message, when the host set an explicit WithMaxInputBytes.
func TestPickerErrorLocalized(t *testing.T) {
	test.NewApp()
	s := markedStrings(t, "pl:", "FileTooLarge")
	pv := New(WithLocalizer(s), WithMaxInputBytes(8))
	win := test.NewWindow(pv)
	defer win.Close()

	rc := memReadCloser{Reader: strings.NewReader(`{"key":"way over the eight-byte cap"}`), uri: storage.NewFileURI("/big.json")}
	loadFromReader(pv, win, rc, nil)

	overlays := win.Canvas().Overlays().List()
	if len(overlays) == 0 {
		t.Fatal("expected an error dialog overlay")
	}
	want := upperFirst(s.FileTooLarge(8))
	found := false
	for _, o := range overlays {
		if slices.Contains(labelTexts(o), want) {
			found = true
		}
	}
	if !found {
		t.Errorf("no dialog label shows %q", want)
	}
}

// zeroReader is an endless io.Reader of zero bytes, so TestPickerDefaultCapErrorLocalized
// can exercise readCapped's bound (defaultOpenDialogCap) without building a large buffer
// of its own up front; io.LimitReader still stops it at cap+1 bytes.
type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

// TestPickerDefaultCapErrorLocalized is TestPickerErrorLocalized's sibling for the
// bundled picker's own default cap (no WithMaxInputBytes set), with a FileTooLargeDefault
// translation that contains a literal '%' — proving loadFromReader uses errors.New rather
// than fmt.Errorf(text), which would garble it (and which go vet already refuses for a
// non-constant format string).
func TestPickerDefaultCapErrorLocalized(t *testing.T) {
	test.NewApp()
	s := DefaultStrings()
	s.FileTooLargeDefault = func(limit int) string {
		return "limit " + strconv.Itoa(limit) + " bytes (100% translated)"
	}
	pv := New(WithLocalizer(s))
	win := test.NewWindow(pv)
	defer win.Close()

	rc := memReadCloser{Reader: zeroReader{}, uri: storage.NewFileURI("/huge.bin")}
	loadFromReader(pv, win, rc, nil)

	overlays := win.Canvas().Overlays().List()
	if len(overlays) == 0 {
		t.Fatal("expected an error dialog overlay")
	}
	want := upperFirst(s.FileTooLargeDefault(defaultOpenDialogCap))
	found := false
	for _, o := range overlays {
		if slices.Contains(labelTexts(o), want) {
			found = true
		}
	}
	if !found {
		t.Errorf("no dialog label shows %q", want)
	}
	if !strings.Contains(want, "%") {
		t.Fatal("test setup: want must contain a literal '%' to prove errors.New is used")
	}
}

// errorsNewSmokeTest guards against a future regression back to fmt.Errorf(dynamicText) by
// confirming errors.New round-trips a '%' without interpreting it (unlike fmt.Errorf, which
// treats its first argument as a format string).
func TestErrorsNewDoesNotInterpretPercent(t *testing.T) {
	msg := "100% done"
	if got := errors.New(msg).Error(); got != msg {
		t.Fatalf("errors.New(%q).Error() = %q, want it unchanged", msg, got)
	}
}
