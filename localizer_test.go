package prettyview

import (
	"fmt"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The sample arguments the tests call a Strings' func fields with. A func(int) string
// field is called with every value of intSamples: 1 (a summary's singular row), a plural
// count, and a byte limit for the picker errors.
var (
	intSamples        = []int{1, 7, 1048576}
	matchCountSamples = []struct {
		active, total int
		capped        bool
	}{
		// In the order of each file's MatchCount rows in docs/I18N.md: uncapped, capped, no match.
		{2, 5, false},
		{2, 5, true},
		{0, 0, false},
	}
)

// i18nSeamTables reads docs/I18N.md and returns the rows of its chrome, summary and
// keep-literal tables, told apart by the "## " heading each table sits under.
func i18nSeamTables(t *testing.T) (chrome, summary, keepLiteral []i18nRow) {
	t.Helper()
	doc, err := os.ReadFile("docs/I18N.md")
	if err != nil {
		t.Fatalf("read docs/I18N.md: %v", err)
	}
	headings := []struct {
		prefix string
		dst    *[]i18nRow
	}{
		{"## chrome", &chrome},
		{"## summary", &summary},
		{"## keep literal", &keepLiteral},
	}
	var cur *[]i18nRow
	var section strings.Builder
	flush := func() {
		if cur != nil {
			*cur = append(*cur, parseI18NTables(section.String())...)
		}
		section.Reset()
	}
	for _, line := range strings.Split(string(doc), "\n") {
		if strings.HasPrefix(line, "## ") {
			flush()
			cur = nil
			for _, h := range headings {
				if strings.HasPrefix(line, h.prefix) {
					cur = h.dst
				}
			}
			continue
		}
		section.WriteString(line)
		section.WriteByte('\n')
	}
	flush()
	if len(chrome) == 0 || len(summary) == 0 || len(keepLiteral) == 0 {
		t.Fatalf("docs/I18N.md: found %d chrome, %d summary and %d keep-literal rows; a heading was renamed?",
			len(chrome), len(summary), len(keepLiteral))
	}
	return chrome, summary, keepLiteral
}

// groupRowsByFile groups rows by their File column, keeping the table order inside each file.
func groupRowsByFile(rows []i18nRow) (files []string, byFile map[string][]i18nRow) {
	byFile = map[string][]i18nRow{}
	for _, r := range rows {
		if _, seen := byFile[r.file]; !seen {
			files = append(files, r.file)
		}
		byFile[r.file] = append(byFile[r.file], r)
	}
	return files, byFile
}

// TestDefaultStringsEnglish checks DefaultStrings against docs/I18N.md instead of a second
// typed copy of the texts: every key of the chrome and summary tables has a field, every
// field has a key there (a keep-literal key is not a seam key), and each default matches
// every row of its key, in every file that row names.
func TestDefaultStringsEnglish(t *testing.T) {
	chrome, summary, keepLiteral := i18nSeamTables(t)
	rowsByKey := map[string][]i18nRow{}
	isSummary := map[string]bool{}
	for _, r := range chrome {
		rowsByKey[r.key] = append(rowsByKey[r.key], r)
	}
	for _, r := range summary {
		rowsByKey[r.key] = append(rowsByKey[r.key], r)
		isSummary[r.key] = true
	}
	keep := map[string]bool{}
	for _, r := range keepLiteral {
		keep[r.key] = true
	}

	d := reflect.ValueOf(DefaultStrings())
	fields := map[string]bool{}
	for i := 0; i < d.NumField(); i++ {
		name := d.Type().Field(i).Name
		fields[name] = true
		rows, ok := rowsByKey[name]
		switch {
		case !ok && keep[name]:
			t.Errorf("Strings.%s is a keep-literal key of docs/I18N.md; the seam takes only the chrome and summary keys", name)
			continue
		case !ok:
			t.Errorf("Strings.%s has no key in docs/I18N.md's chrome or summary table", name)
			continue
		case d.Field(i).IsZero():
			t.Errorf("DefaultStrings().%s is zero", name)
			continue
		}

		switch fn := d.Field(i).Interface().(type) {
		case string:
			for _, r := range rows {
				if fn != r.text {
					t.Errorf("DefaultStrings().%s = %q, want %q (its row for %s)", name, fn, r.text, r.file)
				}
			}
		case func(int) string:
			if isSummary[name] {
				checkSummaryDefault(t, name, fn, rows)
				continue
			}
			for _, r := range rows {
				for _, n := range intSamples {
					if got, want := fn(n), fmt.Sprintf(r.text, n); got != want {
						t.Errorf("DefaultStrings().%s(%d) = %q, want %q (its row for %s)", name, n, got, want, r.file)
					}
				}
			}
		case func(int, int, bool) string:
			checkMatchCountDefault(t, name, fn, rows)
		default:
			t.Errorf("Strings.%s has type %s, which this test cannot check against docs/I18N.md", name, d.Field(i).Type())
		}
	}
	for key := range rowsByKey {
		if !fields[key] {
			t.Errorf("docs/I18N.md key %s has no field in Strings", key)
		}
	}
}

// checkSummaryDefault checks a summary func against its rows in each file: the first row is
// the singular text (n = 1), the second the suffix that follows the count of a plural.
func checkSummaryDefault(t *testing.T, name string, fn func(int) string, rows []i18nRow) {
	t.Helper()
	files, byFile := groupRowsByFile(rows)
	for _, file := range files {
		fr := byFile[file]
		if len(fr) != 2 {
			t.Errorf("docs/I18N.md has %d %s rows for %s, want 2 (singular, plural suffix)", len(fr), name, file)
			continue
		}
		if got := fn(1); got != fr[0].text {
			t.Errorf("DefaultStrings().%s(1) = %q, want %q (its singular row for %s)", name, got, fr[0].text, file)
		}
		n := intSamples[1]
		if got, want := fn(n), strconv.Itoa(n)+fr[1].text; got != want {
			t.Errorf("DefaultStrings().%s(%d) = %q, want %q (its suffix row for %s)", name, n, got, want, file)
		}
	}
}

// checkMatchCountDefault checks the match-counter func against its rows in each file,
// pairing them in table order with matchCountSamples. A row without a verb is the text
// itself; a row with verbs is filled with the sample's active and total.
func checkMatchCountDefault(t *testing.T, name string, fn func(int, int, bool) string, rows []i18nRow) {
	t.Helper()
	files, byFile := groupRowsByFile(rows)
	for _, file := range files {
		fr := byFile[file]
		if len(fr) != len(matchCountSamples) {
			t.Errorf("docs/I18N.md has %d %s rows for %s, want %d (uncapped, capped, no match)",
				len(fr), name, file, len(matchCountSamples))
			continue
		}
		for i, s := range matchCountSamples {
			want := fr[i].text
			if strings.Contains(want, "%") {
				want = fmt.Sprintf(want, s.active, s.total)
			}
			if got := fn(s.active, s.total, s.capped); got != want {
				t.Errorf("DefaultStrings().%s(%d, %d, %t) = %q, want %q (its row %q for %s)",
					name, s.active, s.total, s.capped, got, want, fr[i].text, file)
			}
		}
	}
}

// renderStrings flattens s into one text per field and sample argument: "Field" for a string
// field, "Field(args)" for a func field called with the sample arguments. A nil func renders
// as "<nil>", so comparing two renderings compares what the sets would show.
func renderStrings(t *testing.T, s Strings) map[string]string {
	t.Helper()
	out := map[string]string{}
	v := reflect.ValueOf(s)
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		switch fn := v.Field(i).Interface().(type) {
		case string:
			out[name] = fn
		case func(int) string:
			for _, n := range intSamples {
				key := fmt.Sprintf("%s(%d)", name, n)
				out[key] = "<nil>"
				if fn != nil {
					out[key] = fn(n)
				}
			}
		case func(int, int, bool) string:
			for _, m := range matchCountSamples {
				key := fmt.Sprintf("%s(%d, %d, %t)", name, m.active, m.total, m.capped)
				out[key] = "<nil>"
				if fn != nil {
					out[key] = fn(m.active, m.total, m.capped)
				}
			}
		default:
			t.Fatalf("Strings.%s has type %s, which renderStrings does not know", name, v.Field(i).Type())
		}
	}
	return out
}

