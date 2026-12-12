package youtrack

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/JtheGunner/ticktack/internal/sink"
)

func TestNoResponseIsUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	client, err := New(srv.URL, "test-token")
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = client.FindByMarker(context.Background(), "ABC-1", "[ticktack:x]")
	if err == nil || errors.Is(err, sink.ErrUnreachable) {
		t.Fatalf("an answered request is reachable, err = %v", err)
	}

	srv.Close()
	_, _, err = client.FindByMarker(context.Background(), "ABC-1", "[ticktack:x]")
	if !errors.Is(err, sink.ErrUnreachable) {
		t.Fatalf("err = %v", err)
	}
}

// A request the caller cancelled is an interruption, not an unreachable server.
func TestCancelledRequestIsNotUnreachable(t *testing.T) {
	client := newTestClient(t, http.NotFoundHandler())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err := client.FindByMarker(ctx, "ABC-1", "[ticktack:x]")
	if !errors.Is(err, context.Canceled) || errors.Is(err, sink.ErrUnreachable) {
		t.Fatalf("err = %v", err)
	}
}
