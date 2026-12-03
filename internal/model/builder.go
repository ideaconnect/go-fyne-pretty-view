package model

import "unicode/utf8"

// Builder is the arena-construction API that parsers drive. A parser never
// builds a tree of pointers; it calls Open/Leaf/Close and the Builder appends
// flat records into the Document's arenas.
//
// Segment text comes in two flavors (see Seg): a zero-copy byte range into the
// source, used for the actual data tokens (keys, string/number literals), and a
// synthesized literal, used for structural punctuation and summaries. Literals
// are interned once into Document.Aux and deduplicated, so repeated ": " / ","
// / "{" cost a few bytes total across the whole document.
type Builder struct {
	doc      *Document
	stack    []NodeID
	litCache map[string][2]uint32

	collapseDepth int // auto-collapse containers at this depth or deeper (0 = never)

	summaries Summaries // collapsed-state count texts (zero value: English)
}

// Seg is a parser-facing description of one colored run on a line. Provide Lit
// for synthesized text, or Start/End (a byte range into the source) for a
// zero-copy run.
type Seg struct {
	Role  ColorRole
	Lit   string // synthesized text; if "", Start/End name a zero-copy Src range
	Start uint32
	End   uint32
}

// SrcSeg builds a zero-copy segment spanning src[start:end].
func SrcSeg(role ColorRole, start, end int) Seg {
	return Seg{Role: role, Start: uint32(start), End: uint32(end)}
}

// LitSeg builds a synthesized-text segment.
func LitSeg(role ColorRole, lit string) Seg {
	return Seg{Role: role, Lit: lit}
}

func NewBuilder(src []byte, format Format, collapseDepth int) *Builder {
	d := &Document{Src: src, Format: format}
	// Pre-size the arenas from the source length so they don't repeatedly grow and
	// copy during parsing (these divisors are calibrated not to under-allocate for
	// pretty-printed JSON; Aux is left unsized because interning keeps it tiny).
	n := len(src)
	d.Nodes = make([]Node, 0, n/16+8)
	d.Lines = make([]Line, 0, n/16+8)
	d.Segs = make([]Segment, 0, n/5+16)
	d.Nodes = append(d.Nodes, Node{
		Parent: NoNode, Subtree: 1, ChildCount: 0,
		HeadLine: -1, CloseLine: -1, Kind: KindRoot, Depth: 0,
	})
	b := &Builder{doc: d, litCache: make(map[string][2]uint32, 64), collapseDepth: collapseDepth}
	b.stack = append(b.stack, 0)
	return b
}

// SetSummaries sets the functions Finish takes the collapsed fold heads' count texts from
// (see Summaries). They run during Finish, once per fold head, and the texts they return
// are interned into Aux like every other literal. Without a call the heads show the
// English texts.
func (b *Builder) SetSummaries(s Summaries) { b.summaries = s }

// NewPooledBuilder is NewBuilder for the editable live-reproject hot path: the returned Builder
// and its Document are meant to be reused across keystrokes via ResetBuilder, which rewinds the
// arenas in place so a reproject reuses the prior allocation rather than allocating fresh
// Nodes/Lines/Segs/Aux/fold every keystroke (issue #80). The Document it produces is
// byte-identical to NewBuilder's — pooling reuses backing storage, never changes output.
func NewPooledBuilder(src []byte, format Format, collapseDepth int) *Builder {
	return NewBuilder(src, format, collapseDepth)
}

