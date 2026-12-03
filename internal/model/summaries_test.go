package model

import (
	"strconv"
	"testing"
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

// summaryKindsDoc builds, under an outer object, one fold head per (kind, count) pair: an
// object, an array and an element, each with 1, 2 and 21 children. It returns the document
// and the head node of each pair, keyed like "object 21".
func summaryKindsDoc(s *Summaries) (*Document, map[string]NodeID) {
	b := NewBuilder(nil, FormatJSON, 0)
	if s != nil {
		b.SetSummaries(*s)
	}
	heads := map[string]NodeID{}
	b.Open(KindObject, 0, []Seg{LitSeg(RolePunct, "{")})
	for _, k := range []struct {
		name string
		kind Kind
	}{{"object", KindObject}, {"array", KindArray}, {"element", KindElement}} {
		for _, n := range []int{1, 2, 21} {
			key := k.name + " " + strconv.Itoa(n)
			heads[key] = b.Open(k.kind, 0, []Seg{LitSeg(RoleKey, key)})
			for i := 0; i < n; i++ {
				b.Leaf(KindScalar, 0, 0, []Seg{LitSeg(RoleNumber, strconv.Itoa(i))})
			}
			b.Close(0, []Seg{LitSeg(RolePunct, "end")})
		}
	}
	b.Close(0, []Seg{LitSeg(RolePunct, "}")})
	return b.Finish(), heads
}

func collapsedText(d *Document, id NodeID) string {
	var out []byte
	for _, s := range d.CollapsedSegs(d.Nodes[id].HeadLine) {
		out = append(out, d.SegBytes(s)...)
	}
	return string(out)
}

// TestSummariesPickTheFuncByKind: the Items func writes every object's and array's
// summary, the Children func every element's, each with its own plural form for 1, 2 and
// 21; a nil field keeps the English text of its kind, and so does a build without
// SetSummaries.
func TestSummariesPickTheFuncByKind(t *testing.T) {
	faux := Summaries{Items: fauxPlural("I"), Children: fauxPlural("C")}
	itemsOnly := Summaries{Items: fauxPlural("I")}
	childrenOnly := Summaries{Children: fauxPlural("C")}
	cases := []struct {
		name string
		s    *Summaries
		want map[string]string
	}{
		{"faux", &faux, map[string]string{
			"object 1": "object 1 I-one end", "object 2": "object 2 I-many 2 end", "object 21": "object 21 I-few 21 end",
			"array 1": "array 1 I-one end", "array 2": "array 2 I-many 2 end", "array 21": "array 21 I-few 21 end",
			"element 1": "element 1 C-one end", "element 2": "element 2 C-many 2 end", "element 21": "element 21 C-few 21 end",
		}},
		{"items only", &itemsOnly, map[string]string{
			"object 1": "object 1 I-one end", "array 21": "array 21 I-few 21 end",
			"element 1": "element 1 1 child end", "element 21": "element 21 21 children end",
		}},
		{"children only", &childrenOnly, map[string]string{
			"object 1": "object 1 1 item end", "array 2": "array 2 2 items end",
			"element 1": "element 1 C-one end", "element 2": "element 2 C-many 2 end",
		}},
		{"zero value", &Summaries{}, map[string]string{
			"object 1": "object 1 1 item end", "array 21": "array 21 21 items end",
			"element 1": "element 1 1 child end", "element 2": "element 2 2 children end",
		}},
		{"no SetSummaries", nil, map[string]string{
			"object 2": "object 2 2 items end", "array 1": "array 1 1 item end",
			"element 21": "element 21 21 children end",
		}},
	}
	for _, c := range cases {
		d, heads := summaryKindsDoc(c.s)
		for key, want := range c.want {
			if got := collapsedText(d, heads[key]); got != want {
				t.Errorf("%s: collapsed %s = %q, want %q", c.name, key, got, want)
			}
		}
	}
}

// TestCopyFoldStateCarriesEveryNode: CopyFoldState gives a fresh build of the same shape
// the collapsed set of another and projects it like the original. That includes a node the
// user opened inside a node the user then closed, copied over a target where that inner
// node is collapsed (as a default-collapse build has it): unfolding it there node by node
// would show its lines under the collapsed outer node, because Unfold is only correct on a
// visible node.
func TestCopyFoldStateCarriesEveryNode(t *testing.T) {
	outer, inner := containerByDepth(nestedDoc(), 0), containerByDepth(nestedDoc(), 1)
	// fold returns a setup that folds (or, for a negative id, unfolds) the nodes in order,
	// each while it is visible, the way a user's clicks do.
	fold := func(ids ...NodeID) func(*Document) {
		return func(d *Document) {
			for _, id := range ids {
				if id < 0 {
					d.Unfold(-id)
				} else {
					d.Fold(id)
				}
			}
		}
	}
	cases := []struct {
		name     string
		from, to func(*Document)
	}{
		{"inner then outer closed, over an open target", fold(inner, outer), fold()},
		{"inner reopened, then outer closed, over a closed inner", fold(inner, -inner, outer), fold(inner)},
		{"outer open over a closed inner, over an open target", fold(inner), fold()},
		{"all open, over a target with both closed", fold(), fold(inner, outer)},
	}
	for _, c := range cases {
		from, to := nestedDoc(), nestedDoc()
		c.from(from)
		c.to(to)
		if !to.CopyFoldState(from) {
			t.Fatalf("%s: CopyFoldState refused two builds of the same shape", c.name)
		}
		for _, id := range []NodeID{outer, inner} {
			if to.Collapsed(id) != from.Collapsed(id) {
				t.Errorf("%s: node %d collapsed %v after the copy, %v in the original", c.name, id, to.Collapsed(id), from.Collapsed(id))
			}
		}
		if got, want := visibleLines(to), visibleLines(from); !equalInt32(got, want) {
			t.Errorf("%s: visible lines after the copy = %v, want the original's %v", c.name, got, want)
		}
	}
}

// TestCopyFoldStateRefusesAnotherShape: a document of another format, node count or line
// count is not a rebuild of the same source; CopyFoldState leaves the target as it was.
func TestCopyFoldStateRefusesAnotherShape(t *testing.T) {
	// threeLines: root, an object and one member: 3 nodes, 3 lines.
	threeLines := func(f Format) *Document {
		b := NewBuilder(nil, f, 0)
		b.Open(KindObject, 0, []Seg{LitSeg(RolePunct, "{")})
		b.Leaf(KindScalar, 0, 0, []Seg{LitSeg(RoleNumber, "1")})
		b.Close(0, []Seg{LitSeg(RolePunct, "}")})
		return b.Finish()
	}
	from := threeLines(FormatJSON) // everything open
	cases := map[string]*Document{
		"another format":     threeLines(FormatJSONC),
		"another node count": rawDoc("a", "b", "c"), // 4 nodes, 3 lines
		"another line count": rawDoc("a", "b"),      // 3 nodes, 2 lines
	}
	cases["another node count"].Format = FormatJSON
	cases["another line count"].Format = FormatJSON
	for name, to := range cases {
		to.Fold(1) // a state of its own that a refused copy must keep
		if to.CopyFoldState(from) {
			t.Errorf("%s: CopyFoldState accepted a document of another shape", name)
		}
		if !to.Collapsed(1) {
			t.Errorf("%s: the refused copy changed the target's fold state", name)
		}
	}
	to := threeLines(FormatJSON)
	to.Fold(1)
	if !to.CopyFoldState(from) || to.Collapsed(1) {
		t.Errorf("the same shape: CopyFoldState must copy the open state over the collapsed one")
	}
}

// visibleLines lists the display lines the projection shows, in row order.
func visibleLines(d *Document) []int32 {
	var out []int32
	for r := int32(0); r < d.TotalVisibleRows(); r++ {
		out = append(out, d.LineAtRow(r))
	}
	return out
}
