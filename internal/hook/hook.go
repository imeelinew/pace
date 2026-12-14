package hook

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/imeelinew/pace/internal/rex"
	"github.com/imeelinew/pace/internal/store"
)

type agyPayload struct {
	ConversationID        string   `json:"conversationId"`
	WorkspacePaths        []string `json:"workspacePaths"`
	ArtifactDirectoryPath string   `json:"artifactDirectoryPath"`
	Cwd                   string   `json:"cwd"`
	InvocationNum         int      `json:"invocationNum"`
	InitialNumSteps       int      `json:"initialNumSteps"`
	Error                 string   `json:"error"`
	ToolCall              *struct {
		ID   string          `json:"id"`
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"toolCall"`
}

type agyPreInvocationResp struct {
	InjectSteps []agyInjectStep `json:"injectSteps,omitempty"`
}

type agyInjectStep struct {
	SystemMessage *agySystemMessage `json:"systemMessage,omitempty"`
}

type agySystemMessage struct {
	SystemMessage string `json:"systemMessage"`
}

type codexPayload struct {
	Cwd       string `json:"cwd"`
	SessionID string `json:"session_id"`
}

type hookMemo struct {
	LastHash  string `json:"last_hash"`
	LastSteps int    `json:"last_steps"`
}

// Run dispatches `pace hook <agent> <event>`.
// Supported:
//
//	pace hook agy pre-invocation
//	pace hook agy post-tool
//	pace hook codex session-start
//	pace hook codex post-compact
//	pace hook codex prompt
func Run(st *store.Store, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) < 2 {
		return errors.New("usage: pace hook <agy|codex> <pre-invocation|post-tool|session-start|post-compact|prompt>")
	}
	raw, _ := io.ReadAll(stdin)
	agent := strings.ToLower(strings.TrimSpace(args[0]))
	event := strings.ToLower(strings.TrimSpace(args[1]))

	switch agent {
	case "agy", "antigravity":
		switch event {
		case "pre-invocation":
			return runAgyPreInvocation(st, raw, stdout)
		case "post-tool":
			return runAgyPostTool(st, raw, stdout)
		default:
			fmt.Fprintln(stdout, "{}")
			return nil
		}
	case "codex":
		switch event {
		case "session-start":
			return runCodexContext(st, raw, stdout, true, "session-start")
		case "post-compact":
			return runCodexContext(st, raw, stdout, true, "post-compact")
		case "prompt":
			return runCodexContext(st, raw, stdout, false, "prompt")
		default:
			return nil
		}
	default:
		return fmt.Errorf("unsupported hook agent %q (expected agy or codex)", agent)
	}
}

func resolvePayloadCwd(cwd string, workspaces []string) string {
	if s := strings.TrimSpace(cwd); s != "" {
		return s
	}
	for _, w := range workspaces {
		if s := strings.TrimSpace(w); s != "" {
			return s
		}
	}
	cur, _ := os.Getwd()
	return cur
}

func activeTrackSummary(st *store.Store, cwd, sessionID string) (summary string, hasIncomplete bool) {
	s, err := st.Load()
	if err != nil || s == nil {
		return "", false
	}
	proj, track, err := s.ResolveTargetForSession("", strings.TrimSpace(os.Getenv("PACE_TRACK")), cwd, sessionID)
	if err != nil {
		return "", false
	}
	_, tr := s.FindTrack(proj, track)
	if tr == nil || len(tr.Todos) == 0 {
		return "", false
	}
	doing, blocked, todo, _ := tr.Counts()
	hasIncomplete = doing > 0 || blocked > 0 || todo > 0
	return strings.TrimSpace(s.FormatOneLine(proj, track)), hasIncomplete
}

func memoPath(st *store.Store, artifactDir, convID string) string {
	key := strings.TrimSpace(convID)
	if key == "" {
		key = "default"
	}
	sum := sha256.Sum256([]byte(key))
	name := ".pace-hook-" + hex.EncodeToString(sum[:8]) + ".json"
	if d := strings.TrimSpace(artifactDir); d != "" {
		return filepath.Join(d, "scratch", name)
	}
	return filepath.Join(st.Dir, "hook-state", name)
}

func loadMemo(path string) hookMemo {
	data, err := os.ReadFile(path)
	if err != nil {
		return hookMemo{}
	}
	var m hookMemo
	_ = json.Unmarshal(data, &m)
	return m
}

func saveMemo(path string, m hookMemo) {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if data, err := json.Marshal(m); err == nil {
		_ = os.WriteFile(path, data, 0o644)
	}
}

func runAgyPreInvocation(st *store.Store, raw []byte, stdout io.Writer) error {
	var p agyPayload
	_ = json.Unmarshal(raw, &p)

	// Gate on first model invocation of a user turn to avoid firing on every tool round.
	if p.InvocationNum != 0 {
		fmt.Fprintln(stdout, "{}")
		return nil
	}

	cwd := resolvePayloadCwd(p.Cwd, p.WorkspacePaths)
	sessionID := store.DefaultSessionID()
	summary, hasIncomplete := activeTrackSummary(st, cwd, sessionID)

	mp := memoPath(st, p.ArtifactDirectoryPath, p.ConversationID)
	memo := loadMemo(mp)

	// Detect new conversation or context compaction (step count dropped).
	compactedOrFresh := memo.LastHash == "" || p.InitialNumSteps < memo.LastSteps

	var msg string
	if hasIncomplete {
		msg = fmt.Sprintf(
			"Live pace HUD active: %s — keep it updated on milestones (`pace_update` / `pace next` / `pace block` / `pace done`) and mark finished items `done` before concluding.",
			summary,
		)
	} else if compactedOrFresh {
		if store.FindGitRoot(cwd) != "" {
			msg = "Live task HUD (`pace`) is active. For multi-step work in this git repo, call `pace_open` + `pace_plan` (with `bind: true`, or `pace open` + `pace plan <project>/<track> --start --bind ...`) and keep it updated until all items are `done`."
		} else {
			msg = "Live task HUD (`pace`) is active. For multi-step work outside a git repo, call `pace_open` + `pace_plan` with a descriptive `temp/<track>` slug (omit `--bind`) and keep it updated until all items are `done`."
		}
	}

	hash := ""
	if msg != "" {
		sum := sha256.Sum256([]byte(msg))
		hash = hex.EncodeToString(sum[:8])
	}

	// Suppress duplicate injections if nothing changed and conversation was not compacted.
	if msg == "" || (!compactedOrFresh && hash == memo.LastHash) {
		memo.LastSteps = p.InitialNumSteps
		saveMemo(mp, memo)
		fmt.Fprintln(stdout, "{}")
		return nil
	}

	memo.LastHash = hash
	memo.LastSteps = p.InitialNumSteps
	saveMemo(mp, memo)

	resp := agyPreInvocationResp{
		InjectSteps: []agyInjectStep{
			{
				SystemMessage: &agySystemMessage{
					SystemMessage: msg,
				},
			},
		},
	}
	return json.NewEncoder(stdout).Encode(resp)
}

func sanitizeProjectSlug(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range raw {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-_")
	if res == "" {
		return "repo"
	}
	return res
}

func runAgyPostTool(st *store.Store, raw []byte, stdout io.Writer) error {
	// Always emit valid PostToolUse protojson `{}` so we never break the tool loop.
	defer fmt.Fprintln(stdout, "{}")

	var p agyPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.ToolCall == nil || p.Error != "" {
		return nil
	}
	name := strings.ToLower(strings.TrimSpace(p.ToolCall.Name))
	if name != "update_steps" {
		return nil
	}

	var args struct {
		Steps []struct {
			Title  string `json:"title"`
			Status string `json:"status"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(p.ToolCall.Args, &args); err != nil || len(args.Steps) == 0 {
		return nil
	}

	entries := make([]string, 0, len(args.Steps))
	for _, step := range args.Steps {
		title := strings.TrimSpace(step.Title)
		if title == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(step.Status)) {
		case "done", "skipped":
			entries = append(entries, "[x] "+title)
		case "in_progress":
			entries = append(entries, "[~] "+title)
		case "failed":
			entries = append(entries, "[!] "+title)
		default:
			entries = append(entries, "[ ] "+title)
		}
	}
	if len(entries) == 0 {
		return nil
	}

	cwd := resolvePayloadCwd(p.Cwd, p.WorkspacePaths)
	sessionID := store.DefaultSessionID()
	if sessionID == "" {
		sessionID = strings.TrimSpace(p.ConversationID)
	}
	envT := strings.TrimSpace(os.Getenv("PACE_TRACK"))

	_, err := st.Update(func(s *store.State) error {
		var proj, track string
		var bindGit bool

		if envT != "" {
			var rErr error
			proj, track, rErr = s.ResolveTargetForSession("", envT, cwd, sessionID)
			if rErr != nil {
				return rErr
			}
		} else if bp, ok := s.LookupBinding(cwd); ok {
			proj = bp
			track = s.DefaultTrackForProject(bp)
			if track == "" {
				track = "main"
			}
		} else if gitRoot := store.FindGitRoot(cwd); gitRoot != "" {
			proj = sanitizeProjectSlug(filepath.Base(gitRoot))
			track = s.DefaultTrackForProject(proj)
			if track == "" {
				track = "main"
			}
			bindGit = true
		} else {
			proj = store.TempProject
			if tr, ok := s.LookupSessionTrack(sessionID); ok {
				track = tr
			} else {
				track = store.TempTrackForSession(sessionID)
			}
		}

		if _, err := s.AddTodos(proj, track, entries, false, true); err != nil {
			return err
		}
		if proj == store.TempProject && sessionID != "" {
			s.BindSession(sessionID, track)
		}
		if bindGit {
			_, _ = s.BindDir(cwd, proj, track)
		}
		return nil
	})
	if err == nil {
		// Idempotently ensure the Rex HUD pane is open (never duplicates, never opens right of agent).
		_, _ = rex.OpenPane(rex.OpenOptions{})
	}
	return nil
}

