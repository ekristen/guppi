package forgeapi

import "strings"

// FirstLine is a comment's first non-blank line, trimmed: what the pipeline's
// artifacts are recognized by.
func FirstLine(body string) string {
	b := strings.TrimSpace(body)
	if b == "" {
		return ""
	}
	line, _, _ := strings.Cut(b, "\n")
	return strings.TrimSpace(line)
}
