package prettyview

import (
	"bytes"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/ideaconnect/go-fyne-pretty-view/v2/internal/model"
)

// These tests pin the host-only runtime flip (#54, DECISION V2-3 in docs/DESIGN.md §12.3):
// SetEditable switches one widget between viewer and editor through the SetData path, keeps
// the edits on the way out, clears history/selection/search/folds on every switch, and fires
// SetOnEditModeChanged last.
//
// This file sorts after memory_test.go on purpose. TestHeapCeilingScrollingBigJSON reads the
// whole process heap, which under -race -coverpkg sits about 1 MB below its 600 MB ceiling
// (#148), and TestNoChromeToggleAfterSetEditable measures text that grows Fyne's global font
// cache by several MB. Run before it, it tips that guard although nothing leaked. The order
// matters until #150 (a heap delta in place of the absolute ceiling) is merged.

// flipJSON is minified on purpose: the viewer pretty-prints it over many lines, while the
// editor shows the buffer as typed on one line, so a viewer position is out of range in the
// editor's projection and the reverse.
const flipJSON = `{"name":"pv","tags":["a","b"],"n":{"x":1}}`

// renderViewer shows a read-only widget loaded with src in a test window.
func renderViewer(t *testing.T, src []byte, format Format, opts ...Option) (*PrettyView, fyne.Window) {
	t.Helper()
	test.NewApp()
	pv := New(opts...)
	pv.SetData(src, format)
	win := test.NewWindow(pv)
	win.Resize(fyne.NewSize(500, 300))
	pv.Refresh()
	if pv.r == nil {
		t.Fatal("renderer was not created")
	}
	return pv, win
}

// TestSetEditableEntersAndSnapshots: entering edit mode copies the viewer's bytes into a
// fresh buffer (never an alias of the host's slice), behaves like an editor built
// WithEditable, and fires the data-changed callback and then the edit-mode callback.
func TestSetEditableEntersAndSnapshots(t *testing.T) {
	src := []byte(flipJSON)
	pv, win := renderViewer(t, src, FormatAuto)
	defer win.Close()

	var events []string
	pv.SetOnDataChanged(func() { events = append(events, "data") })
	pv.SetOnEditModeChanged(func(editable bool) {
		events = append(events, fmt.Sprintf("mode:%v", editable))
		if !pv.Editable() || pv.buf == nil {
			t.Error("the edit-mode callback ran before the widget became an editor")
		}
	})

	pv.SetEditable(true)

	if !pv.Editable() || !pv.AcceptsTab() {
		t.Fatalf("after SetEditable(true): Editable=%v AcceptsTab=%v, want both true", pv.Editable(), pv.AcceptsTab())
	}
	if want := []string{"data", "mode:true"}; strings.Join(events, ",") != strings.Join(want, ",") {
		t.Errorf("callbacks = %v, want %v (data changed first, the edit-mode hook last)", events, want)
	}
	if pv.buf == nil || !bytes.Equal(pv.buf.Bytes(), []byte(flipJSON)) {
		t.Fatalf("edit buffer not seeded from the viewer's bytes: %v", pv.buf)
	}
	// The buffer owns its bytes: the host's slice (which the viewer retained) changing
	// afterwards must not bleed into the editor.
	src[1] = 'X'
	if got := string(pv.Source()); got != flipJSON {
		t.Errorf("edit buffer aliases the viewer's bytes: Source() = %q", got)
	}
	// The editor shows the colorized-raw projection of the buffer (one line, as typed), not
	// the viewer's pretty-printed lines.
	if n := pv.doc.TotalLines(); n != 1 {
		t.Errorf("editor projection has %d lines, want 1 (the buffer as typed)", n)
	}
	if pv.hist.limit != pv.cfg.undoLimit {
		t.Errorf("undo limit = %d, want the configured %d", pv.hist.limit, pv.cfg.undoLimit)
	}

	// It edits like a constructed editor: the caret is at the start of the buffer.
	pv.TypedRune('[')
	if got := string(pv.Source()); got != "["+flipJSON {
		t.Errorf("first typed rune: Source() = %q, want it at offset 0", got)
	}
}