// ResetBuilder rewinds the builder's Document to empty (arenas truncated to [:0], capacity
// retained) and re-seeds it for a fresh parse of src, so driving the same Open/Leaf/Close calls
// yields a Document byte-identical to NewBuilder(src, ...). It is the per-keystroke reuse path
// for the live editable reproject (issue #80); the Document's fold index is retained and reset
// in Finish so its backing arrays are reused too.
func (b *Builder) ResetBuilder(src []byte, format Format, collapseDepth int) {
	d := b.doc
	d.Src = src
	d.Format = format
	d.Aux = d.Aux[:0]
	d.Nodes = d.Nodes[:0]
	d.Lines = d.Lines[:0]
	d.Segs = d.Segs[:0]
	d.lineRunes = d.lineRunes[:0]
	d.lineASCII = d.lineASCII[:0]
	d.MaxLineRunes = 0
	d.MaxDepth = 0
	d.rowsOf = nil // the wrap projection is recomputed by the renderer after a reproject
	d.colsByDepth = nil
	// Clear the intern cache (keeping its allocation) so re-interning rebuilds Aux from offset
	// 0 identically; a stale entry would resolve a literal to a now-truncated Aux offset.
	for k := range b.litCache {
		delete(b.litCache, k)
	}
	b.collapseDepth = collapseDepth
	b.stack = b.stack[:0]
	d.Nodes = append(d.Nodes, Node{
		Parent: NoNode, Subtree: 1, ChildCount: 0,
		HeadLine: -1, CloseLine: -1, Kind: KindRoot, Depth: 0,
	})
	b.stack = append(b.stack, 0)
}

// curDepth is the indentation depth for a node added now. The root sits at
// stack[0], so top-level nodes get depth 0.
func (b *Builder) curDepth() uint8 {
	d := len(b.stack) - 1
	if d > 255 {
		d = 255
	}
	return uint8(d)
}

// intern adds s to Aux (deduplicated) and returns its byte range.
func (b *Builder) intern(s string) (uint32, uint32) {
	if r, ok := b.litCache[s]; ok {
		return r[0], r[1]
	}
	start := uint32(len(b.doc.Aux))
	b.doc.Aux = append(b.doc.Aux, s...)
	end := uint32(len(b.doc.Aux))
	b.litCache[s] = [2]uint32{start, end}
	return start, end
}

// maxLineSegs is the largest segment count a Line can address (SegCount/CollCount
// are uint16, kept narrow for the 24-byte Line). A pathological single line (e.g.
// an XML start tag with tens of thousands of attributes) is clamped to this many
// rendered segments rather than wrapping the count to a corrupt small value; the
// arena offsets stay correct, so only that one extreme line loses its tail.
const maxLineSegs = 1<<16 - 1

// appendSegs appends a line's segments to the arena and returns their range.
func (b *Builder) appendSegs(segs []Seg) (first uint32, count uint16) {
	first = uint32(len(b.doc.Segs))
	for _, sg := range segs {
		seg := Segment{Role: sg.Role}
		if sg.Lit != "" {
			seg.Start, seg.End = b.intern(sg.Lit)
			seg.Buf = BufAux
		} else {
			seg.Start, seg.End, seg.Buf = sg.Start, sg.End, BufSrc
		}
		b.doc.Segs = append(b.doc.Segs, seg)
	}
	return first, clampSegCount(uint32(len(b.doc.Segs)) - first)
}

// clampSegCount narrows an arena delta to the uint16 SegCount range, saturating
// instead of wrapping.
func clampSegCount(n uint32) uint16 {
	if n > maxLineSegs {
		return maxLineSegs
	}
	return uint16(n)
}

func (b *Builder) top() NodeID { return b.stack[len(b.stack)-1] }

// Depth reports the current open-container nesting depth (0 at top level). Parsers
// use it to bound their recursion so adversarial deeply-nested input can't drive a
// fatal stack overflow.
func (b *Builder) Depth() int { return len(b.stack) - 1 }

// linkChild records a new child on its parent.
func (b *Builder) linkChild(parent NodeID) {
	b.doc.Nodes[parent].ChildCount++
}

