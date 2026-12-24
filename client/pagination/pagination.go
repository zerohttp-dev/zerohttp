// Package pagination reads the pagination response headers written by the
// zerohttp pagination package and iterates generated client pages.
//
// Generated clients expose a Pagination method on result types for operations
// whose responses declare the standard pagination headers. For list
// operations that also take page query parameters, the generator adds a Pages
// method that follows the reported next page:
//
//	users, err := pagination.Collect(c.ListUsersPages(ctx, params))
//
// The caller's params are never modified.
package pagination

import (
	"errors"
	"fmt"
	"iter"
	"net/http"
	"strconv"
)

// Pagination response header names.
const (
	HeaderXTotal      = "X-Total"
	HeaderXTotalPages = "X-Total-Pages"
	HeaderXPage       = "X-Page"
	HeaderXPerPage    = "X-Per-Page"
	HeaderXPrevPage   = "X-Prev-Page"
	HeaderXNextPage   = "X-Next-Page"
	HeaderLink        = "Link"
)

// ErrNotPaginated reports that a response does not carry the core pagination
// headers.
var ErrNotPaginated = errors.New("pagination: response does not carry pagination headers")

// Info describes the pagination state of a response.
type Info struct {
	Total      int
	TotalPages int
	Page       int
	PerPage    int
	PrevPage   int
	NextPage   int
	HasPrev    bool
	HasNext    bool
}

// FromHeader parses the core zerohttp pagination headers from h. The optional
// previous and next page headers fill PrevPage and NextPage; when they are
// absent, HasPrev and HasNext are derived from Page and TotalPages.
//
// FromHeader returns an error wrapping [ErrNotPaginated] when a core header is
// missing, and a parse error when a header value is invalid.
func FromHeader(h http.Header) (Info, error) {
	if h == nil {
		return Info{}, ErrNotPaginated
	}

	var info Info
	core := []struct {
		name string
		dst  *int
	}{
		{HeaderXTotal, &info.Total},
		{HeaderXTotalPages, &info.TotalPages},
		{HeaderXPage, &info.Page},
		{HeaderXPerPage, &info.PerPage},
	}
	for _, header := range core {
		value := h.Get(header.name)
		if value == "" {
			return Info{}, fmt.Errorf("%w: missing %s", ErrNotPaginated, header.name)
		}
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return Info{}, fmt.Errorf("pagination: invalid %s header %q: %w", header.name, value, err)
		}
		*header.dst = parsed
	}

	if value := h.Get(HeaderXPrevPage); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return Info{}, fmt.Errorf("pagination: invalid %s header %q: %w", HeaderXPrevPage, value, err)
		}
		info.PrevPage = parsed
		info.HasPrev = true
	} else if info.Page > 1 {
		info.PrevPage = info.Page - 1
		info.HasPrev = true
	}

	if value := h.Get(HeaderXNextPage); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return Info{}, fmt.Errorf("pagination: invalid %s header %q: %w", HeaderXNextPage, value, err)
		}
		info.NextPage = parsed
		info.HasNext = true
	} else if info.Page < info.TotalPages {
		info.NextPage = info.Page + 1
		info.HasNext = true
	}

	return info, nil
}

// Next reports the page number to request next. It returns false when the
// response does not advertise a next page or the advertised page would not
// advance beyond the current page.
func (i Info) Next() (int, bool) {
	if !i.HasNext || i.NextPage <= i.Page {
		return 0, false
	}
	if i.TotalPages > 0 && i.NextPage > i.TotalPages {
		return 0, false
	}
	return i.NextPage, true
}

// Collect reads every page from pages and appends its items. When a page
// fails, Collect returns the items collected so far together with the error.
func Collect[S ~[]E, E any](pages iter.Seq2[S, error]) ([]E, error) {
	var items []E
	for page, err := range pages {
		if err != nil {
			return items, err
		}
		items = append(items, page...)
	}
	return items, nil
}
