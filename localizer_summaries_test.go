package prettyview

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"github.com/ideaconnect/go-fyne-pretty-view/v2/internal/model"
)

// fauxPlural is a summary func for a made-up language with three forms: one for n == 1,
// one for n%10 == 1 other than 11 (21, 31, ...), and one for every other count. Each form
// starts with prefix, so a test can tell which func wrote a summary and which form it took.
func fauxPlural(prefix string) func(int) string {
	return func(n int) string {
		switch {
		case n == 1:
			return prefix + "-one"
		case n%10 == 1 && n != 11:
			return prefix + "-few " + strconv.Itoa(n)
		default:
			return prefix + "-many " + strconv.Itoa(n)
		}
	}
}

// fauxStrings is a localizer that sets only the two summary funcs, each with fauxPlural's
// three forms and its own marker: "I" for items, "C" for children.
func fauxStrings() Strings {
	return Strings{ItemsSummary: fauxPlural("I"), ChildrenSummary: fauxPlural("C")}
}

// repeatJoin returns n copies of item joined by sep.
func repeatJoin(item, sep string, n int) string {
	return strings.TrimSuffix(strings.Repeat(item+sep, n), sep)
}

// pluralJSON has objects and arrays with 1, 2 and 21 members, pluralXML elements with 1, 2
// and 21 child nodes, so their fold heads show every form of fauxPlural.
var (
	pluralJSON = `{"o1":{"a":1},"o2":{"a":1,"b":2},"o21":{` + repeatJoin(`"k":0`, ",", 21) + `},` +
		`"a1":[1],"a2":[1,2],"a21":[` + repeatJoin("0", ",", 21) + `]}`
	pluralXML = `<r><one><a/></one><two><a/><b/></two><t21>` + repeatJoin("<a/>", "", 21) + `</t21></r>`
)

// pluralHeads is what the fold heads of pluralJSON and pluralXML show with the given funcs.
func pluralHeads(items, children func(int) string) map[Format][]string {
	return map[Format][]string{
		FormatJSON: {
			"{ " + items(6) + " }",
			`"o1": { ` + items(1) + ` },`, `"o2": { ` + items(2) + ` },`, `"o21": { ` + items(21) + ` },`,
			`"a1": [ ` + items(1) + ` ],`, `"a2": [ ` + items(2) + ` ],`, `"a21": [ ` + items(21) + ` ]`,
		},
		FormatXML: {
			"<r> " + children(3) + " </r>", "<one> " + children(1) + " </one>",
			"<two> " + children(2) + " </two>", "<t21> " + children(21) + " </t21>",
		},
	}
}

// fauxHeads spells out pluralHeads for fauxStrings, so the expected forms are on the page.
var fauxHeads = map[Format][]string{
	FormatJSON: {
		`{ I-many 6 }`, `"o1": { I-one },`, `"o2": { I-many 2 },`, `"o21": { I-few 21 },`,
		`"a1": [ I-one ],`, `"a2": [ I-many 2 ],`, `"a21": [ I-few 21 ]`,
	},
	FormatXML: {`<r> C-many 3 </r>`, `<one> C-one </one>`, `<two> C-many 2 </two>`, `<t21> C-few 21 </t21>`},
}

// collapsedHeadTexts lists the collapsed rendering of every fold head, in line order.
func collapsedHeadTexts(d *model.Document) []string {
	var out []string
	for li := range d.Lines {
		if d.Lines[li].Fold == model.NoNode {
			continue
		}
		var sb strings.Builder
		for _, s := range d.CollapsedSegs(int32(li)) {
			sb.Write(d.SegBytes(s))
		}
		out = append(out, sb.String())
	}
	return out
}

