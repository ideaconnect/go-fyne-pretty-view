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

// summaryFor returns the muted collapsed-state text for a foldable node.
func summaryFor(k Kind, childCount int) string {
	switch k {
	case KindElement:
		return ChildrenSummary(childCount)
	default:
		return ItemsSummary(childCount)
	}
}
