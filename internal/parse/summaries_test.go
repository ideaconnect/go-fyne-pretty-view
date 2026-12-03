package parse

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"

	"github.com/ideaconnect/go-fyne-pretty-view/v2/internal/model"
)

// summaryFixtures are structured documents whose fold heads cover both summary kinds:
// JSON/JSONC objects and arrays with 0, 1, 2 and 3 children, nested containers, and
// XML/HTML elements with one and several child nodes.
var summaryFixtures = []struct {
	name          string
	src           string
	format        Format
	collapseDepth int
}{
	{"json", `{"info":{"title":"Tiny","version":"1.0"},"list":[1,2,3],"one":{"x":1},"empty":{},"nested":{"arr":[[1],[2,3]],"o":{"p":{"q":1}}}}`, FormatJSON, 0},
	{"json-depth-2", `{"info":{"title":"Tiny","version":"1.0"},"list":[1,2,3],"one":{"x":1},"empty":{},"nested":{"arr":[[1],[2,3]],"o":{"p":{"q":1}}}}`, FormatJSON, 2},
	{"jsonc", "{\n  // a comment\n  \"a\": [1, 2], /* block */\n  \"b\": {\"c\": 1},\n}", FormatJSONC, 0},
	{"xml", `<?xml version="1.0"?><root a="1"><one><x/></one><two><x/><y>t</y></two><!-- c --><three>a<b/>c</three></root>`, FormatXML, 0},
	{"html", `<html><body><div><p>one</p><p>two</p></div><ul><li>a</li></ul></body></html>`, FormatHTML, 0},
}

// arenaFingerprint hashes everything a build writes into the arenas: the format, Aux, and
// the Nodes, Lines and Segs records byte for byte.
func arenaFingerprint(t *testing.T, d *model.Document) string {
	t.Helper()
	var buf bytes.Buffer
	for _, v := range []any{d.Format, d.Nodes, d.Lines, d.Segs} {
		if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
			t.Fatalf("encoding the arenas: %v", err)
		}
	}
	buf.Write(d.Aux)
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:])
}

// mainFingerprints are the arena fingerprints main (6e70d2a) builds for summaryFixtures,
// before the build took its summary texts from a Summaries set.
var mainFingerprints = map[string]string{
	"json":         "82d3b6d4311a706bc519b49ea2bfb48249cb43927b7b01f99d2ff06dba630c0a",
	"json-depth-2": "6ace68530aae48854ba8aaa02e0f3f64a60d9b2d73379d6658a822613d4383d1",
	"jsonc":        "aed1c1f76ca629c8e59965632af6018a463573fce0d1c536cb2a76a66642eb0a",
	"xml":          "7246a2f9b69435a8eb5a20853b4bdca7e4512572596918ad9eee52c76abb189f",
	"html":         "93655665d2c0ca6b29cddf6b0790fac9e723bcd59e5738f7f3c0d09792c61cb5",
}

// TestSummaryDefaultUnchanged: the default build (Parse, which sets no Summaries) writes
// exactly the arenas main wrote, for objects, arrays and elements. So does the display
// path given the English funcs, which is what the widget passes without a localizer
// (DefaultStrings' summary funcs are model.ItemsSummary and model.ChildrenSummary).
func TestSummaryDefaultUnchanged(t *testing.T) {
	english := model.Summaries{Items: model.ItemsSummary, Children: model.ChildrenSummary}
	for _, fx := range summaryFixtures {
		builds := map[string]*model.Document{
			"Parse":                             Parse([]byte(fx.src), fx.format, fx.collapseDepth),
			"ParseWithColorizer, English funcs": ParseWithColorizer([]byte(fx.src), fx.format, fx.collapseDepth, 4, nil, english),
		}
		for name, d := range builds {
			if d.Format != fx.format {
				t.Fatalf("%s %s: built as format %v, want %v (the fixture fell back)", name, fx.name, d.Format, fx.format)
			}
			if got := arenaFingerprint(t, d); got != mainFingerprints[fx.name] {
				t.Errorf("%s %s: arena fingerprint %s, want main's %s", name, fx.name, got, mainFingerprints[fx.name])
			}
		}
	}
}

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

// collapsedHeads lists the collapsed rendering of every fold head, in line order.
func collapsedHeads(d *model.Document) []string {
	var out []string
	for li := range d.Lines {
		if d.Lines[li].Fold != model.NoNode {
			out = append(out, segsString(d, d.CollapsedSegs(int32(li))))
		}
	}
	return out
}

// TestParseWithColorizerSummaries: the display path writes every fold head with the given
// funcs, with or without a host colorizer: the Items func for objects and arrays, the
// Children func for elements, each with its form for 1, 2, 21 (and the outer containers'
// counts).
func TestParseWithColorizerSummaries(t *testing.T) {
	faux := model.Summaries{Items: fauxPlural("I"), Children: fauxPlural("C")}
	host := func(dst []model.ColorSpan, _ []byte) []model.ColorSpan { return dst }
	cases := []struct {
		name   string
		src    string
		format Format
		want   []string
	}{
		{"json", pluralJSON, FormatJSON, []string{
			`{ I-many 6 }`, `"o1": { I-one },`, `"o2": { I-many 2 },`, `"o21": { I-few 21 },`,
			`"a1": [ I-one ],`, `"a2": [ I-many 2 ],`, `"a21": [ I-few 21 ]`,
		}},
		{"xml", pluralXML, FormatXML, []string{
			`<r> C-many 3 </r>`, `<one> C-one </one>`, `<two> C-many 2 </two>`, `<t21> C-few 21 </t21>`,
		}},
	}
	for _, c := range cases {
		for colorizer, d := range map[string]*model.Document{
			"no colorizer":         ParseWithColorizer([]byte(c.src), c.format, 0, 4, nil, faux),
			"host colorizer, auto": ParseWithColorizer([]byte(c.src), FormatAuto, 0, 4, host, faux),
		} {
			if got := collapsedHeads(d); strings.Join(got, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("%s, %s: collapsed heads\n%s\nwant\n%s", c.name, colorizer, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		}
	}
}

// TestParseSummaryPanicShowsRawText: a summary func that panics is caught by Parse's
// recover (#86), so the panic never reaches the host: the document is the source as raw
// text. This is the behavior the Strings doc warns about; there is no recover of its own.
func TestParseSummaryPanicShowsRawText(t *testing.T) {
	boom := model.Summaries{Items: func(int) string { panic("host summary") }}
	src := `{"a":{"b":1}}`
	d := ParseWithColorizer([]byte(src), FormatJSON, 0, 4, nil, boom)
	if d.Format != FormatRaw || len(collapsedHeads(d)) != 0 {
		t.Fatalf("after a panicking summary func: format %v with %d fold heads, want raw text without folds", d.Format, len(collapsedHeads(d)))
	}
	if got := segsString(d, d.LineSegs(0)); got != src {
		t.Errorf("raw line 0 = %q, want the source %q", got, src)
	}
}
