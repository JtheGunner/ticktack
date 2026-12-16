package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/JtheGunner/ticktack/internal/event"
)

// The age limit can differ per source, so every source that confirmed the
// carried context is carried with it, back to where the context changed.
func TestCarriedContextReturnsTheLastConfirmationOfEverySource(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	base := time.Date(2026, 3, 1, 20, 0, 0, 0, time.UTC)
	add := func(minutes int, source, repo string) {
		t.Helper()
		e := event.Event{At: base.Add(time.Duration(minutes) * time.Minute), Kind: event.KindContext, Source: source, Repo: repo, Branch: "main"}
		if err := s.Append(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	add(0, "title", "/r/a") // before the context changed
	add(10, "git", "/r/b")
	add(20, "git", "/r/a")
	add(30, "git", "/r/a")
	add(40, "shell", "/r/a")
	add(50, "shell", "/r/a")

	got, err := s.CarriedContext(ctx, base.Add(4*time.Hour), CarrySources{Manual: "manual", AppHint: "title"})
	if err != nil {
		t.Fatal(err)
	}
	var carried []string
	for _, e := range got {
		carried = append(carried, e.Source+" "+e.At.Sub(base).String())
	}
	want := []string{"git 30m0s", "shell 50m0s"}
	if !slices.Equal(carried, want) {
		t.Errorf("carried = %v, want %v", carried, want)
	}
}
