package engine

// File is one generated file returned by a language backend.
type File struct {
	Path         string
	Data         []byte
	OnlyIfAbsent bool
}