// Open begins a foldable container. head are the segments of its opening line
// (e.g. `"paths": {` or `<product id="0">`). srcStart is the byte offset in Src
// where the node begins, for copy-subtree.
func (b *Builder) Open(k Kind, srcStart int, head []Seg) NodeID {
	parent := b.top()
	id := NodeID(len(b.doc.Nodes))
	depth := b.curDepth()

	headLine := int32(len(b.doc.Lines))
	sf, sc := b.appendSegs(head)
	b.doc.Lines = append(b.doc.Lines, Line{Owner: id, Fold: id, SegFirst: sf, SegCount: sc, Depth: depth})

	n := Node{
		Parent: parent, Subtree: 1, ChildCount: 0,
		HeadLine: headLine, CloseLine: headLine,
		SrcStart: uint32(srcStart), Kind: k, Depth: depth,
	}
	if b.collapseDepth > 0 && int(depth) >= b.collapseDepth {
		n.Flags |= flagDefaultCollapsed
	}
	b.doc.Nodes = append(b.doc.Nodes, n)
	b.linkChild(parent)
	b.stack = append(b.stack, id)
	return id
}

// Leaf adds a single-line, non-foldable node (a key/value, scalar, text, comment
// or raw line). srcStart/srcEnd bound its source bytes for copy-subtree.
func (b *Builder) Leaf(k Kind, srcStart, srcEnd int, segs []Seg) NodeID {
	parent := b.top()
	id := NodeID(len(b.doc.Nodes))
	depth := b.curDepth()

	line := int32(len(b.doc.Lines))
	sf, sc := b.appendSegs(segs)
	b.doc.Lines = append(b.doc.Lines, Line{Owner: id, Fold: NoNode, SegFirst: sf, SegCount: sc, Depth: depth})

	b.doc.Nodes = append(b.doc.Nodes, Node{
		Parent: parent, Subtree: 1, ChildCount: 0,
		HeadLine: line, CloseLine: line,
		SrcStart: uint32(srcStart), SrcEnd: uint32(srcEnd), Kind: k, Depth: depth,
	})
	b.linkChild(parent)
	return id
}

// Close ends the current container. closeSegs are the segments of its closing
// line (e.g. `}`). A trailing comma, if any, is added afterwards by the parent
// via AppendComma. srcEnd is the byte offset just past the node's last source
// byte. The collapsed (folded) rendering is built later, in finish, once any
// trailing comma has been placed.
func (b *Builder) Close(srcEnd int, closeSegs []Seg) NodeID {
	id := b.top()
	b.stack = b.stack[:len(b.stack)-1]

	n := &b.doc.Nodes[id]
	n.SrcEnd = uint32(srcEnd)
	n.Subtree = NodeID(len(b.doc.Nodes)) - id

	closeLine := int32(len(b.doc.Lines))
	csf, csc := b.appendSegs(closeSegs)
	b.doc.Lines = append(b.doc.Lines, Line{Owner: id, Fold: NoNode, SegFirst: csf, SegCount: csc, Depth: n.Depth})
	n.CloseLine = closeLine
	return id
}

// AppendComma appends a "," punctuation segment to the given line. The line's
// segments must be the most recently appended block (i.e. this is called right
// after the node was emitted), so the comma stays contiguous with them.
func (b *Builder) AppendComma(lineIdx int32) {
	ss, se := b.intern(",")
	b.doc.Segs = append(b.doc.Segs, Segment{Start: ss, End: se, Role: RolePunct, Buf: BufAux})
	if l := &b.doc.Lines[lineIdx]; l.SegCount < maxLineSegs {
		l.SegCount++ // saturate rather than wrap a maxed-out line's count
	}
}

// LastLine returns the final display line of a node (its close line for a
// container, its only line for a leaf).
func (b *Builder) LastLine(id NodeID) int32 { return b.doc.Nodes[id].CloseLine }

// closeDangling force-closes any containers left open by a tolerant parser that
// stopped early, so the model stays well-formed.
func (b *Builder) closeDangling() {
	for len(b.stack) > 1 {
		id := b.top()
		b.Close(int(b.doc.Nodes[id].SrcStart), []Seg{LitSeg(RolePunct, closeBraceFor(b.doc.Nodes[id].Kind))})
	}
}

func closeBraceFor(k Kind) string {
	switch k {
	case KindArray:
		return "]"
	case KindElement:
		return "…"
	default:
		return "}"
	}
}