func assertHeads(t *testing.T, label string, pv *PrettyView, want []string) {
	t.Helper()
	if got := collapsedHeadTexts(pv.doc); !reflect.DeepEqual(got, want) {
		t.Errorf("%s: collapsed heads\n%s\nwant\n%s", label, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestSummariesFollowTheLocalizer: the fold summaries come from the active set at the first
// build (WithLocalizer, then SetData) and after SetLocalizer on a loaded viewer, for objects
// and arrays (ItemsSummary) and elements (ChildrenSummary), with the localizer's form for 1,
// 2 and 21; SetLocalizer(Strings{}) returns to English.
func TestSummariesFollowTheLocalizer(t *testing.T) {
	english := pluralHeads(DefaultStrings().ItemsSummary, DefaultStrings().ChildrenSummary)
	for _, f := range []Format{FormatJSON, FormatXML} {
		src := map[Format]string{FormatJSON: pluralJSON, FormatXML: pluralXML}[f]

		pv := New(WithLocalizer(fauxStrings()))
		pv.SetData([]byte(src), f)
		assertHeads(t, f.String()+": New(WithLocalizer) + SetData", pv, fauxHeads[f])

		pv = NewWithData([]byte(src), f)
		assertHeads(t, f.String()+": no localizer", pv, english[f])
		pv.SetLocalizer(fauxStrings())
		assertHeads(t, f.String()+": SetLocalizer(faux)", pv, fauxHeads[f])
		pv.SetLocalizer(Strings{})
		assertHeads(t, f.String()+": SetLocalizer(Strings{})", pv, english[f])
	}
}

// TestSummariesFrenchAfterSetLocalizer is the issue's acceptance case: a localizer that
// returns French summaries makes a collapsed object render "{ N éléments }".
func TestSummariesFrenchAfterSetLocalizer(t *testing.T) {
	fr := Strings{ItemsSummary: func(n int) string {
		if n < 2 {
			return strconv.Itoa(n) + " élément"
		}
		return strconv.Itoa(n) + " éléments"
	}}
	pv := NewWithData([]byte(`{"a":{"x":1,"y":2,"z":3},"b":[true]}`), FormatJSON)
	a, b := findFoldHead(pv.doc, `"a"`), findFoldHead(pv.doc, `"b"`)
	pv.doc.Fold(a)
	pv.doc.Fold(b)
	pv.SetLocalizer(fr)
	for node, want := range map[model.NodeID]string{a: `"a": { 3 éléments },`, b: `"b": [ 1 élément ]`} {
		if got := pv.doc.DisplayString(pv.doc.Nodes[node].HeadLine); got != want {
			t.Errorf("collapsed head = %q, want %q", got, want)
		}
	}
}

// TestSetLocalizerKeepsTheViewState: a language switch rebuilds the document but is not a
// new document. A node the user opened stays open (one inside a node the user then closed,
// too), a node the user closed stays closed, default-collapsed nodes the user left alone stay
// collapsed; the selection, the search and the parse status are the same; neither the host's
// SetOnDataChanged callback nor an internal data-changed hook runs.
func TestSetLocalizerKeepsTheViewState(t *testing.T) {
	pv := New(WithDefaultCollapseDepth(2))
	pv.SetData([]byte(`{"a":{"x":{"p":1},"y":[1,2]},"b":{"z":{"q":2}},"c":[{"r":3}]}`), FormatJSON)
	x, z, b := findFoldHead(pv.doc, `"x"`), findFoldHead(pv.doc, `"z"`), findFoldHead(pv.doc, `"b"`)
	if !pv.doc.Collapsed(x) || !pv.doc.Collapsed(z) || pv.doc.Collapsed(b) {
		t.Fatal("fixture: x and z must start default-collapsed and b open")
	}
	pv.doc.Unfold(x) // the user opens a default-collapsed node,
	pv.doc.Unfold(z) // opens another one,
	pv.doc.Fold(b)   // then closes its parent, which hides z's head
	pv.Search(SearchQuery{Text: "1"})
	first, last := pv.doc.LineAtRow(1), pv.doc.LineAtRow(pv.doc.TotalVisibleRows()-2)
	pv.sel = selection{anchor: modelPos{first, 2}, focus: modelPos{last, 3}, active: true, placed: true}

	oldDoc := pv.doc
	collapsed := make([]bool, len(oldDoc.Nodes))
	for id := range oldDoc.Nodes {
		collapsed[id] = oldDoc.Collapsed(model.NodeID(id))
	}
	visible := visSnapshot(oldDoc)
	sel, matches, active, status := pv.sel, pv.Matches(), pv.search.active, pv.ParseStatus()
	if len(matches) == 0 {
		t.Fatal("fixture: the search must find something")
	}
	hostCalls, hookCalls := 0, 0
	pv.SetOnDataChanged(func() { hostCalls++ })
	pv.addOnDataChangedHook(func() { hookCalls++ })

	pv.SetLocalizer(fauxStrings())

	if pv.doc == oldDoc {
		t.Fatal("SetLocalizer did not rebuild a document that has folds")
	}
	if got := pv.doc.DisplayString(pv.doc.Nodes[b].HeadLine); got != `"b": { I-one },` {
		t.Errorf("collapsed b = %q, want the localized summary", got)
	}
	for id := range pv.doc.Nodes {
		if got := pv.doc.Collapsed(model.NodeID(id)); got != collapsed[id] {
			t.Errorf("node %d: collapsed %v after SetLocalizer, %v before", id, got, collapsed[id])
		}
	}
	if got := visSnapshot(pv.doc); !reflect.DeepEqual(got, visible) {
		t.Errorf("visible lines after SetLocalizer = %v, before %v", got, visible)
	}
	if pv.sel != sel {
		t.Errorf("selection after SetLocalizer = %+v, before %+v", pv.sel, sel)
	}
	if got := pv.Matches(); !reflect.DeepEqual(got, matches) || pv.search.active != active {
		t.Errorf("search after SetLocalizer = %v (active %d), before %v (active %d)", got, pv.search.active, matches, active)
	}
	if got := pv.ParseStatus(); got != status {
		t.Errorf("parse status after SetLocalizer = %+v, before %+v", got, status)
	}
	if hostCalls != 0 || hookCalls != 0 {
		t.Errorf("SetLocalizer fired the data-changed callback %d times and the hook %d times, want 0", hostCalls, hookCalls)
	}
}

// TestSetLocalizerRebuildsNothingWithoutFolds: raw text (with and without a host colorizer)
// and a structured document without a fold head show no summary, so SetLocalizer keeps
// their document as it is.
func TestSetLocalizerRebuildsNothingWithoutFolds(t *testing.T) {
	for name, pv := range map[string]*PrettyView{
		"raw":             NewWithData([]byte("a\n\tb\nc"), FormatRaw),
		"raw, colorizer":  NewWithData([]byte("k = v"), FormatRaw, WithColorizer(func(dst []ColorSpan, _ []byte) []ColorSpan { return dst })),
		"a JSON scalar":   NewWithData([]byte(`42`), FormatJSON),
		"empty, no data":  New(),
		"an empty object": NewWithData([]byte(`{}`), FormatJSON),
	} {
		old := pv.doc
		pv.SetLocalizer(fauxStrings())
		if pv.doc != old {
			t.Errorf("%s: SetLocalizer replaced a document without folds", name)
		}
	}
}

// TestSetLocalizerKeepsTheEditBuffer: an editable widget shows its buffer, not summaries, so
// SetLocalizer leaves the buffer, the projection, the caret and the undo history alone; an
// Undo afterwards still undoes the typing done before the switch.
func TestSetLocalizerKeepsTheEditBuffer(t *testing.T) {
	pv, win := renderEditable(t, []byte(`{"a":{"b":1}}`), 600, 400)
	defer win.Close()
	pv.FocusGained()
	pv.keyMoveCaret(0, 0, false, true) // caret to the end of the line
	typeStr(pv, " x")
	buf, doc, undo := string(pv.buf.Bytes()), pv.doc, len(pv.hist.undo)
	line, col := pv.Caret()

	pv.SetLocalizer(fauxStrings())

	if got := string(pv.buf.Bytes()); got != buf {
		t.Errorf("buffer after SetLocalizer = %q, want %q", got, buf)
	}
	if pv.doc != doc {
		t.Error("SetLocalizer replaced the editable widget's projection")
	}
	if l, c := pv.Caret(); l != line || c != col {
		t.Errorf("caret after SetLocalizer = (%d, %d), want (%d, %d)", l, c, line, col)
	}
	if got := len(pv.hist.undo); got != undo || undo == 0 {
		t.Fatalf("undo history after SetLocalizer has %d entries, want the %d from before (non-zero)", got, undo)
	}
	pv.Undo()
	if got := string(pv.buf.Bytes()); got != `{"a":{"b":1}}` {
		t.Errorf("Undo after SetLocalizer left %q, want the text before the typing", got)
	}
}

// TestSetLocalizerClampsASelectionOnAShorterSummary: a selection that ends at the end of a
// collapsed head keeps its column when the head's summary gets shorter; reading it (copy,
// and the selection rectangles a shown viewer draws) clamps the column to the new rendering.
func TestSetLocalizerClampsASelectionOnAShorterSummary(t *testing.T) {
	pv, win := renderInWindow(t, []byte(`{"a":{"x":1,"y":2},"b":3}`), FormatJSON, 600, 400)
	defer win.Close()
	a := findFoldHead(pv.doc, `"a"`)
	pv.doc.Fold(a)
	head := pv.doc.Nodes[a].HeadLine
	end := pv.doc.LineRuneLen(head) // `"a": { 2 items },`
	pv.sel = selection{anchor: modelPos{head, 0}, focus: modelPos{head, end}, active: true}

	pv.SetLocalizer(Strings{ItemsSummary: strconv.Itoa}) // `"a": { 2 },`

	if pv.sel.focus.col != end {
		t.Fatalf("the stored focus column moved to %d; the test needs it past the new end", pv.sel.focus.col)
	}
	if got := pv.doc.LineRuneLen(head); got >= end {
		t.Fatalf("fixture: the new summary must be shorter (%d runes, was %d)", got, end)
	}
	if got, want := pv.SelectedText(), `"a": { 2 },`; got != want {
		t.Errorf("selected text = %q, want the whole new head %q", got, want)
	}
}

// TestSetLocalizerKeepsTheTopLineUnderSoftWrap: under soft-wrap a longer summary wraps every
// collapsed head onto more rows, so the rows above the view grow; the view still starts at
// the same line afterwards, at the new row offset.
func TestSetLocalizerKeepsTheTopLineUnderSoftWrap(t *testing.T) {
	members := make([]string, 40)
	for i := range members {
		members[i] = `"k` + strconv.Itoa(10+i) + `":{"a":1}`
	}
	pv, win := renderInWindow(t, []byte("{"+strings.Join(members, ",")+"}"), FormatJSON, 300, 200)
	defer win.Close()
	pv.SetWrap(WrapWord)
	pv.CollapseAll()
	target := pv.doc.Nodes[findFoldHead(pv.doc, `"k40"`)].HeadLine
	if pv.doc.RowsOfLine(target) != 1 {
		t.Fatalf("fixture: an English collapsed head must fit one row, takes %d", pv.doc.RowsOfLine(target))
	}
	pv.r.scrollToOffset(fyne.NewPos(0, float32(pv.doc.RowOfLine(target))*pv.met.RowH))
	topLine := func() int32 {
		line, _ := pv.doc.LineAndSubRowAtRow(int32(pv.r.scroll.Offset.Y / pv.met.RowH))
		return line
	}
	if topLine() != target {
		t.Fatalf("fixture: could not scroll line %d to the top (top is %d)", target, topLine())
	}
	rowsBefore, offBefore := pv.doc.TotalVisibleRows(), pv.r.scroll.Offset.Y

	long := strings.Repeat("a long summary text ", 6)
	pv.SetLocalizer(Strings{ItemsSummary: func(n int) string { return long + strconv.Itoa(n) }})

	if pv.doc.TotalVisibleRows() <= rowsBefore || pv.doc.RowsOfLine(target) < 2 {
		t.Fatalf("fixture: the long summaries must wrap (rows %d -> %d, target takes %d)",
			rowsBefore, pv.doc.TotalVisibleRows(), pv.doc.RowsOfLine(target))
	}
	if got := topLine(); got != target {
		t.Errorf("top line after SetLocalizer = %d, want %d", got, target)
	}
	if got := pv.r.scroll.Offset.Y; got <= offBefore {
		t.Errorf("scroll offset after SetLocalizer = %v, want past %v (the rows above grew)", got, offBefore)
	}

	// Back to English from the target's second sub-row: the head fits one row again, so the
	// view starts at the head itself, not at a line further down.
	pv.r.scrollToOffset(fyne.NewPos(0, float32(pv.doc.RowOfLine(target)+1)*pv.met.RowH))
	if line, sub := pv.doc.LineAndSubRowAtRow(int32(pv.r.scroll.Offset.Y / pv.met.RowH)); line != target || sub != 1 {
		t.Fatalf("fixture: the top must be the target's second sub-row, is line %d sub-row %d", line, sub)
	}
	pv.SetLocalizer(Strings{})
	if pv.doc.RowsOfLine(target) != 1 {
		t.Fatalf("fixture: the English head must fit one row again, takes %d", pv.doc.RowsOfLine(target))
	}
	if got := topLine(); got != target {
		t.Errorf("top line after returning to English = %d, want %d", got, target)
	}
}

// TestSetLocalizerKeepsTheScrollOffsetWithoutWrap: under WrapNone a summary does not change
// how many rows a line takes, so a view scrolled sideways and partway into its top row is at
// the same offset after SetLocalizer, both the horizontal part and the part of the top row.
func TestSetLocalizerKeepsTheScrollOffsetWithoutWrap(t *testing.T) {
	members := make([]string, 40)
	for i := range members {
		members[i] = `"k` + strconv.Itoa(10+i) + `":{"a":"` + strings.Repeat("x", 120) + `"}`
	}
	pv, win := renderInWindow(t, []byte("{"+strings.Join(members, ",")+"}"), FormatJSON, 300, 200)
	defer win.Close()
	for i := 10; i < 50; i += 2 {
		pv.doc.Fold(findFoldHead(pv.doc, `"k`+strconv.Itoa(i)+`"`)) // every other member collapsed
	}
	pv.Refresh()
	want := fyne.NewPos(50, 20*pv.met.RowH+pv.met.RowH/2)
	pv.r.scrollToOffset(want)
	if got := pv.r.scroll.Offset; got != want {
		t.Fatalf("fixture: could not scroll to %v (offset is %v)", want, got)
	}

	pv.SetLocalizer(fauxStrings())

	if got := collapsedHeadTexts(pv.doc)[1]; got != `"k10": { I-one },` {
		t.Fatalf("fixture: SetLocalizer did not rebuild the heads (k10 shows %q)", got)
	}
	got := pv.r.scroll.Offset
	if d := got.X - want.X; d < -0.01 || d > 0.01 {
		t.Errorf("horizontal offset after SetLocalizer = %v, want %v", got.X, want.X)
	}
	if d := got.Y - want.Y; d < -0.01 || d > 0.01 {
		t.Errorf("vertical offset after SetLocalizer = %v, want %v (half a row into the top row)", got.Y, want.Y)
	}
}

// TestSetLocalizerKeepsTheDocumentWhenASummaryPanics: a summary func that panics (a host's
// catalog lookup that panics on a missing message) makes the rebuild fall back to raw text,
// whose lines are not the ones the selection and the search hold. SetLocalizer keeps the
// document it had, with its summaries, the selection and the search; the panic does not
// reach the host, and a working localizer set afterwards still localizes the heads.
func TestSetLocalizerKeepsTheDocumentWhenASummaryPanics(t *testing.T) {
	pv, win := renderInWindow(t, []byte(pluralJSON), FormatJSON, 600, 400)
	defer win.Close()
	pv.Search(SearchQuery{Text: "1"})
	first, last := pv.doc.LineAtRow(1), pv.doc.LineAtRow(pv.doc.TotalVisibleRows()-2)
	pv.sel = selection{anchor: modelPos{first, 2}, focus: modelPos{last, 1}, active: true, placed: true}
	oldDoc, sel, matches, active := pv.doc, pv.sel, pv.Matches(), pv.search.active
	if len(matches) == 0 || last < 2 {
		t.Fatal("fixture: the search must find something and the selection span several lines")
	}

	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("SetLocalizer let a panic reach the host: %v", r)
			}
		}()
		pv.SetLocalizer(Strings{ItemsSummary: func(int) string { panic("missing message") }})
	}()

	if pv.doc != oldDoc {
		t.Fatal("SetLocalizer replaced the document although the rebuild fell back to raw text")
	}
	assertHeads(t, "after a panicking ItemsSummary", pv, pluralHeads(model.ItemsSummary, model.ChildrenSummary)[FormatJSON])
	if pv.sel != sel {
		t.Errorf("selection after SetLocalizer = %+v, before %+v", pv.sel, sel)
	}
	if got := pv.Matches(); !reflect.DeepEqual(got, matches) || pv.search.active != active {
		t.Errorf("search after SetLocalizer = %v (active %d), before %v (active %d)", got, pv.search.active, matches, active)
	}

	pv.SetLocalizer(fauxStrings())
	assertHeads(t, "a working localizer afterwards", pv, fauxHeads[FormatJSON])
}

// TestSetLocalizerRebuildsInTheDocumentsFormat: the rebuild parses the source in the format
// the document was built in, not in the widget's default format: XML loaded with an explicit
// FormatXML into a viewer made with WithFormat(FormatJSON) is rebuilt as XML.
func TestSetLocalizerRebuildsInTheDocumentsFormat(t *testing.T) {
	pv := New(WithFormat(FormatJSON))
	pv.SetData([]byte(pluralXML), FormatXML)

	pv.SetLocalizer(fauxStrings())

	if pv.doc.Format != FormatXML {
		t.Errorf("format after SetLocalizer = %v, want XML", pv.doc.Format)
	}
	assertHeads(t, "XML in a viewer with WithFormat(FormatJSON)", pv, fauxHeads[FormatXML])
}
