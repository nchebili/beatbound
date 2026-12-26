package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nchebili/beatbound/internal/radar"
)

func TestWatchRetainsPlanThroughIncompleteSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.json")
	first, err := os.ReadFile("../../examples/weekend.json")
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile("../../examples/weekend-refreshed.json")
	if err != nil {
		t.Fatal(err)
	}
	var w inputWatcher
	var out, stderr bytes.Buffer
	count := 0
	refresh := func(input radar.Input) error {
		count++
		return planAndPrint(context.Background(), input, true, filepath.Join(dir, "session"), "", false, strings.NewReader(""), &out, &stderr)
	}
	save := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := w.step(path, &stderr, refresh); err != nil {
			t.Fatal(err)
		}
	}
	save(first)
	save(first) // unchanged input does not create another turn
	save([]byte("{"))
	save([]byte("{")) // same bad snapshot should not spam stderr
	save(first)       // editor restored original plan
	if count != 1 || strings.Count(stderr.String(), "Input not ready") != 1 {
		t.Fatalf("count=%d, trace=%s", count, stderr.String())
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := w.step(path, &stderr, refresh); err != nil {
		t.Fatal(err)
	}
	save(second)
	if count != 2 || !strings.Contains(out.String(), "After Hours (fictional)") ||
		!strings.Contains(stderr.String(), "Removed Day Session") || !strings.Contains(stderr.String(), "Resumed saved session") {
		t.Fatalf("count=%d, output=%s, trace=%s", count, out.String(), stderr.String())
	}
}

func TestWatchStopsOnRefreshError(t *testing.T) {
	var w inputWatcher
	failure := errors.New("storage failed")
	err := w.step("../../examples/weekend.json", io.Discard, func(radar.Input) error { return failure })
	if !errors.Is(err, failure) || w.hasGood {
		t.Fatalf("unexpected state: %+v, %v", w, err)
	}
}

func TestWatchCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	err := watchInput(ctx, "../../examples/weekend.json", time.Hour, io.Discard, func(radar.Input) error {
		calls++
		cancel()
		return nil
	})
	if err != nil || calls != 1 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestWatchFlags(t *testing.T) {
	for _, args := range [][]string{
		{"-watch", "1s"},
		{"-watch", "1ms", "-session-dir", t.TempDir()},
		{"-watch", "1s", "-session-dir", t.TempDir(), "-export", "route.ics"},
		{"-watch", "1s", "-session-dir", t.TempDir(), "-json"},
	} {
		if err := run(append([]string{"-input", "../../examples/weekend.json"}, args...), io.Discard, io.Discard); err == nil {
			t.Fatalf("expected invalid flags: %v", args)
		}
	}
}
