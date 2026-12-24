package clientgen

import (
	"go/token"
	"strings"
	"unicode"
	"unicode/utf8"
)

// acronyms maps lowercase words to their conventional Go spelling.
var acronyms = map[string]string{
	"api":   "API",
	"ascii": "ASCII",
	"cpu":   "CPU",
	"css":   "CSS",
	"dns":   "DNS",
	"eof":   "EOF",
	"guid":  "GUID",
	"html":  "HTML",
	"http":  "HTTP",
	"https": "HTTPS",
	"id":    "ID",
	"ip":    "IP",
	"json":  "JSON",
	"jwt":   "JWT",
	"mac":   "MAC",
	"oauth": "OAuth",
	"rpc":   "RPC",
	"sha":   "SHA",
	"sql":   "SQL",
	"ssh":   "SSH",
	"tcp":   "TCP",
	"tls":   "TLS",
	"ttl":   "TTL",
	"udp":   "UDP",
	"ui":    "UI",
	"uri":   "URI",
	"url":   "URL",
	"uuid":  "UUID",
	"xml":   "XML",
	"yaml":  "YAML",
}

// GoExported converts s to an exported Go identifier. It splits words on
// separators and case boundaries, applies common acronym spellings, and
// prefixes a digit-leading result with N.
func GoExported(s string) string {
	words := splitWords(s)
	if len(words) == 0 {
		return "Value"
	}

	var b strings.Builder
	for _, word := range words {
		b.WriteString(exportedWord(word))
	}

	out := b.String()
	if out == "" {
		return "Value"
	}
	if r, _ := utf8.DecodeRuneInString(out); unicode.IsDigit(r) {
		out = "N" + out
	}
	return out
}

// GoLocal converts s to a lower camel case Go identifier suitable for a
// method argument or local variable.
func GoLocal(s string) string {
	words := splitWords(s)
	if len(words) == 0 {
		return "value"
	}

	var b strings.Builder
	for i, word := range words {
		if i == 0 {
			b.WriteString(strings.ToLower(word))
			continue
		}
		b.WriteString(exportedWord(word))
	}

	out := b.String()
	if out == "" {
		return "value"
	}
	if r, _ := utf8.DecodeRuneInString(out); unicode.IsDigit(r) {
		out = "v" + out
	}
	if token.Lookup(out).IsKeyword() || predeclared[out] {
		out += "Value"
	}
	return out
}

// predeclared lists names that generated arguments should not shadow.
var predeclared = map[string]bool{
	"any": true, "append": true, "bool": true, "byte": true, "cap": true,
	"clear": true, "close": true, "comparable": true, "complex": true,
	"complex64": true, "complex128": true, "copy": true, "delete": true,
	"error": true, "false": true, "float32": true, "float64": true,
	"imag": true, "int": true, "int8": true, "int16": true, "int32": true,
	"int64": true, "iota": true, "len": true, "make": true, "max": true,
	"min": true, "new": true, "nil": true, "panic": true, "print": true,
	"println": true, "real": true, "recover": true, "rune": true,
	"string": true, "true": true, "uint": true, "uint8": true, "uint16": true,
	"uint32": true, "uint64": true, "uintptr": true,
}

// validPackageName reports whether name can be used as a Go package name.
func validPackageName(name string) bool {
	if name == "" || name == "main" || name == "_" {
		return false
	}
	if !token.IsIdentifier(name) {
		return false
	}
	return !token.Lookup(name).IsKeyword()
}

// splitWords splits s into words. Separators are any non-letter, non-digit
// runes. Case changes also start a new word, including the last capital of an
// acronym that is followed by a lowercase letter: HTTPServer becomes HTTP,
// Server and userID becomes user, ID.
func splitWords(s string) []string {
	runes := []rune(s)
	var words []string
	var current []rune

	flush := func() {
		if len(current) > 0 {
			words = append(words, string(current))
			current = nil
		}
	}

	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}

		if len(current) > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			switch {
			case unicode.IsLower(prev), unicode.IsDigit(prev):
				flush()
			case unicode.IsUpper(prev) && i+1 < len(runes) && unicode.IsLower(runes[i+1]):
				flush()
			}
		}

		current = append(current, r)
	}
	flush()

	return words
}

// exportedWord returns the exported spelling of a single word.
func exportedWord(word string) string {
	if acronym, ok := acronyms[strings.ToLower(word)]; ok {
		return acronym
	}

	r, size := utf8.DecodeRuneInString(word)
	if r == utf8.RuneError && size == 0 {
		return ""
	}
	return string(unicode.ToUpper(r)) + strings.ToLower(word[size:])
}
