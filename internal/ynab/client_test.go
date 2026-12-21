package ynab

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(t *testing.T, h http.HandlerFunc) string {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	reached := false
	other := serve(t, func(http.ResponseWriter, *http.Request) { reached = true })
	api := serve(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other, http.StatusTemporaryRedirect) })
	c := New("secret", api, "test", false)
	if _, err := c.Plans(context.Background()); err == nil {
		t.Error("a redirect was accepted as an answer")
	}
	if _, err := c.DeleteTransaction(context.Background(), "p", "t"); err == nil {
		t.Error("a redirected edit was reported as done")
	}
	if reached {
		t.Error("the client followed a redirect to another host")
	}
}

func TestReadOnlySendsNothing(t *testing.T) {
	sent := 0
	c := New("secret", serve(t, func(http.ResponseWriter, *http.Request) { sent++ }), "test", true)
	ctx, f := context.Background(), map[string]any{}
	_, e1 := c.Assign(ctx, "p", "2026-12-01", "c", 1)
	_, e2 := c.CreateTransaction(ctx, "p", f)
	_, e3 := c.UpdateTransaction(ctx, "p", "t", f)
	_, e4 := c.DeleteTransaction(ctx, "p", "t")
	_, e5 := c.CreateScheduled(ctx, "p", f)
	_, e6 := c.UpdateScheduled(ctx, "p", "s", f)
	_, e7 := c.DeleteScheduled(ctx, "p", "s")
	for i, err := range []error{e1, e2, e3, e4, e5, e6, e7} {
		if !errors.Is(err, ErrReadOnly) {
			t.Errorf("edit %d: error = %v", i+1, err)
		}
	}
	if sent != 0 {
		t.Errorf("%d requests were sent in read-only mode", sent)
	}
}

func TestErrors(t *testing.T) {
	for status, want := range map[int]string{401: "rejected the access token", 429: "200 requests per hour", 404: "gone fishing"} {
		api := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			w.Write([]byte(`{"error":{"id":"x","name":"x","detail":"gone fishing"}}`))
		})
		_, err := New("secret", api, "test", false).Plans(context.Background())
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("HTTP %d: error = %v; want one containing %q", status, err, want)
		}
	}
}

func TestLostEditResponseIsReported(t *testing.T) {
	api := serve(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<html>")) })
	_, err := New("secret", api, "test", false).DeleteTransaction(context.Background(), "p", "t")
	if err == nil || !strings.Contains(err.Error(), "may or may not have been saved") {
		t.Errorf("error = %v", err)
	}
}
