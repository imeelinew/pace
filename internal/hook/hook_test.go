package hook

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/imeelinew/pace/internal/store"
)

func TestAgyPostToolMirrorsUpdateSteps(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repoDir := filepath.Join(t.TempDir(), "MyApp")
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PACE_TRACK", "")
	t.Setenv("PACE_SESSION", "")
	t.Setenv("REX_BLOCK", "")

	payload := map[string]any{
		"conversationId": "conv-1",
		"cwd":            repoDir,
		"toolCall": map[string]any{
			"id":   "t1",
			"name": "update_steps",
			"args": map[string]any{
				"steps": []map[string]string{
					{"title": "Inspect schema", "status": "done"},
					{"title": "Implement hook", "status": "in_progress"},
					{"title": "Verify build", "status": "pending"},
				},
			},
		},
	}
	raw, _ := json.Marshal(payload)

	var out bytes.Buffer
	if err := Run(st, []string{"agy", "post-tool"}, bytes.NewReader(raw), &out); err != nil {
		t.Fatalf("hook post-tool error: %v", err)
	}
	if strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("expected {} stdout, got %q", out.String())
	}

	loaded, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	bp, ok := loaded.LookupBinding(repoDir)
	if !ok || bp != "myapp" {
		t.Fatalf("expected git repo auto-bound to myapp, got %q (%v)", bp, ok)
	}
	_, tr := loaded.FindTrack("myapp", "main")
	if tr == nil || len(tr.Todos) != 3 {
		t.Fatalf("expected 3 mirrored todos, got %+v", tr)
	}
	if tr.Todos[0].Status != store.StatusDone || tr.Todos[1].Status != store.StatusDoing || tr.Todos[2].Status != store.StatusTodo {
		t.Fatalf("unexpected mirrored statuses: %+v", tr.Todos)
	}
}

func TestAgyPreInvocationInjectsAndReinjectsAfterCompact(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	artDir := t.TempDir()
	repoDir := filepath.Join(t.TempDir(), "web")
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PACE_TRACK", "")
	t.Setenv("PACE_SESSION", "")
	t.Setenv("REX_BLOCK", "")

	_, err = st.Update(func(s *store.State) error {
		_, err := s.AddTodos("web", "auth", []string{"[~] Add OAuth", "Write tests"}, false, false)
		if err != nil {
			return err
		}
		_, err = s.BindDir(repoDir, "web", "auth")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	call := func(invNum, initSteps int) agyPreInvocationResp {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{
			"conversationId":        "conv-compact",
			"artifactDirectoryPath": artDir,
			"cwd":                   repoDir,
			"invocationNum":         invNum,
			"initialNumSteps":       initSteps,
		})
		var out bytes.Buffer
		if err := Run(st, []string{"agy", "pre-invocation"}, bytes.NewReader(raw), &out); err != nil {
			t.Fatalf("pre-invocation error: %v", err)
		}
		var resp agyPreInvocationResp
		if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
			t.Fatalf("invalid json %q: %v", out.String(), err)
		}
		return resp
	}

	// First turn injects active track
	r1 := call(0, 2)
	if len(r1.InjectSteps) != 1 || !strings.Contains(r1.InjectSteps[0].SystemMessage.SystemMessage, "Add OAuth") {
		t.Fatalf("expected active track injected on turn 1, got %+v", r1)
	}

	// Follow-up invocation inside same turn (invocationNum=1) must be silent
	rMid := call(1, 5)
	if len(rMid.InjectSteps) != 0 {
		t.Fatalf("expected silent on invocationNum=1, got %+v", rMid)
	}

	// Next turn with unchanged state and higher step count -> debounced (no spam)
	r2 := call(0, 12)
	if len(r2.InjectSteps) != 0 {
		t.Fatalf("expected debounced on unchanged turn, got %+v", r2)
	}

	// After /compact, initialNumSteps drops -> MUST re-inject immediately!
	rCompacted := call(0, 3)
	if len(rCompacted.InjectSteps) != 1 || !strings.Contains(rCompacted.InjectSteps[0].SystemMessage.SystemMessage, "Add OAuth") {
		t.Fatalf("expected immediate re-injection after compaction, got %+v", rCompacted)
	}
}

func TestCodexHooksOutputContext(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	nonGit := t.TempDir()
	t.Setenv("PACE_TRACK", "")
	t.Setenv("PACE_SESSION", "block:abc123-0000")

	var out bytes.Buffer
	raw, _ := json.Marshal(map[string]any{"cwd": nonGit})
	if err := Run(st, []string{"codex", "session-start"}, bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "temp/<track>") {
		t.Fatalf("expected temp hint on session-start, got %q", out.String())
	}

	// Seed active temp track for this session and verify post-compact prints it
	_, _ = st.Update(func(s *store.State) error {
		_, err := s.AddTodos(store.TempProject, "nginx-fix", []string{"[~] Reload nginx"}, false, false)
		s.BindSession("block:abc123-0000", "nginx-fix")
		return err
	})

	out.Reset()
	if err := Run(st, []string{"codex", "post-compact"}, bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "[temp/nginx-fix]") || !strings.Contains(out.String(), "Reload nginx") {
		t.Fatalf("expected active temp track on post-compact, got %q", out.String())
	}
}
