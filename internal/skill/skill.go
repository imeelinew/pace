package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const SkillName = "pace"

const SkillMarkdown = `---
name: pace
description: Maintain live task progress in the pace TUI HUD during multi-step or long-running work. Use proactively at task start, on milestone transitions, when scope changes, after context compaction, and before finishing.
---

# pace

Live TUI task HUD backed by ` + "`~/.pace/state.json`" + `.

## Model & Modes

- **Hierarchy**: ` + "`Project -> Track -> Todos`" + ` (e.g. ` + "`web/auth`" + `, ` + "`api/v2`" + `).
- **Statuses**: ` + "`todo`" + `, ` + "`doing`" + `, ` + "`blocked`" + ` (optional ephemeral reason; clears when unblocked), ` + "`done`" + `.
- **Two modes**:
  - **GIT**: Inside a git repo, pass ` + "`--bind`" + ` to bind the enclosing ` + "`.git`" + ` root to the **project** (` + "`--bind`" + ` requires a git repo and errors outside one). All tracks in that repo share the bound project; the TUI displays ` + "`GIT`" + `.
  - **TEMP**: Outside a git repo, omit ` + "`--bind`" + `. ` + "`temp`" + ` is the built-in official **project** (persisted in ` + "`~/.pace/state.json`" + ` like git projects, not discarded), with per-session tracking (scoped by ` + "`PACE_SESSION`" + ` / ` + "`REX_BLOCK`" + `, passed automatically by ` + "`pace open`" + `) so parallel non-git tasks never collide with each other or with git repos; the TUI displays ` + "`TEMP`" + `. Always name the track with a short descriptive slug (` + "`temp/<track>`" + `); subsequent commands (` + "`pace next`" + `, ` + "`pace status`" + `, etc.) in that pane follow the session's bound ` + "`temp/<track>`" + ` automatically.
  - **Promote TEMP → GIT**: Once inside a git repo, bind anytime via ` + "`pace plan <project>/<track> --bind ...`" + ` or ` + "`pace use <project>/<track> --bind`" + `; the TUI upgrades from ` + "`TEMP`" + ` to ` + "`GIT`" + ` automatically.
- **Target override**: Positional ` + "`project/track`" + `, ` + "`-t project/track`" + `, or ` + "`PACE_TRACK`" + `.
- **Output**: Write commands print a 1-line summary by default; pass ` + "`-v`" + ` for the full snapshot.
- **Inline prefixes** (` + "`plan`" + ` / ` + "`add`" + `): ` + "`[x]`" + ` done, ` + "`[~]`" + ` doing, ` + "`[!]`" + ` blocked, ` + "`[ ]`" + ` todo.

## Rex HUD (` + "`pace open`" + `)

- Idempotent across the current Rex tab (checks both the ` + "`pace`" + ` label and running ` + "`pace`" + ` process; never opens a duplicate in the same tab) and keeps focus on the agent pane.
- Never opens to the right of the agent panel (` + "`--split=right`" + ` is disallowed; valid explicit values are ` + "`left|above|below`" + `). Default auto-placement prefers left panels over right panels and top over bottom—just run ` + "`pace open`" + `.

## Workflow

1. **Start**: Run ` + "`pace open`" + ` and plan the track in one call:
   - **GIT** (in a git repo): ` + "`pace plan <project>/<track> --start --bind \"Step 1\" \"Step 2\" \"Step 3\"`" + `
   - **TEMP** (outside a git repo): ` + "`pace plan temp/<track> --start \"Step 1\" \"Step 2\"`" + ` (always give ` + "`<track>`" + ` a short descriptive slug; omit ` + "`--bind`" + `)
   - **Mid-track sync**: ` + "`pace plan <project>/<track> --replace --bind \"[x] Done\" \"[~] Active\" \"[!] Waiting\" \"Next\"`" + ` (in TEMP mode, use ` + "`temp/<track>`" + ` and omit ` + "`--bind`" + `)
2. **Transitions**: Run ` + "`pace next`" + ` to complete current ` + "`doing`" + ` item(s) and start the next ` + "`todo`" + `. Use ` + "`pace block <id> \"reason\"`" + ` when waiting externally, or ` + "`pace done <id> --next`" + ` / ` + "`pace doing <id>`" + ` for explicit updates.
3. **Scope changes**: Add surfaced work immediately with ` + "`pace add \"New step\"`" + ` (or ` + "`--doing`" + `).
4. **Resume / recovery**: Run ` + "`pace status`" + ` after context compaction or when resuming to see the full track state.
5. **Wrap-up**: Mark all completed items ` + "`done`" + ` (` + "`pace next`" + ` or ` + "`pace done <id>`" + `) before replying. Never leave finished work in ` + "`doing`" + `.

## Commands

- ` + "`pace open [--split left|above|below] [--ratio 30]`" + ` — open HUD pane in Rex (idempotent, auto-placed)
- ` + "`pace plan [project/track] \"<items...>\" [--start] [--replace] [--bind] [--open] [-v]`" + ` — create or replace track items (supports ` + "`[x]`" + `/` + "`[~]`" + `/` + "`[!]`" + `/` + "`[ ]`" + `)
- ` + "`pace next [-t project/track] [-v]`" + ` — mark ` + "`doing`" + ` done and start next ` + "`todo`" + `
- ` + "`pace block <id...> [reason] [-t project/track] [-v]`" + ` — mark blocked with optional reason
- ` + "`pace add [project/track] \"<titles...>\" [--doing] [--bind] [-v]`" + ` — append item(s)
- ` + "`pace doing|done|todo <id...> [--next] [-t project/track] [-v]`" + ` — set status (` + "`--next`" + ` applies to ` + "`done`" + `)
- ` + "`pace rename <id> \"<title>\"`" + ` / ` + "`pace rm <id...>`" + ` / ` + "`pace clear [--done]`" + ` — edit or tidy items
- ` + "`pace use <project>/<track> [--bind] [-v]`" + ` — switch active track (and optionally bind git root)
- ` + "`pace status [project/track] [--json]`" + ` / ` + "`pace ls [project[/track]] [--json]`" + ` — inspect state

## Naming

Keep todo titles short, concrete, and in the user's conversation language. Omit dates and notes. Use short lowercase slugs for projects and tracks.
`

