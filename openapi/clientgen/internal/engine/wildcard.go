package engine

// IsStatusWildcard reports whether a response status is a range such as 4XX.
func IsStatusWildcard(code string) bool {
	return len(code) == 3 && code[1] == 'X' && code[2] == 'X'
}
