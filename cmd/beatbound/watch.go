package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"time"

	"github.com/nchebili/beatbound/internal/radar"
)

// inputWatcher remembers the last successful input separately from a bad
// snapshot. An editor saving incomplete JSON must not destroy the last plan.
type inputWatcher struct {
	lastGood    [32]byte
	hasGood     bool
	lastProblem string
}

func (w *inputWatcher) step(path string, errOut io.Writer, refresh func(radar.Input) error) error {
	data, err := readInputBytes(path)
	if err != nil {
		w.problem(errOut, err)
		return nil
	}
	hash := sha256.Sum256(data)
	if w.hasGood && hash == w.lastGood {
		w.lastProblem = ""
		return nil
	}
	input, err := parseInput(data)
	if err != nil {
		w.problem(errOut, err)
		return nil
	}
	w.lastProblem = ""
	if err := refresh(input); err != nil {
		// An engine or storage failure might leave an unfinished session. Stop
		// rather than blindly reopening or replaying a partially completed turn.
		return fmt.Errorf("refresh planning session: %w", err)
	}
	w.lastGood, w.hasGood = hash, true
	return nil
}

func (w *inputWatcher) problem(errOut io.Writer, err error) {
	if msg := err.Error(); msg != w.lastProblem {
		fmt.Fprintf(errOut, "Input not ready; keeping the last completed plan: %s\n", msg)
		w.lastProblem = msg
	}
}

func watchInput(ctx context.Context, path string, interval time.Duration, errOut io.Writer, refresh func(radar.Input) error) error {
	var w inputWatcher
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return nil
		}
		if err := w.step(path, errOut, refresh); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