// markedStrings returns a Strings whose named fields (every field when none is named) carry
// marker texts that start with prefix, and whose other fields are zero.
func markedStrings(t *testing.T, prefix string, only ...string) Strings {
	t.Helper()
	var s Strings
	v := reflect.ValueOf(&s).Elem()
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		if len(only) > 0 && !containsString(only, name) {
			continue
		}
		var marker any
		switch v.Field(i).Interface().(type) {
		case string:
			marker = prefix + name
		case func(int) string:
			marker = func(n int) string { return prefix + name + " " + strconv.Itoa(n) }
		case func(int, int, bool) string:
			marker = func(a, b int, c bool) string { return fmt.Sprintf("%s%s %d %d %t", prefix, name, a, b, c) }
		default:
			t.Fatalf("Strings.%s has type %s, which markedStrings does not know", name, v.Field(i).Type())
		}
		v.Field(i).Set(reflect.ValueOf(marker))
	}
	return s
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// englishExcept returns DefaultStrings with the named fields taken from from.
func englishExcept(from Strings, fields ...string) Strings {
	out := DefaultStrings()
	dst, src := reflect.ValueOf(&out).Elem(), reflect.ValueOf(from)
	for _, f := range fields {
		dst.FieldByName(f).Set(src.FieldByName(f))
	}
	return out
}