// TestSetEditableExitPolicy: leaving edit mode keeps the edits (the viewer shows the buffer's
// bytes, CODE_BIBLE rule 7), drops the buffer and the history, and a host that wants to
// discard the edits reloads its own copy.
func TestSetEditableExitPolicy(t *testing.T) {
	pv, win := renderEditable(t, nil, 500, 300)
	defer win.Close()
	pv.SetData([]byte(flipJSON), FormatAuto)

	var modes []bool
	pv.SetOnEditModeChanged(func(editable bool) { modes = append(modes, editable) })

	pv.SetCaret(0, len(flipJSON)-1) // before the closing brace
	typeStr(pv, `,"added":true`)
	edited := `{"name":"pv","tags":["a","b"],"n":{"x":1},"added":true}`
	if got := string(pv.Source()); got != edited {
		t.Fatalf("setup: Source() = %q, want %q", got, edited)
	}

	pv.SetEditable(false)

	if pv.Editable() || pv.AcceptsTab() {
		t.Fatal("still an editor after SetEditable(false)")
	}
	if len(modes) != 1 || modes[0] {
		t.Errorf("edit-mode callback calls = %v, want exactly [false]", modes)
	}
	if got := string(pv.Source()); got != edited {
		t.Errorf("leaving edit mode lost the edits: Source() = %q, want %q", got, edited)
	}
	if pv.buf != nil || pv.pool != nil || len(pv.hist.undo) != 0 {
		t.Errorf("a viewer must hold no edit state: buf=%v pool=%v undo=%d", pv.buf != nil, pv.pool != nil, len(pv.hist.undo))
	}
	// The viewer parses the kept bytes structurally again: pretty lines and folds.
	if pv.Format() != FormatJSON || pv.doc.TotalLines() < 5 || pv.doc.Lines[0].Fold == model.NoNode {
		t.Errorf("viewer after leaving: format %v, %d lines, top fold %v; want a structured JSON view",
			pv.Format(), pv.doc.TotalLines(), pv.doc.Lines[0].Fold)
	}
	if !strings.Contains(pv.Text(), `"added": true`) {
		t.Errorf("viewer text does not show the edit:\n%s", pv.Text())
	}
	// Editing calls are viewer no-ops again.
	pv.TypedRune('z')
	pv.Undo()
	pv.Cut()
	if got := string(pv.Source()); got != edited {
		t.Errorf("a viewer accepted an edit after leaving: Source() = %q", got)
	}

	// Discard is the host's call: reload its own copy.
	pv.SetData([]byte(flipJSON), FormatAuto)
	if got := string(pv.Source()); got != flipJSON {
		t.Errorf("SetData after leaving: Source() = %q, want the host's copy", got)
	}
}

// TestSetEditableExitKeepsBytesPastInputCap: WithMaxInputBytes caps loaded input, not the
// user's edits, so leaving edit mode keeps a buffer that grew past it byte for byte.
func TestSetEditableExitKeepsBytesPastInputCap(t *testing.T) {
	test.NewApp()
	pv := New(WithEditable(), WithMaxInputBytes(8), WithInputConfig(InputConfig{AutoFormat: AutoFormatOff}))
	win := test.NewWindow(pv)
	defer win.Close()
	pv.SetData([]byte(`{"a":1}`), FormatAuto)
	typeStr(pv, "abcdef") // the buffer may grow past the input cap (MaxEditBytes is off)
	want := "abcdef" + `{"a":1}`
	if got := string(pv.Source()); got != want {
		t.Fatalf("setup: Source() = %q, want %q", got, want)
	}

	pv.SetEditable(false)

	if got := string(pv.Source()); got != want {
		t.Errorf("leaving edit mode truncated the edits to the input cap: Source() = %q, want %q", got, want)
	}
}

