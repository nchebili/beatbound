package main

import (
	"bytes"
	"encoding/json"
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
