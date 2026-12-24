package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestBadFlagKeepsOutputFile(t *testing.T) {
	out := filepath.Join(t.TempDir(), "keep.json")
	os.WriteFile(out, []byte("old"), 0o644)
	for _, args := range [][]string{
		{"scan", "-f", "../../examples/demo", "-o", "yaml", "--output", out},
		{"impact", "service/web", "-f", "../../examples/demo", "--action", "nuke", "--output", out},
		{"graph", "service/web", "-f", "../../examples/demo", "--direction", "sideways", "--output", out},
		{"graph", "service/no-such-name", "-f", "../../examples/demo", "--output", out},
	} {
		if code := run(args, io.Discard, io.Discard); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
		if b, _ := os.ReadFile(out); string(b) != "old" {
			t.Errorf("%v: output file overwritten: %q", args, b)
		}
	}
}

func TestCheckWritesFileAndExitCode(t *testing.T) {
	out := filepath.Join(t.TempDir(), "check.json")
	code := run([]string{"check", "-A", "-f", "../../examples/demo", "-o", "json", "--output", out}, io.Discard, io.Discard)
	if code != 0 && code != 1 {
		t.Fatalf("exit %d", code)
	}
	if b, _ := os.ReadFile(out); len(b) == 0 {
		t.Fatal("check output file is empty")
	}
}
