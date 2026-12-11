package provider

import (
	"regexp"
	"strings"
)

var (
	markdownLink = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	markdownCode = regexp.MustCompile("`([^`]*)`")
)

// plain is the plain-text Description for a MarkdownDescription: a link keeps its text and URL,
// and a code span loses its backticks. Terraform shows Description in the CLI and editors; the
// Registry docs show MarkdownDescription.
func plain(markdown string) string {
	text := markdownLink.ReplaceAllString(markdown, "$1 ($2)")
	text = markdownCode.ReplaceAllString(text, "$1")
	return strings.Join(strings.Fields(text), " ")
}
