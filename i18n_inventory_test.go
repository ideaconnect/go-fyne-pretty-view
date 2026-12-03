package prettyview

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// i18nFiles lists every source file TestStringInventoryComplete scans for
// user-facing string literals. A new file that renders UI text (buttons,
// placeholders, dialog text, fold-summary labels, …) belongs in this list —
// otherwise its strings are invisible to the inventory guard below.
var i18nFiles = []string{
	"controls.go",
	"widget_input.go",
	"row.go",
	"localizer.go",
	"internal/model/summary.go",
}

// i18nRow is one row of a docs/I18N.md table: a message key, the literal text
// exactly as it appears in code, and the file that contains it.
type i18nRow struct {
	key, text, file string
}

// TestStringInventoryComplete guards docs/I18N.md against drift in both
// directions:
//   - every string literal in i18nFiles that contains a letter or a
//     non-ASCII rune (the only kind of literal a user could plausibly read)
//     must have a row naming its file;
//   - every row's text must still be a string literal — letters or not — in
//     the file it names, so a stale or renamed row is caught too (the reverse
//     check runs against every literal in the file, not only the collected
//     ones, because rows like ".*" and "0/0" contain no letter themselves).
//
// It does not require one row per occurrence: the same literal (e.g. "json")
// can appear more than once in a file (an option list and a matching
// read-back) and needs only one row.
func TestStringInventoryComplete(t *testing.T) {
	doc, err := os.ReadFile("docs/I18N.md")
	if err != nil {
		t.Fatalf("read docs/I18N.md: %v", err)
	}
	rows := parseI18NTables(string(doc))

	rowsByFile := map[string][]i18nRow{}
	for _, r := range rows {
		rowsByFile[r.file] = append(rowsByFile[r.file], r)
	}

	for _, file := range i18nFiles {
		collected, all := fileStringLiterals(t, file)

		for text := range collected {
			found := false
			for _, r := range rowsByFile[file] {
				if r.text == text {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("docs/I18N.md is missing a row for literal %q in %s", text, file)
			}
		}

		for _, r := range rowsByFile[file] {
			if !all[r.text] {
				t.Errorf("docs/I18N.md row %s %q no longer matches a string literal in %s", r.key, r.text, file)
			}
		}
	}

	// A typo in a row's File column would silently skip both checks above
	// (the row would land under a key nothing scans), so confirm every row
	// names a file this test actually walks.
	known := map[string]bool{}
	for _, f := range i18nFiles {
		known[f] = true
	}
	for _, r := range rows {
		if !known[r.file] {
			t.Errorf("docs/I18N.md row %s %q names file %q, which is not in i18nFiles", r.key, r.text, r.file)
		}
	}
}

// fileStringLiterals parses file with go/parser and returns two sets of its
// string literals' decoded text: collected (contains a letter or a
// non-ASCII rune) and all (every string literal, including punctuation-only
// ones like ".*" or "0/0" — the AST walk reads them as literals regardless of
// what characters they hold; only the "contains a letter" filter above treats
// them differently). Import paths are skipped entirely.
func fileStringLiterals(t *testing.T, file string) (collected, all map[string]bool) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", file, err)
	}
	collected, all = map[string]bool{}, map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if _, ok := n.(*ast.ImportSpec); ok {
			return false // import paths are not UI strings
		}
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatalf("%s: unquote %s: %v", file, lit.Value, err)
		}
		all[s] = true
		for _, r := range s {
			if unicode.IsLetter(r) || r > unicode.MaxASCII {
				collected[s] = true
				break
			}
		}
		return true
	})
	return collected, all
}

// parseI18NTables extracts every "Key | Text | File" data row from every pipe
// table in doc. Text is read verbatim from its backtick-delimited inline code
// span (no markdown escaping/trimming applied): docs/I18N.md is written so
// that the code span IS the literal, character for character, including the
// ellipsis "…" and a leading space (" items").
func parseI18NTables(doc string) []i18nRow {
	var rows []i18nRow
	for _, line := range strings.Split(doc, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := splitTableRow(line)
		if len(cells) != 3 {
			continue
		}
		key, text, file := cells[0], cells[1], cells[2]
		if key == "Key" && text == "Text" && file == "File" {
			continue // header row
		}
		if isTableRuleRow(key) {
			continue // "---|---|---" alignment row
		}
		code, ok := backtickSpan(text)
		if !ok {
			continue // not a data row (e.g. a prose line that happens to start with "|")
		}
		rows = append(rows, i18nRow{key: key, text: code, file: file})
	}
	return rows
}

// splitTableRow splits a pipe-table line into trimmed cells, dropping the
// empty leading/trailing cells the outer "|" delimiters produce.
func splitTableRow(line string) []string {
	parts := strings.Split(line, "|")
	if len(parts) > 0 && strings.TrimSpace(parts[0]) == "" {
		parts = parts[1:]
	}
	if len(parts) > 0 && strings.TrimSpace(parts[len(parts)-1]) == "" {
		parts = parts[:len(parts)-1]
	}
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return parts
}

// isTableRuleRow reports whether cell is a markdown table rule cell such as
// "---" or ":--".
func isTableRuleRow(cell string) bool {
	if cell == "" {
		return false
	}
	for _, r := range cell {
		if r != '-' && r != ':' {
			return false
		}
	}
	return true
}

// backtickSpan returns the content of a single backtick-delimited inline code
// span that spans the whole cell, or ok=false if cell is not exactly one such
// span (so prose cells like a File column's "controls.go" are left alone).
func backtickSpan(cell string) (string, bool) {
	if len(cell) < 2 || cell[0] != '`' || cell[len(cell)-1] != '`' {
		return "", false
	}
	inner := cell[1 : len(cell)-1]
	if strings.Contains(inner, "`") {
		return "", false
	}
	return inner, true
}
