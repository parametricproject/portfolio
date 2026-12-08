package core

import (
	"testing"
	"time"
)

func TestRecurrenceCivilTime(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		start, rule, want string
		anchor            int
	}{
		{"2028-01-31", "monthly", "2028-02-29", 31}, {"2028-02-29", "monthly", "2028-03-31", 31},
		{"2028-02-29", "yearly", "2029-02-28", 29}, {"2031-02-28", "yearly", "2032-02-29", 29},
		{"2026-03-07", "daily", "2026-03-08", 7}, {"2026-10-31", "weekly", "2026-11-07", 31},
	} {
		start, err := time.ParseInLocation("2006-01-02 15:04", tc.start+" 09:00", loc)
		if err != nil {
			t.Fatal(err)
		}
		got := NextOccurrence(start, tc.rule, tc.anchor).Format("2006-01-02 15:04")
		if got != tc.want+" 09:00" {
			t.Fatal(tc, got)
		}
	}
}
