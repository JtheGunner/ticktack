package auto

import (
	"reflect"
	"testing"
	"time"

	"cloud.google.com/go/civil"

	"github.com/JtheGunner/ticktack/internal/config"
	"github.com/JtheGunner/ticktack/internal/resolver"
	"github.com/JtheGunner/ticktack/internal/sessionizer"
)

func TestSelectAboveMaxDay(t *testing.T) {
	// 180 minutes in total, a third of them without a ticket.
	items := []sessionizer.DayItem{
		{Ticket: "ABC-1", Minutes: 60},
		{Ticket: "ABC-2", Minutes: 60},
		{Ticket: "", Minutes: 60},
	}
	tierOf := func(string) (resolver.Tier, bool) { return resolver.TierExplicit, true }
	tests := []struct {
		name       string
		maxDay     time.Duration
		capMinutes int
		want       bool
	}{
		{"not set", 0, 0, false},
		{"below the limit", 4 * time.Hour, 0, false},
		{"exactly the limit", 3 * time.Hour, 0, false},
		{"one second below the total", 3*time.Hour - time.Second, 0, true},
		{"above the limit", 2 * time.Hour, 0, true},
		{"above the limit and the daily cap", 2 * time.Hour, 60, true},
		{"above the daily cap only", 4 * time.Hour, 60, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sel, above := SelectAboveMaxDay(items, tierOf, tt.capMinutes, tt.maxDay)
			if above != tt.want {
				t.Fatalf("above = %v, want %v", above, tt.want)
			}
			if !above {
				return
			}
			if len(sel.Book) != 0 || len(sel.Skipped) != len(items) || sel.CapExceeded {
				t.Fatalf("selection = %+v, want every item skipped and only the own limit set", sel)
			}
			if sel.MaxDay != tt.maxDay || sel.TotalMinutes != 180 {
				t.Errorf("limit %v, total %d", sel.MaxDay, sel.TotalMinutes)
			}
			for _, e := range sel.Skipped {
				if e.Reason != ReasonOverMaxDay {
					t.Errorf("reason = %q", e.Reason)
				}
			}
		})
	}
}

func TestAutopilotDaysAreCompletedDaysOldestFirst(t *testing.T) {
	today := civil.Date{Year: 2026, Month: 3, Day: 2}
	tests := []struct {
		name     string
		lookback int
		want     []civil.Date
	}{
		{"one day is yesterday", 1, []civil.Date{{Year: 2026, Month: 3, Day: 1}}},
		{"three days cross a month boundary", 3, []civil.Date{
			{Year: 2026, Month: 2, Day: 27}, {Year: 2026, Month: 2, Day: 28}, {Year: 2026, Month: 3, Day: 1},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := AutopilotDays(today, tt.lookback)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("days = %v, want %v", got, tt.want)
			}
			for _, d := range got {
				if !Completed(d, today) {
					t.Errorf("%v is not completed", d)
				}
			}
		})
	}
}

func TestCompletedExcludesTodayAndTheFuture(t *testing.T) {
	today := civil.Date{Year: 2026, Month: 1, Day: 5}
	if Completed(today, today) || Completed(today.AddDays(1), today) || !Completed(today.AddDays(-1), today) {
		t.Fatal("only days before today are completed")
	}
}

func TestLookbackDaysFallsBackToTheDefaultOutsideTheRange(t *testing.T) {
	tests := []struct{ in, want int }{
		{0, 7}, {-3, 7}, {32, 7}, {1, 1}, {31, 31}, {14, 14},
	}
	for _, tt := range tests {
		if got := LookbackDays(config.Auto{AutopilotLookbackDays: tt.in}); got != tt.want {
			t.Errorf("LookbackDays(%d) = %d, want %d", tt.in, got, tt.want)
		}
	}
}
