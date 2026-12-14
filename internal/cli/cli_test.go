package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/imeelinew/pace/internal/store"
)

func TestCLIFlow(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repoDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repoDir)
	t.Setenv("PACE_SESSION", "")
	t.Setenv("REX_BLOCK", "")

	run := func(args ...string) string {
		t.Helper()
		var out, errBuf bytes.Buffer
		code := Run(st, args, &out, &errBuf)
		if code != 0 {
			t.Fatalf("pace %v failed (%d): %s", args, code, errBuf.String())
		}
		return out.String()
	}

	// Mixed-state plan prints 1-line summary by default and binds git repo root to kit
	out := run("plan", "kit/settings-redesign", "--bind", "[x] Build store", "[~] Build CLI", "Build TUI")
	if strings.Count(strings.TrimSpace(out), "\n") != 0 {
		t.Fatalf("expected 1-line write output, got:\n%s", out)
	}
	if !strings.Contains(out, "1/3 done") || !strings.Contains(out, "doing #2 Build CLI") || !strings.Contains(out, "next #3 Build TUI") {
		t.Fatalf("unexpected plan output:\n%s", out)
	}

	// Block with optional reason
	out = run("block", "3", "等待设计确认")
	if !strings.Contains(out, "blocked #3 Build TUI (等待设计确认)") {
		t.Fatalf("unexpected block output:\n%s", out)
	}

	// Verbose flag prints full snapshot
	out = run("add", "Write docs", "-v")
	if !strings.Contains(out, "▲ #3 Build TUI (等待设计确认)") || !strings.Contains(out, "○ #4 Write docs") {
		t.Fatalf("unexpected verbose add output:\n%s", out)
	}

	// Next advances #2 -> done, #4 -> doing (#3 stays blocked!)
	out = run("next")
	if !strings.Contains(out, "2/4 done") || !strings.Contains(out, "doing #4 Write docs") || !strings.Contains(out, "blocked #3") {
		t.Fatalf("unexpected next output:\n%s", out)
	}

	// Unblocking #3 clears reason
	out = run("doing", "3", "-v")
	if strings.Contains(out, "等待设计确认") || !strings.Contains(out, "● #3 Build TUI") {
		t.Fatalf("expected reason cleared on doing, got:\n%s", out)
	}

	// Status shows full list
	out = run("status")
	if !strings.Contains(out, "[kit/settings-redesign] 2/4 done") {
		t.Fatalf("unexpected status output:\n%s", out)
	}

	// List all
	out = run("ls")
	if !strings.Contains(out, "kit/") || !strings.Contains(out, "settings-redesign") {
		t.Fatalf("unexpected ls output:\n%s", out)
	}

	// Switching to a non-git directory routes independently per session under temp/
	unboundDir := t.TempDir()
	t.Chdir(unboundDir)
	t.Setenv("PACE_SESSION", "block:111111-aaaa")
	out = run("plan", "--start", "Session A task")
	if !strings.Contains(out, "[temp/s-111111]") || !strings.Contains(out, "doing #1 Session A task") {
		t.Fatalf("expected session A to route to temp/s-111111, got:\n%s", out)
	}

	t.Setenv("PACE_SESSION", "block:222222-bbbb")
	out = run("plan", "--start", "Session B task")
	if !strings.Contains(out, "[temp/s-222222]") || !strings.Contains(out, "doing #1 Session B task") {
		t.Fatalf("expected session B to route to temp/s-222222, got:\n%s", out)
	}

	// --bind outside a git repo fails cleanly
	var bindOut, bindErr bytes.Buffer
	if code := Run(st, []string{"plan", "foo/bar", "--bind", "Nope"}, &bindOut, &bindErr); code == 0 {
		t.Fatalf("expected --bind outside git repo to fail, stdout=%s", bindOut.String())
	}
}
