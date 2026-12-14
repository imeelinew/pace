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

## Model & Routing

- **Hierarchy**: ` + "`Project -> Track -> Todos`" + ` (e.g. ` + "`web/auth`" + `, ` + "`api/v2`" + `).
- **Statuses**: ` + "`todo`" + `, ` + "`doing`" + `, ` + "`blocked`" + ` (optional ephemeral reason; clears when unblocked), ` + "`done`" + `.
- **Target routing**:
  - ` + "`--bind`" + ` binds the enclosing git root (or cwd) to the **project** so subsequent commands and the TUI ` + "`LOCAL`" + ` view track it automatically.
  - Unbound directories default to ` + "`temp`" + ` (` + "`temp/default`" + `, TUI ` + "`TEMP`" + `), keeping ad-hoc work isolated from repos.
  - Override any command with positional ` + "`project/track`" + `, ` + "`-t project/track`" + `, or ` + "`PACE_TRACK`" + `.
- **Output**: Write commands print a 1-line summary by default; pass ` + "`-v`" + ` for the full snapshot.
- **Inline prefixes** (` + "`plan`" + ` / ` + "`add`" + `): ` + "`[x]`" + ` done, ` + "`[~]`" + ` doing, ` + "`[!]`" + ` blocked, ` + "`[ ]`" + ` todo.

## Workflow

1. **Start**: Open the HUD pane (` + "`pace open`" + `, idempotent, keeps focus; pass ` + "`--split=below`" + ` if a right pane exists) and plan the track in one call:
   - In a repo: ` + "`pace plan <project>/<track> --start --bind \"Step 1\" \"Step 2\" \"Step 3\"`" + `
   - Ad-hoc (outside a repo): ` + "`pace plan --start \"Step 1\" \"Step 2\"`" + ` (or ` + "`pace plan temp/<track> --start ...`" + `)
   - Mid-track sync: ` + "`pace plan <project>/<track> --replace --bind \"[x] Done\" \"[~] Active\" \"[!] Waiting\" \"Next\"`" + `
2. **Transitions**: Run ` + "`pace next`" + ` to complete current ` + "`doing`" + ` item(s) and start the next ` + "`todo`" + `. Use ` + "`pace block <id> \"reason\"`" + ` when waiting externally, or ` + "`pace done <id> --next`" + ` / ` + "`pace doing <id>`" + ` for explicit updates.
3. **Scope changes**: Add surfaced work immediately with ` + "`pace add \"New step\"`" + ` (or ` + "`--doing`" + `).
4. **Resume / recovery**: Run ` + "`pace status`" + ` after context compaction or when resuming to see the full track state.
5. **Wrap-up**: Mark all completed items ` + "`done`" + ` (` + "`pace next`" + ` or ` + "`pace done <id>`" + `) before replying. Never leave finished work in ` + "`doing`" + `.

## Commands

- ` + "`pace open [--split right|below] [--ratio 30]`" + ` — open HUD pane in Rex (idempotent)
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
- Start: run ` + "`pace open`" + ` (idempotent; use ` + "`--split=below`" + ` if a right pane exists) and ` + "`pace plan <project>/<track> --start --bind ...`" + ` in repos, or ` + "`pace plan --start ...`" + ` outside a repo (` + "`temp`" + `).
- Update every milestone (` + "`pace next`" + ` / ` + "`pace block`" + ` / ` + "`pace add`" + ` / ` + "`pace done`" + `), match the user's conversation language for titles, and mark all finished items ` + "`done`" + ` before concluding.`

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