// TestReparseKeepsEditorBytesPastInputCap: Reparse re-reads what is already loaded, so in an
// editor it keeps a buffer that grew past WithMaxInputBytes, whether the host calls it or the
// user picks a format in the bundled NewFormatSelect (the same rule as leaving edit mode).
func TestReparseKeepsEditorBytesPastInputCap(t *testing.T) {
	for _, tc := range []struct {
		name    string
		reparse func(t *testing.T, pv *PrettyView)
	}{
		{"Reparse(FormatRaw)", func(_ *testing.T, pv *PrettyView) { pv.Reparse(FormatRaw) }},
		{"format selector", func(t *testing.T, pv *PrettyView) {
			sel, ok := NewFormatSelect(pv).(*widget.Select)
			if !ok {
				t.Fatal("NewFormatSelect did not return a *widget.Select")
			}
			sel.SetSelected("jsonc")
			if pv.curFormat != FormatJSONC {
				t.Fatalf("the selector did not reparse: format %v, want %v", pv.curFormat, FormatJSONC)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			test.NewApp()
			pv := New(WithEditable(), WithMaxInputBytes(8), WithInputConfig(InputConfig{AutoFormat: AutoFormatOff}))
			win := test.NewWindow(pv)
			defer win.Close()
			pv.SetData([]byte(`{"a":1}`), FormatAuto)
			typeStr(pv, "abcdef")
			want := "abcdef" + `{"a":1}`
			if got := string(pv.Source()); got != want {
				t.Fatalf("setup: Source() = %q, want %q", got, want)
			}

			tc.reparse(t, pv)

			if got := string(pv.Source()); got != want {
				t.Errorf("Reparse truncated the editor's buffer to the input cap: Source() = %q, want %q", got, want)
			}
		})
	}
}

// TestSetEditableCaretCoherentAcrossFlip: neither the caret nor the selection is carried
// across; each switch leaves the caret at the start, valid in the new model, and the caret
// bar is drawn only while the widget is an editor.
func TestSetEditableCaretCoherentAcrossFlip(t *testing.T) {
	pv, win := renderViewer(t, []byte(flipJSON), FormatAuto)
	defer win.Close()
	pv.FocusGained()

	// A viewer position far below the editor's single line, plus a selection.
	if !pv.SetCaret(5, 2) {
		t.Fatalf("setup: SetCaret(5, 2) refused on a %d-line viewer", pv.doc.TotalLines())
	}
	pv.SelectAll()
	if pv.SelectedText() == "" {
		t.Fatal("setup: SelectAll selected nothing")
	}

	pv.SetEditable(true)
	if l, c := pv.Caret(); l != 0 || c != 0 {
		t.Errorf("caret after entering = (%d, %d), want (0, 0)", l, c)
	}
	if pv.sel.active || pv.SelectedText() != "" {
		t.Errorf("the viewer's selection was carried into the editor: %q", pv.SelectedText())
	}
	pv.TypedRune('[')
	if got := string(pv.Source()); got != "["+flipJSON {
		t.Errorf("typed rune landed elsewhere: Source() = %q", got)
	}
	if l, c := pv.Caret(); l != 0 || c != 1 {
		t.Errorf("caret after one rune = (%d, %d), want (0, 1)", l, c)
	}
	if len(pv.r.caretLayer.Objects) != 1 {
		t.Errorf("a focused editor with a placed caret draws %d caret objects, want 1", len(pv.r.caretLayer.Objects))
	}
	// An editor position the viewer does not have (column past any viewer line), selected.
	end := len(flipJSON) + 1
	if !pv.SetCaret(0, end) {
		t.Fatal("SetCaret at the end of the buffer refused")
	}
	pv.KeyDown(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	pv.TypedKey(&fyne.KeyEvent{Name: fyne.KeyLeft})
	pv.KeyUp(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	if pv.SelectedText() != "}" {
		t.Fatalf("setup: Shift+Left selected %q, want %q", pv.SelectedText(), "}")
	}

	pv.SetEditable(false)
	if l, c := pv.Caret(); l != 0 || c != 0 {
		t.Errorf("caret after leaving = (%d, %d), want (0, 0)", l, c)
	}
	if pv.sel.active || pv.SelectedText() != "" {
		t.Errorf("the editor's selection was carried into the viewer: %q", pv.SelectedText())
	}
	if len(pv.r.caretLayer.Objects) != 0 {
		t.Errorf("a viewer draws %d caret objects, want none", len(pv.r.caretLayer.Objects))
	}
	// The viewer's own positions work again: a caret on a pretty line and a keyboard
	// selection from it.
	if !pv.SetCaret(5, 2) {
		t.Fatalf("SetCaret(5, 2) refused on the %d-line viewer after leaving", pv.doc.TotalLines())
	}
	pv.KeyDown(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	pv.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	pv.KeyUp(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	if pv.SelectedText() == "" {
		t.Error("Shift+Down from a viewer caret selected nothing after leaving")
	}
}

// TestSetEditableCancelsPendingSettle is the order trap of #54: a debounced settle armed by
// typing must not run after the switch to a viewer (it would read a buffer that is gone).
// The control run first proves the same setup does fire when nothing switches.
func TestSetEditableCancelsPendingSettle(t *testing.T) {
	pv, win := newEditPV(t, InputConfig{AutoFormat: AutoFormatOff, DebounceFor: 30 * time.Millisecond})
	defer win.Close()

	settled := make(chan string, 4)
	var fired atomic.Int32
	pv.SetOnChanged(func(s string) {
		fired.Add(1)
		settled <- s // onChanged is the settle's last step: the receive synchronizes with it
	})

	typeStr(pv, "ab")
	select {
	case s := <-settled:
		if s != "ab" {
			t.Fatalf("control settle delivered %q, want %q", s, "ab")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("control: the debounced settle never fired")
	}

	typeStr(pv, "c") // arms a new 30 ms settle
	pv.SetEditable(false)
	time.Sleep(150 * time.Millisecond)
	if n := fired.Load(); n != 1 {
		t.Errorf("onChanged fired %d times, want 1 (the control): the pending settle ran after the switch", n)
	}
	if pv.Editable() {
		t.Fatal("still an editor after SetEditable(false)")
	}
	if got := string(pv.Source()); got != "abc" {
		t.Errorf("Source() after leaving = %q, want the final text %q", got, "abc")
	}
}

// TestSetEditableSameModeIsNoOp: setting the current mode fires nothing and keeps the
// undo history and the document.
func TestSetEditableSameModeIsNoOp(t *testing.T) {
	pv, win := renderEditable(t, []byte("abc"), 400, 300)
	defer win.Close()
	var calls, data int
	pv.SetOnEditModeChanged(func(bool) { calls++ })
	pv.SetOnDataChanged(func() { data++ })
	pv.TypedRune('x')
	data = 0
	doc := pv.doc

	pv.SetEditable(true)
	if calls != 0 || data != 0 || pv.doc != doc {
		t.Errorf("SetEditable(true) on an editor: hook %d, data-changed %d, doc replaced %v; want a no-op",
			calls, data, pv.doc != doc)
	}
	pv.Undo()
	if got := string(pv.Source()); got != "abc" {
		t.Errorf("undo after a no-op SetEditable: Source() = %q, want %q (history kept)", got, "abc")
	}

	vw, win2 := renderViewer(t, []byte(flipJSON), FormatAuto)
	defer win2.Close()
	calls, data = 0, 0
	vw.SetOnEditModeChanged(func(bool) { calls++ })
	vw.SetOnDataChanged(func() { data++ })
	vdoc := vw.doc
	vw.SetEditable(false)
	if calls != 0 || data != 0 || vw.doc != vdoc {
		t.Errorf("SetEditable(false) on a viewer: hook %d, data-changed %d, doc replaced %v; want a no-op",
			calls, data, vw.doc != vdoc)
	}
}

// TestSetEditableOnFreshWidgets: a widget that never had SetData, and one loaded with empty
// input, both switch either way: New seeds an empty document.
func TestSetEditableOnFreshWidgets(t *testing.T) {
	test.NewApp()
	cases := []struct {
		name   string
		build  func() *PrettyView
		render bool
	}{
		{"viewer never loaded, headless", func() *PrettyView { return New() }, false},
		{"viewer never loaded, shown", func() *PrettyView { return New() }, true},
		{"editor never loaded, shown", func() *PrettyView { return New(WithEditable()) }, true},
		{"viewer loaded empty, shown", func() *PrettyView { return NewWithData(nil, FormatAuto) }, true},
		{"editor loaded empty, shown", func() *PrettyView { return NewWithData([]byte{}, FormatAuto, WithEditable()) }, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pv := tc.build()
			if tc.render {
				win := test.NewWindow(pv)
				defer win.Close()
			}
			start := pv.Editable()
			for i := 0; i < 2; i++ {
				pv.SetEditable(!pv.Editable())
				// An empty editor projects one empty line ("\n"), an empty viewer none ("").
				if len(pv.Source()) != 0 || strings.TrimSpace(pv.Text()) != "" || pv.doc.TotalLines() > 1 {
					t.Fatalf("switch %d: Source() = %q, Text() = %q, %d lines; want empty",
						i+1, pv.Source(), pv.Text(), pv.doc.TotalLines())
				}
				if !pv.ParseStatus().OK {
					t.Errorf("switch %d: an empty document reports %+v", i+1, pv.ParseStatus())
				}
			}
			if pv.Editable() != start {
				t.Fatal("two switches did not return to the start mode")
			}
			// Typing works once it is an editor, and the text survives the way back.
			if !pv.Editable() {
				pv.SetEditable(true)
			}
			pv.TypedRune('a')
			pv.SetEditable(false)
			if got := string(pv.Source()); got != "a" {
				t.Errorf("Source() after typing and leaving = %q, want %q", got, "a")
			}
		})
	}
}

// TestSetEditableHistory: every switch clears the undo history, and an editor entered at
// runtime honors WithUndoLimit like one built WithEditable.
func TestSetEditableHistory(t *testing.T) {
	pv, win := renderViewer(t, []byte("abc"), FormatRaw, WithUndoLimit(3))
	defer win.Close()

	pv.SetEditable(true)
	for i := 0; i < 5; i++ {
		pv.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // a newline never coalesces: 5 units
	}
	for i := 0; i < 5; i++ {
		pv.Undo()
	}
	if got := string(pv.Source()); got != "\n\nabc" {
		t.Errorf("5 undos with WithUndoLimit(3): Source() = %q, want %q (only 3 kept)", got, "\n\nabc")
	}

	pv.SetData([]byte("abc"), FormatRaw)
	typeStr(pv, "xy")
	pv.SetEditable(false)
	pv.SetEditable(true)
	pv.Undo()
	if got := string(pv.Source()); got != "xyabc" {
		t.Errorf("undo after a switch round trip: Source() = %q, want %q (history cleared)", got, "xyabc")
	}
}

// TestSetEditableKeepsFormatAndScroll: a switch reloads under the format the host chose (not
// a fresh auto-detect), and the scroll offset stays where the new content allows it.
func TestSetEditableKeepsFormatAndScroll(t *testing.T) {
	for _, tc := range []struct {
		name   string
		format Format
	}{
		{"forced JSONC on plain JSON", FormatJSONC},
		{"forced raw on JSON", FormatRaw},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pv, win := renderViewer(t, []byte(flipJSON), tc.format)
			defer win.Close()
			pv.SetEditable(true)
			if pv.curFormat != tc.format || pv.resolveFormat(pv.buf.Bytes()) != tc.format {
				t.Errorf("editor format = %v (resolves %v), want %v", pv.curFormat, pv.resolveFormat(pv.buf.Bytes()), tc.format)
			}
			pv.SetEditable(false)
			if pv.Format() != tc.format {
				t.Errorf("viewer format after the round trip = %v, want %v", pv.Format(), tc.format)
			}
		})
	}

	// A source already one value per line shows the same lines in both modes, so the
	// offset stays put across a round trip.
	var sb strings.Builder
	sb.WriteString("{\n")
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&sb, "  \"k%d\": %d,\n", i, i)
	}
	sb.WriteString("  \"end\": 0\n}")
	pv, win := renderViewer(t, []byte(sb.String()), FormatJSON)
	defer win.Close()
	off := fyne.NewPos(0, 40*pv.met.RowH)
	pv.SetScrollOffset(off)
	if pv.ScrollOffset() != off {
		t.Fatalf("setup: ScrollOffset() = %v, want %v", pv.ScrollOffset(), off)
	}
	pv.SetEditable(true)
	if got := pv.ScrollOffset(); got != off {
		t.Errorf("scroll offset after entering = %v, want %v", got, off)
	}
	pv.SetEditable(false)
	if got := pv.ScrollOffset(); got != off {
		t.Errorf("scroll offset after leaving = %v, want %v", got, off)
	}
}

// TestNoChromeToggleAfterSetEditable succeeds TestNoRuntimeEditableToggle (DECISION V2-3,
// as amended by #54): the host may switch the mode with SetEditable, but nothing the widget
// renders or handles does. In each mode — viewer, editor entered at runtime, viewer again —
// it checks that the widget's own object tree holds no control (only the scroll, layers, row
// widgets and canvas primitives), and that every context-menu action, key, typed rune,
// shortcut, click (single, double and triple, with each button and modifier), tap,
// right-click, hover, drag and focus change an end user can produce leaves the mode alone
// and never fires the edit-mode callback.
func TestNoChromeToggleAfterSetEditable(t *testing.T) {
	test.NewApp()
	pv := NewWithData([]byte(`{"a":{"b":[1,2]},"c":"d"}`), FormatAuto, WithLineNumbers())
	win := test.NewWindow(pv)
	defer win.Close()
	win.Resize(fyne.NewSize(500, 300))
	pv.Refresh()
	pv.FocusGained()

	var hook int
	pv.SetOnEditModeChanged(func(bool) { hook++ })

	for _, mode := range []bool{false, true, false} {
		pv.SetEditable(mode)
		hook = 0
		name := map[bool]string{false: "viewer", true: "editor"}[mode]

		for _, o := range chromeObjects(pv) {
			switch o.(type) {
			case *container.Scroll, *rowWidget:
				continue // the scroll container and the recycled rows are the widget's own
			}
			if _, ok := o.(fyne.Widget); ok {
				t.Errorf("%s: the widget renders a %T in its chrome; it must render no control", name, o)
			}
			if _, ok := o.(fyne.Tappable); ok {
				t.Errorf("%s: the widget renders a tappable %T in its chrome", name, o)
			}
		}

		// Every context-menu action, for every line's node and for empty space.
		pv.SelectAll()
		nodes := []model.NodeID{model.NoNode}
		for li := range pv.doc.Lines {
			nodes = append(nodes, pv.doc.Lines[li].Owner)
		}
		for _, n := range nodes {
			for _, it := range pv.contextMenu(n).Items {
				if !it.Disabled && it.Action != nil {
					it.Action()
				}
			}
		}

		// Every key, plain and with Shift, every printable rune, and every shortcut.
		keys := []fyne.KeyName{
			fyne.KeyEscape, fyne.KeyReturn, fyne.KeyEnter, fyne.KeyTab, fyne.KeyBackspace,
			fyne.KeyInsert, fyne.KeyDelete, fyne.KeyRight, fyne.KeyLeft, fyne.KeyDown, fyne.KeyUp,
			fyne.KeyPageUp, fyne.KeyPageDown, fyne.KeyHome, fyne.KeyEnd, fyne.KeySpace,
			fyne.KeyF1, fyne.KeyF2, fyne.KeyF3, fyne.KeyF4, fyne.KeyF5, fyne.KeyF6,
			fyne.KeyF7, fyne.KeyF8, fyne.KeyF9, fyne.KeyF10, fyne.KeyF11, fyne.KeyF12,
		}
		for c := 'A'; c <= 'Z'; c++ {
			keys = append(keys, fyne.KeyName(string(c)))
		}
		for _, k := range keys {
			pv.TypedKey(&fyne.KeyEvent{Name: k})
			pv.KeyDown(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
			pv.TypedKey(&fyne.KeyEvent{Name: k})
			pv.KeyUp(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
		}
		for r := rune(0x20); r < 0x7f; r++ {
			pv.TypedRune(r)
		}
		shortcuts := []fyne.Shortcut{
			&fyne.ShortcutCopy{}, &fyne.ShortcutCut{}, &fyne.ShortcutPaste{},
			&fyne.ShortcutSelectAll{}, &fyne.ShortcutUndo{}, &fyne.ShortcutRedo{},
		}
		mods := []fyne.KeyModifier{
			fyne.KeyModifierControl, fyne.KeyModifierControl | fyne.KeyModifierShift,
			fyne.KeyModifierAlt, fyne.KeyModifierSuper,
		}
		for _, k := range keys {
			for _, m := range mods {
				shortcuts = append(shortcuts, &desktop.CustomShortcut{KeyName: k, Modifier: m})
			}
		}
		for _, s := range shortcuts {
			pv.TypedShortcut(s)
		}

		// The pointer across the gutter and the text: clicks (MouseDown handles every click,
		// including double and triple ones), taps, a right-click, hover, a drag, and a blur.
		buttons := []desktop.MouseButton{desktop.MouseButtonPrimary, desktop.MouseButtonSecondary, desktop.MouseButtonTertiary}
		clickMods := []fyne.KeyModifier{0, fyne.KeyModifierShift, fyne.KeyModifierControl, fyne.KeyModifierAlt, fyne.KeyModifierSuper}
		for _, p := range []fyne.Position{{X: 2, Y: 2}, {X: 30, Y: 10}, {X: 120, Y: 30}, {X: 200, Y: 90}} {
			for _, b := range buttons {
				for _, m := range clickMods {
					// Each series starts a new gesture: single, double, then triple click.
					pv.lastClickAt = time.Time{}
					for click := 0; click < 3; click++ {
						ev := &desktop.MouseEvent{PointEvent: fyne.PointEvent{Position: p}, Button: b, Modifier: m}
						pv.MouseDown(ev)
						pv.MouseUp(ev)
						pv.Tapped(&ev.PointEvent)
					}
				}
			}
			pv.TappedSecondary(&fyne.PointEvent{Position: p})
			pv.MouseIn(&desktop.MouseEvent{PointEvent: fyne.PointEvent{Position: p}})
			pv.MouseMoved(&desktop.MouseEvent{PointEvent: fyne.PointEvent{Position: p}})
			pv.MouseOut()
			pv.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: p}, Dragged: fyne.Delta{DX: 20, DY: 10}})
			pv.DragEnd()
		}
		pv.FocusLost()
		pv.FocusGained()

		if pv.Editable() != mode || hook != 0 {
			t.Errorf("%s: end-user input changed the mode (Editable=%v) or fired the edit-mode callback %d times",
				name, pv.Editable(), hook)
		}
	}
}

// chromeObjects walks the widget's own rendered object tree: its renderer's objects, the
// containers' children, the scroll's content (its bars are Fyne's, not this widget's) and
// each row widget's objects.
func chromeObjects(pv *PrettyView) []fyne.CanvasObject {
	var out []fyne.CanvasObject
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		out = append(out, o)
		switch v := o.(type) {
		case *fyne.Container:
			for _, c := range v.Objects {
				walk(c)
			}
		case *container.Scroll:
			walk(v.Content)
		case *rowWidget:
			for _, c := range test.WidgetRenderer(v).Objects() {
				walk(c)
			}
		}
	}
	for _, o := range test.WidgetRenderer(pv).Objects() {
		walk(o)
	}
	return out
}
