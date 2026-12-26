package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nchebili/beatbound/internal/radar"
)

func TestExample(t *testing.T) {
	var out, stderr bytes.Buffer
	args := []string{"-input", "../../examples/weekend.json"}
	if err := run(args, &out, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Day Session (fictional)") || strings.Contains(out.String(), "After Hours (fictional)") {
		t.Fatalf("unexpected demo:\n%s", out.String())
	}
	out.Reset()
	if err := run(append(args, "-json"), &out, &stderr); err != nil {
		t.Fatal(err)
	}
	var plan radar.Plan
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil || len(plan.Stops) != 1 || plan.Score != 5 {
		t.Fatalf("unexpected plan: %+v, %v", plan, err)
	}
}

func TestMissingInput(t *testing.T) {
	var out, stderr bytes.Buffer
	if err := run(nil, &out, &stderr); err == nil {
		t.Fatal("expected missing input error")
	}
}

func TestAgentExample(t *testing.T) {
	var out, stderr bytes.Buffer
	if err := run([]string{"-input", "../../examples/weekend.json", "-agent", "-json"}, &out, &stderr); err != nil {
		t.Fatalf("%v; trace: %s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "Mecatl: call FindEvents") ||
		!strings.Contains(stderr.String(), "Mecatl: call PlanRoute") ||
		!strings.Contains(stderr.String(), "Mecatl: result plan-1 (error=false)") {
		t.Fatalf("no actual tool execution trace: %s", stderr.String())
	}
	var plan radar.Plan
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil || plan.Score != 5 || len(plan.Stops) != 1 {
		t.Fatalf("unexpected plan: %+v, %v", plan, err)
	}
}

func TestPersistAndRefresh(t *testing.T) {
	var out, stderr bytes.Buffer
	dir := t.TempDir() + "/session"
	args := []string{"-session-dir", dir, "-input", "../../examples/weekend.json", "-json"}
	if err := run(args, &out, &stderr); err != nil {
		t.Fatalf("first turn: %v; %s", err, stderr.String())
	}
	out.Reset()
	stderr.Reset()
	args[3] = "../../examples/weekend-refreshed.json"
	if err := run(args, &out, &stderr); err != nil {
		t.Fatalf("resumed turn: %v; %s", err, stderr.String())
	}
	var plan radar.Plan
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil || len(plan.Stops) != 2 || plan.Stops[0].Event.ID != "ny-late" {
		t.Fatalf("unexpected refreshed plan: %+v, %v", plan, err)
	}
	for _, text := range []string{"Resumed saved session", "Removed Day Session (fictional): not in refreshed event input", "Added After Hours (fictional)", "Mecatl: call PlanRoute"} {
		if !strings.Contains(stderr.String(), text) {
			t.Fatalf("missing %q: %s", text, stderr.String())
		}
	}
}

func TestExportRequiresApproval(t *testing.T) {
	dir := t.TempDir()
	sessionDir := filepath.Join(dir, "session")
	path := filepath.Join(dir, "route.ics")
	args := []string{"-input", "../../examples/weekend.json", "-session-dir", sessionDir, "-export", path}
	var out, stderr bytes.Buffer
	if err := runWithInput(args, strings.NewReader("no\n"), &out, &stderr); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("denied call wrote a file: %v", err)
	}
	if !strings.Contains(stderr.String(), "approval requested for ExportItinerary") || !strings.Contains(stderr.String(), "Export declined") {
		t.Fatalf("unexpected denial trace: %s", stderr.String())
	}
	out.Reset()
	stderr.Reset()
	args[1] = "../../examples/weekend-refreshed.json"
	if err := runWithInput(args, strings.NewReader("yes\n"), &out, &stderr); err != nil {
		t.Fatalf("%v: %s", err, stderr.String())
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "DTSTART:20270206T040000Z\r\n") || strings.Count(string(content), "BEGIN:VEVENT\r\n") != 2 {
		t.Fatalf("unexpected export: %s", content)
	}
	if !strings.Contains(stderr.String(), "approval requested for ExportItinerary") || !strings.Contains(stderr.String(), "Resumed saved session") {
		t.Fatalf("unexpected approval trace: %s", stderr.String())
	}
	out.Reset()
	stderr.Reset()
	if err := runWithInput(args, strings.NewReader("yes\n"), &out, &stderr); err == nil {
		t.Fatal("expected existing file rejection")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(content, after) {
		t.Fatal("existing file was modified")
	}
}
