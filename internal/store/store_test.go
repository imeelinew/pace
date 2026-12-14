package store

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestStoreLifecycleAndConcurrency(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	// Mixed-state plan initialization
	_, err = st.Update(func(s *State) error {
		added, err := s.AddTodos("kit", "settings-redesign", []string{
			"[x] Design",
			"[~] Build",
			"[!] Deploy",
			"Ship",
		}, true, false)
		if err != nil {
			return err
		}
		if len(added) != 4 ||
			added[0].Status != StatusDone ||
			added[1].Status != StatusDoing ||
			added[2].Status != StatusBlocked ||
			added[3].Status != StatusTodo {
			t.Fatalf("unexpected mixed-state added: %+v", added)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("plan update: %v", err)
	}

	// Block with reason, then clear reason when unblocked
	_, err = st.Update(func(s *State) error {
		blocked, err := s.BlockTodos("kit", "settings-redesign", []int{3}, "等待发布窗口")
		if err != nil {
			return err
		}
		if len(blocked) != 1 || blocked[0].Reason != "等待发布窗口" {
			t.Fatalf("unexpected blocked: %+v", blocked)
		}
		oneLine := s.FormatOneLine("kit", "settings-redesign")
		if !strings.Contains(oneLine, "doing #2 Build") || !strings.Contains(oneLine, "blocked #3 Deploy (等待发布窗口)") || !strings.Contains(oneLine, "next #4 Ship") {
			t.Fatalf("unexpected oneLine: %q", oneLine)
		}
		changed, _, err := s.SetStatus("kit", "settings-redesign", []int{3}, StatusDoing, false)
		if err != nil {
			return err
		}
		if changed[0].Reason != "" {
			t.Fatalf("expected reason cleared on unblock, got %q", changed[0].Reason)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("block/unblock: %v", err)
	}

	// AdvanceNext completes doing items (#2 and #3) and starts #4
	_, err = st.Update(func(s *State) error {
		comp, started, err := s.AdvanceNext("kit", "settings-redesign")
		if err != nil {
			return err
		}
		if len(comp) != 2 {
			t.Fatalf("expected 2 completed, got %+v", comp)
		}
		if started == nil || started.ID != 4 {
			t.Fatalf("expected #4 started, got %+v", started)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("advance: %v", err)
	}

	// Git-root project-level auto-binding from a nested subdirectory
	repoRoot := filepath.Join(dir, "repo")
	subDir := filepath.Join(repoRoot, "pkg", "sub")
	if err := os.MkdirAll(filepath.Join(repoRoot, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = st.Update(func(s *State) error {
		bound, err := s.BindDir(subDir, "work", "api-v1")
		if err != nil {
			return err
		}
		if bound != repoRoot {
			t.Fatalf("expected bound to git root %q, got %q", repoRoot, bound)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}

	loaded, err := st.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	proj, tr, err := loaded.ResolveTarget("", "", repoRoot)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if proj != "work" || tr != "api-v1" {
		t.Fatalf("expected work/api-v1, got %s/%s", proj, tr)
	}

	// Concurrent writes with flock
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := st.Update(func(s *State) error {
				_, err := s.AddTodos("work", "api-v1", []string{"Concurrent item"}, false, false)
				return err
			})
			if err != nil {
				t.Errorf("concurrent add: %v", err)
			}
		}()
	}
	wg.Wait()

	final, err := st.Load()
	if err != nil {
		t.Fatalf("final load: %v", err)
	}
	_, apiTrack := final.FindTrack("work", "api-v1")
	if apiTrack == nil || len(apiTrack.Todos) != 12 {
		t.Fatalf("expected 12 concurrent todos, got %+v", apiTrack)
	}
}

func TestResolveTargetDefaultsUnboundToTemp(t *testing.T) {
	s := NewEmptyState()
	repoRoot := filepath.Join(t.TempDir(), "repo-kit")
	subDir := filepath.Join(repoRoot, "sub")
	if err := os.MkdirAll(filepath.Join(repoRoot, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _ = s.AddTodos("kit", "v1", []string{"[~] Repo task"}, true, false)
	if _, err := s.BindDir(repoRoot, "kit", "v1"); err != nil {
		t.Fatalf("bind git repo: %v", err)
	}

	// Non-git directory cannot be bound (--bind requires a git repository)
	nonGitDir := t.TempDir()
	if _, err := s.BindDir(nonGitDir, "scratch", "v1"); err == nil {
		t.Fatalf("expected BindDir outside a git repo to fail")
	}

	// Bound git directory resolves to bound project
	proj, tr, err := s.ResolveTarget("", "", subDir)
	if err != nil || proj != "kit" || tr != "v1" {
		t.Fatalf("expected kit/v1 for bound git dir, got %s/%s (err=%v)", proj, tr, err)
	}

	// Unbound directory NEVER bleeds into kit; defaults to temp/default without sessionID
	proj, tr, err = s.ResolveTarget("", "", nonGitDir)
	if err != nil || proj != TempProject || tr != TempTrack {
		t.Fatalf("expected %s/%s for unbound dir, got %s/%s (err=%v)", TempProject, TempTrack, proj, tr, err)
	}

	// Independent sessions in non-git dir resolve to distinct temp tracks
	projA, trA, err := s.ResolveTargetForSession("", "", nonGitDir, "block:aaaaaa-1111")
	if err != nil || projA != TempProject || trA != "s-aaaaaa" {
		t.Fatalf("expected temp/s-aaaaaa for session A, got %s/%s (err=%v)", projA, trA, err)
	}
	projB, trB, err := s.ResolveTargetForSession("", "", nonGitDir, "block:bbbbbb-2222")
	if err != nil || projB != TempProject || trB != "s-bbbbbb" {
		t.Fatalf("expected temp/s-bbbbbb for session B, got %s/%s (err=%v)", projB, trB, err)
	}
	s.BindSession("block:aaaaaa-1111", "ops-fix")
	projA, trA, err = s.ResolveTargetForSession("", "", nonGitDir, "block:aaaaaa-1111")
	if err != nil || projA != TempProject || trA != "ops-fix" {
		t.Fatalf("expected bound session A track temp/ops-fix, got %s/%s (err=%v)", projA, trA, err)
	}
	// Session B remains completely unaffected
	projB, trB, err = s.ResolveTargetForSession("", "", nonGitDir, "block:bbbbbb-2222")
	if err != nil || projB != TempProject || trB != "s-bbbbbb" {
		t.Fatalf("expected session B still temp/s-bbbbbb, got %s/%s (err=%v)", projB, trB, err)
	}

	// Single-name target in unbound directory maps under temp
	proj, tr, err = s.ResolveTarget("quick-fix", "", nonGitDir)
	if err != nil || proj != TempProject || tr != "quick-fix" {
		t.Fatalf("expected %s/quick-fix, got %s/%s (err=%v)", TempProject, proj, tr, err)
	}

	// Once temp has an active track, unbound directory without sessionID follows temp's active track
	_, _ = s.AddTodos(TempProject, "quick-fix", []string{"Check logs"}, true, false)
	proj, tr, err = s.ResolveTarget("", "", nonGitDir)
	if err != nil || proj != TempProject || tr != "quick-fix" {
		t.Fatalf("expected %s/quick-fix, got %s/%s (err=%v)", TempProject, proj, tr, err)
	}
}
