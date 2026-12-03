package model

import "strconv"

// ItemsSummary renders the collapsed-state count for JSON objects/arrays. It is the
// English default of the root package's Strings.ItemsSummary.
func ItemsSummary(n int) string {
	if n == 1 {
		return "1 item"
	}
	return strconv.Itoa(n) + " items"
}

// ChildrenSummary renders the collapsed-state count for XML/HTML elements. It is the
// English default of the root package's Strings.ChildrenSummary.
func ChildrenSummary(n int) string {
	if n == 1 {
		return "1 child"
	}
	return strconv.Itoa(n) + " children"
}

// Summaries holds the functions a build takes its collapsed-state counts from, one per
// summary kind (see Builder.SetSummaries). A nil field keeps the English default
// (ItemsSummary, ChildrenSummary), so the zero value builds the English texts. The root
// package fills it from its Strings set; this package does not import that one.
type Summaries struct {
	Items    func(n int) string // JSON/JSONC objects and arrays
	Children func(n int) string // XML/HTML elements
}

// summaryFor returns the muted collapsed-state text for a foldable node: the Children
// func for an element, the Items func for every other kind.
func (s Summaries) summaryFor(k Kind, childCount int) string {
	switch k {
	case KindElement:
		if s.Children != nil {
			return s.Children(childCount)
		}
		return ChildrenSummary(childCount)
	default:
		if s.Items != nil {
			return s.Items(childCount)
		}
		return ItemsSummary(childCount)
	}
}