// assertStrings fails for every field and sample argument where got shows a different text
// than want.
func assertStrings(t *testing.T, label string, got, want Strings) {
	t.Helper()
	g, w := renderStrings(t, got), renderStrings(t, want)
	keys := make([]string, 0, len(w))
	for k := range w {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if g[k] != w[k] {
			t.Errorf("%s: %s = %q, want %q", label, k, g[k], w[k])
		}
	}
}

// TestLocalizerFallsBackToEnglish: a set with one field filled resolves every other field,
// func fields included, to its English default and keeps the filled one; an empty set
// resolves to English throughout.
func TestLocalizerFallsBackToEnglish(t *testing.T) {
	assertStrings(t, "Strings{}.resolve()", Strings{}.resolve(), DefaultStrings())

	st := reflect.TypeOf(Strings{})
	for i := 0; i < st.NumField(); i++ {
		name := st.Field(i).Name
		t.Run(name, func(t *testing.T) {
			s := markedStrings(t, "pl:", name)
			assertStrings(t, "resolve() of a set with only "+name, s.resolve(), englishExcept(s, name))
		})
	}
}

// TestWithLocalizerSetsActiveStrings: no control reads the seam yet (#52), so this asserts
// the active set the controls and summaries will read. Without the option it is the English
// default; WithLocalizer replaces it, with English for the fields it leaves zero; and a later
// WithLocalizer replaces an earlier one instead of merging with it.
func TestWithLocalizerSetsActiveStrings(t *testing.T) {
	assertStrings(t, "New()", New().activeStrings(), DefaultStrings())

	a := markedStrings(t, "a:", "OpenFile", "MatchCount", "ChildrenSummary")
	assertStrings(t, "New(WithLocalizer(a))", New(WithLocalizer(a)).activeStrings(),
		englishExcept(a, "OpenFile", "MatchCount", "ChildrenSummary"))

	b := markedStrings(t, "b:", "ExpandAll", "FileTooLarge")
	assertStrings(t, "New(WithLocalizer(a), WithLocalizer(b))", New(WithLocalizer(a), WithLocalizer(b)).activeStrings(),
		englishExcept(b, "ExpandAll", "FileTooLarge"))
}

// TestSetLocalizerSwapsAtRuntime: SetLocalizer replaces the active set of a built widget.
// After a full set a and a partial set b, the widget shows b, English where b is zero, and
// none of a's text; SetLocalizer(Strings{}) returns to English. Every registered hook runs
// once per call, after the new set is stored.
func TestSetLocalizerSwapsAtRuntime(t *testing.T) {
	pv := New()
	var seen []Strings
	calls := 0
	pv.addOnLocalizerChangedHook(func() { seen = append(seen, pv.activeStrings()) })
	pv.addOnLocalizerChangedHook(func() { calls++ })

	a := markedStrings(t, "a:")
	pv.SetLocalizer(a)
	assertStrings(t, "after SetLocalizer(a)", pv.activeStrings(), a)

	b := markedStrings(t, "b:", "SearchPlaceholder", "ItemsSummary")
	pv.SetLocalizer(b)
	want := englishExcept(b, "SearchPlaceholder", "ItemsSummary")
	assertStrings(t, "after SetLocalizer(b)", pv.activeStrings(), want)
	for k, text := range renderStrings(t, pv.activeStrings()) {
		if strings.HasPrefix(text, "a:") {
			t.Errorf("after SetLocalizer(b): %s = %q is the previous localizer's text", k, text)
		}
	}

	pv.SetLocalizer(Strings{})
	assertStrings(t, "after SetLocalizer(Strings{})", pv.activeStrings(), DefaultStrings())

	if calls != 3 || len(seen) != 3 {
		t.Fatalf("hooks ran %d and %d times for 3 SetLocalizer calls, want 3 each", len(seen), calls)
	}
	assertStrings(t, "the first hook call", seen[0], a)
	assertStrings(t, "the second hook call", seen[1], want)
	assertStrings(t, "the third hook call", seen[2], DefaultStrings())
}
