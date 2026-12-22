package web

import (
	"slices"
	"testing"
	"time"

	"jidoka/internal/services/status"
)

// A long name stays in its column, whole and in lines, and its lane grows
// so that nothing touches the next one.
func TestPlanLongNames(t *testing.T) {
	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	v := ui{locale: "en", zone: time.UTC, now: day}.plan(status.Timetable{
		Day: day, Now: day, Zone: time.UTC,
		Lanes: []status.Lane{{Name: "Backup"}, {Name: "Immich albums from shoot folders"}, {Name: "Backup"}},
	})

	if v.H != planTop+3*planRow+planNameLine+planBottom {
		t.Errorf("height = %d", v.H)
	}

	bottom := px(planTop)
	for i, want := range [][]string{{"Backup"}, {"Immich albums from shoot ", "folders"}, {"Backup"}} {
		l := v.Lanes[i]
		var got []string
		for _, line := range l.Name {
			got = append(got, line.Text)
		}
		if !slices.Equal(got, want) {
			t.Errorf("lane %d: name = %q", i, got)
		}
		if l.Name[0].Y <= bottom || l.StateY <= l.Name[len(l.Name)-1].Y {
			t.Errorf("lane %d: overlaps: %+v below %s", i, l, bottom)
		}
		bottom = l.StateY
	}

	if short := v.Lanes[0]; short.Name[0].Y != short.Y-planNameDrop || short.StateY != short.Y+planStateDrop {
		t.Errorf("a short name moved: %+v", short)
	}
}

func TestWrap(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{"", []string{""}},
		{"12345678", []string{"12345678"}},
		{"1234 678", []string{"1234 678"}},
		{"1234 6789", []string{"1234 ", "6789"}},
		{"äöüß äöü", []string{"äöüß äöü"}},
		{"a 1234567890 b", []string{"a ", "12345678", "90 b"}},
		{"re-building", []string{"re-", "building"}},
		{"a - bcdefgh", []string{"a - ", "bcdefgh"}},
	}
	for _, c := range cases {
		if got := wrap(c.text, 8); !slices.Equal(got, c.want) {
			t.Errorf("wrap(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}
