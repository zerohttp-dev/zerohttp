package openapi

import (
	"strings"
	"unicode"
)

// deriveOperationID returns a deterministic operation ID for method and path.
// The method is lowercased, literal segments are joined in exported form, and
// path parameters become By<Name>. For example, GET /users/{id} becomes
// getUsersById, and DELETE /files/{path} becomes deleteFilesByPath.
func deriveOperationID(method, path string) string {
	prefix := strings.ToLower(method)

	var b strings.Builder
	b.WriteString(prefix)

	for segment := range strings.SplitSeq(path, "/") {
		if segment == "" {
			continue
		}
		if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
			name := strings.TrimSuffix(segment[1:len(segment)-1], "...")
			if id := exportedIdentifier(name); id != "" {
				b.WriteString("By")
				b.WriteString(id)
			}
			continue
		}
		b.WriteString(exportedIdentifier(segment))
	}

	if b.Len() == len(prefix) {
		b.WriteString("Root")
	}
	return b.String()
}

// exportedIdentifier converts s into an exported identifier fragment. It drops
// characters that cannot appear in an identifier and capitalizes the first
// letter of each word.
func exportedIdentifier(s string) string {
	var b strings.Builder
	upperNext := true
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			upperNext = true
			continue
		}
		if upperNext {
			r = unicode.ToUpper(r)
			upperNext = false
		}
		b.WriteRune(r)
	}
	return b.String()
}