const GlobalRuleSnippet = `## Live Task Tracking (pace)
- Track multi-step or long-running work in ` + "`pace`" + ` (` + "`Project -> Track -> Todos`" + `).
- Start: run ` + "`pace open`" + ` (idempotent in Rex; auto-placed, never to the right of the agent pane) and ` + "`pace plan <project>/<track> --start --bind ...`" + ` in git repos (` + "`GIT`" + `), or ` + "`pace plan temp/<track> --start ...`" + ` outside git repos (` + "`TEMP`" + ` — persisted built-in ` + "`temp`" + ` project with per-session tracking; always name ` + "`<track>`" + ` with a short slug, omit ` + "`--bind`" + `, and promote to ` + "`GIT`" + ` anytime via ` + "`--bind`" + ` inside a git repo).
- Update every milestone (` + "`pace next`" + ` / ` + "`pace block`" + ` / ` + "`pace add`" + ` / ` + "`pace done`" + `), keep todo titles short, concrete, and in the user's conversation language, and mark all finished items ` + "`done`" + ` before concluding.`

func DefaultInstallDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".agents", "skills", SkillName), nil
}

func Install(targetDir string) (string, error) {
	if strings.TrimSpace(targetDir) == "" {
		var err error
		targetDir, err = DefaultInstallDir()
		if err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("create skill dir: %w", err)
	}
	path := filepath.Join(targetDir, "SKILL.md")
	if err := os.WriteFile(path, []byte(SkillMarkdown), 0o644); err != nil {
		return "", fmt.Errorf("write skill file: %w", err)
	}
	return path, nil
}