// buildCollapsedRenderings fills each foldable head line's collapsed segment run
// (head segs ++ muted summary ++ close segs) after all commas are placed.
func (b *Builder) buildCollapsedRenderings() {
	d := b.doc
	for id := range d.Nodes {
		nid := NodeID(id)
		if !isFoldNode(d, nid) {
			continue
		}
		n := &d.Nodes[id]
		head := &d.Lines[n.HeadLine]
		clo := &d.Lines[n.CloseLine]

		collFirst := uint32(len(d.Segs))
		d.Segs = append(d.Segs, d.segRange(head.SegFirst, head.SegCount)...)
		ss, se := b.intern(" " + b.summaries.summaryFor(n.Kind, int(n.ChildCount)) + " ")
		d.Segs = append(d.Segs, Segment{Start: ss, End: se, Role: RoleMuted, Buf: BufAux})
		d.Segs = append(d.Segs, d.segRange(clo.SegFirst, clo.SegCount)...)
		head.CollFirst = collFirst
		head.CollCount = clampSegCount(uint32(len(d.Segs)) - collFirst)
	}
}

// finish completes construction: it closes any dangling containers, fills the
// root subtree size, builds collapsed renderings, builds the fold index, and
// applies the default-collapse policy.
func (b *Builder) Finish() *Document {
	b.closeDangling()
	b.doc.Nodes[0].Subtree = NodeID(len(b.doc.Nodes))
	b.buildCollapsedRenderings()
	b.computeExtent()
	// Reuse the existing fold index's backing arrays on a pooled reproject (issue #80); a fresh
	// build allocates one. Both yield the same all-visible projection.
	if b.doc.fold == nil {
		b.doc.fold = newFoldIndex(b.doc)
	} else {
		b.doc.fold.reset(b.doc)
	}
	if !b.doc.fold.applyDefaults(b.doc) {
		b.doc.fold.buildFenwick() // no default-collapse: build the all-visible Fenwick once
	}
	return b.doc
}

// computeExtent records the widest line (in runes) and the deepest indent, used
// to size the horizontal/vertical scroll extent. One O(n) pass.
func (b *Builder) computeExtent() {
	d := b.doc
	d.MaxDepth = 0
	d.MaxLineRunes = 0
	// Reuse the cached per-line slices' backing arrays across a pooled reproject (issue #80).
	n := len(d.Lines)
	if cap(d.lineRunes) >= n {
		d.lineRunes = d.lineRunes[:n]
	} else {
		d.lineRunes = make([]int32, n)
	}
	if cap(d.lineASCII) >= n {
		d.lineASCII = d.lineASCII[:n]
	} else {
		d.lineASCII = make([]bool, n)
	}
	for li := range d.Lines {
		l := &d.Lines[li]
		if l.Depth > d.MaxDepth {
			d.MaxDepth = l.Depth
		}
		runes, bytesN := 0, 0
		for _, s := range d.segRange(l.SegFirst, l.SegCount) {
			sb := d.SegBytes(s)
			runes += utf8.RuneCount(sb)
			bytesN += len(sb)
		}
		d.lineRunes[li] = int32(runes) // expanded displayed length (cached for LineRuneLen)
		// A line is a uniform byte==column grid exactly when it holds no multi-byte
		// rune: rune count equals byte count. (A lone invalid byte advances one column
		// and one byte in both RuneCount and the renderer's walk, so it stays "grid".)
		// The renderer uses this to find a column's byte offset by arithmetic instead
		// of walking the prefix — O(visible window) rather than O(scroll position).
		d.lineASCII[li] = runes == bytesN
		// A collapsed fold-head can be wider than its expanded head line.
		if l.Fold != NoNode {
			cr := 0
			for _, s := range d.segRange(l.CollFirst, l.CollCount) {
				cr += utf8.RuneCount(d.SegBytes(s))
			}
			if cr > runes {
				runes = cr
			}
		}
		if runes > d.MaxLineRunes {
			d.MaxLineRunes = runes
		}
	}
}
