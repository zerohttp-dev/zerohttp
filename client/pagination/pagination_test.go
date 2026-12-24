package pagination

import (
	"errors"
	"net/http"
	"testing"
)

func headers(values map[string]string) http.Header {
	h := make(http.Header, len(values))
	for name, value := range values {
		h.Set(name, value)
	}
	return h
}

func TestFromHeader(t *testing.T) {
	h := headers(map[string]string{
		HeaderXTotal:      "95",
		HeaderXTotalPages: "5",
		HeaderXPage:       "3",
		HeaderXPerPage:    "20",
		HeaderXPrevPage:   "2",
		HeaderXNextPage:   "4",
	})
	info, err := FromHeader(h)
	if err != nil {
		t.Fatalf("FromHeader() error = %v", err)
	}
	want := Info{
		Total: 95, TotalPages: 5, Page: 3, PerPage: 20,
		PrevPage: 2, NextPage: 4, HasPrev: true, HasNext: true,
	}
	if info != want {
		t.Fatalf("FromHeader() = %+v, want %+v", info, want)
	}
}

func TestFromHeaderDerivesNavigation(t *testing.T) {
	info, err := FromHeader(headers(map[string]string{
		HeaderXTotal:      "10",
		HeaderXTotalPages: "2",
		HeaderXPage:       "2",
		HeaderXPerPage:    "5",
	}))
	if err != nil {
		t.Fatalf("FromHeader() error = %v", err)
	}
	if !info.HasPrev || info.PrevPage != 1 {
		t.Fatalf("previous page = %+v", info)
	}
	if info.HasNext || info.NextPage != 0 {
		t.Fatalf("next page = %+v", info)
	}

	first, err := FromHeader(headers(map[string]string{
		HeaderXTotal:      "10",
		HeaderXTotalPages: "2",
		HeaderXPage:       "1",
		HeaderXPerPage:    "5",
	}))
	if err != nil {
		t.Fatalf("FromHeader() error = %v", err)
	}
	if first.HasPrev {
		t.Fatalf("first page has a previous page: %+v", first)
	}
	if !first.HasNext || first.NextPage != 2 {
		t.Fatalf("next page = %+v", first)
	}
}

func TestFromHeaderErrors(t *testing.T) {
	tests := []struct {
		name string
		h    http.Header
		want error
	}{
		{name: "nil", h: nil, want: ErrNotPaginated},
		{name: "empty", h: http.Header{}, want: ErrNotPaginated},
		{
			name: "missing core",
			h:    headers(map[string]string{HeaderXTotal: "1"}),
			want: ErrNotPaginated,
		},
		{
			name: "invalid total",
			h: headers(map[string]string{
				HeaderXTotal: "many", HeaderXTotalPages: "1",
				HeaderXPage: "1", HeaderXPerPage: "25",
			}),
		},
		{
			name: "invalid prev",
			h: headers(map[string]string{
				HeaderXTotal: "1", HeaderXTotalPages: "1",
				HeaderXPage: "1", HeaderXPerPage: "25", HeaderXPrevPage: "x",
			}),
		},
		{
			name: "invalid next",
			h: headers(map[string]string{
				HeaderXTotal: "1", HeaderXTotalPages: "1",
				HeaderXPage: "1", HeaderXPerPage: "25", HeaderXNextPage: "x",
			}),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := FromHeader(tt.h)
			if err == nil {
				t.Fatal("FromHeader() error = nil")
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("FromHeader() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestInfoNext(t *testing.T) {
	tests := []struct {
		name string
		info Info
		page int
		ok   bool
	}{
		{name: "next", info: Info{Page: 1, NextPage: 2, TotalPages: 3, HasNext: true}, page: 2, ok: true},
		{name: "last", info: Info{Page: 3, TotalPages: 3}},
		{name: "backwards", info: Info{Page: 2, NextPage: 2, TotalPages: 3, HasNext: true}},
		{name: "past last", info: Info{Page: 2, NextPage: 4, TotalPages: 3, HasNext: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page, ok := tt.info.Next()
			if page != tt.page || ok != tt.ok {
				t.Fatalf("Next() = %d, %v, want %d, %v", page, ok, tt.page, tt.ok)
			}
		})
	}
}

func TestCollect(t *testing.T) {
	pages := func(yield func([]int, error) bool) {
		if !yield([]int{1, 2}, nil) {
			return
		}
		if !yield([]int{3}, nil) {
			return
		}
		yield([]int{4, 5}, nil)
	}
	got, err := Collect(pages)
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	want := []int{1, 2, 3, 4, 5}
	if len(got) != len(want) {
		t.Fatalf("Collect() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Collect() = %v, want %v", got, want)
		}
	}
}

func TestCollectNamedPage(t *testing.T) {
	type page []string
	pages := func(yield func(page, error) bool) {
		if !yield(page{"a"}, nil) {
			return
		}
		yield(page{"b"}, nil)
	}
	got, err := Collect(pages)
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("Collect() = %v", got)
	}
}

func TestCollectErrorKeepsItems(t *testing.T) {
	boom := errors.New("boom")
	pages := func(yield func([]int, error) bool) {
		if !yield([]int{1}, nil) {
			return
		}
		yield(nil, boom)
	}
	got, err := Collect(pages)
	if !errors.Is(err, boom) {
		t.Fatalf("Collect() error = %v", err)
	}
	if len(got) != 1 || got[0] != 1 {
		t.Fatalf("Collect() = %v", got)
	}
}