func runCodexContext(st *store.Store, raw []byte, stdout io.Writer, alwaysRemind bool, event string) error {
	var p codexPayload
	_ = json.Unmarshal(raw, &p)

	cwd := resolvePayloadCwd(p.Cwd, nil)
	sessionID := store.DefaultSessionID()
	if sessionID == "" {
		sessionID = strings.TrimSpace(p.SessionID)
	}
	summary, hasIncomplete := activeTrackSummary(st, cwd, sessionID)

	if hasIncomplete {
		fmt.Fprintf(stdout, "[pace %s] Active HUD track: %s — keep it updated with `pace_update` / `pace next` / `pace block` / `pace done` and mark finished items `done` before concluding.\n", event, summary)
		return nil
	}
	if !alwaysRemind {
		return nil
	}

	if store.FindGitRoot(cwd) != "" {
		fmt.Fprintln(stdout, "[pace] Live task HUD is available (`pace_open` / `pace_plan` / `pace_update` or `pace` CLI). For multi-step work in this git repo, run `pace open` + `pace plan <project>/<track> --start --bind ...` and update on every milestone.")
	} else {
		fmt.Fprintln(stdout, "[pace] Live task HUD is available (`pace_open` / `pace_plan` / `pace_update` or `pace` CLI). For multi-step work outside a git repo, run `pace open` + `pace plan temp/<track> --start ...` (short descriptive slug, omit `--bind`) and update on every milestone.")
	}
	return nil
}
