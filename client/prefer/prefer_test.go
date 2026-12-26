package prefer

import (
	"math"
	"testing"
	"time"
)

func TestHeader(t *testing.T) {
	tests := []struct {
		name string
		pref Preferences
		want string
	}{
		{name: "empty"},
		{name: "respond async", pref: Preferences{RespondAsync: true}, want: "respond-async"},
		{name: "wait", pref: Preferences{HasWait: true, Wait: 1500 * time.Millisecond}, want: "wait=2"},
		{name: "zero wait", pref: Preferences{HasWait: true}, want: "wait=0"},
		{
			name: "max wait",
			pref: Preferences{HasWait: true, Wait: time.Duration(math.MaxInt64)},
			want: "wait=9223372037",
		},
		{
			name: "all",
			pref: Preferences{
				RespondAsync: true,
				HasWait:      true,
				Wait:         10 * time.Second,
				Handling:     HandlingStrict,
				Return:       ReturnMinimal,
			},
			want: "respond-async, wait=10, handling=strict, return=minimal",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.pref.Header()
			if err != nil {
				t.Fatalf("Header() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("Header() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHeaderErrors(t *testing.T) {
	tests := []Preferences{
		{HasWait: true, Wait: -time.Second},
		{Handling: "sometimes"},
		{Return: "everything"},
	}
	for _, pref := range tests {
		if _, err := pref.Header(); err == nil {
			t.Fatalf("Header(%+v) error = nil", pref)
		}
	}
}

func TestParse(t *testing.T) {
	got := Parse("respond-async, wait=15, handling=LENIENT, return=representation, unknown=x, retry=bad")
	want := Preferences{
		RespondAsync: true,
		Wait:         15 * time.Second,
		HasWait:      true,
		Handling:     HandlingLenient,
		Return:       ReturnRepresentation,
	}
	if got != want {
		t.Fatalf("Parse() = %+v, want %+v", got, want)
	}
	if got := Parse("respond-async=yes, wait=-1, handling=other"); got != (Preferences{}) {
		t.Fatalf("Parse(invalid) = %+v", got)
	}
	if got := Parse("wait=9223372038"); got != (Preferences{}) {
		t.Fatalf("Parse(overflow) = %+v", got)
	}
	if got := Parse(`wait="10", respond-async; foo="a,b"`); !got.HasWait ||
		got.Wait != 10*time.Second || !got.RespondAsync {
		t.Fatalf("Parse(quoted) = %+v", got)
	}
	max, err := (Preferences{HasWait: true, Wait: time.Duration(math.MaxInt64)}).Header()
	if err != nil {
		t.Fatal(err)
	}
	if got := Parse(max); !got.HasWait || got.Wait != time.Duration(math.MaxInt64) {
		t.Fatalf("Parse(max wait) = %+v", got)
	}
}
