# wmux

> [한국어 README](README.md) · **Human-Approved Multi-Agent Handoff & Fan-In Control Tower over existing CLIs**

`wmux` orchestrates multiple AI coding agent CLI sessions (**Codex CLI**, **Claude Code**, **Antigravity**) running inside `tmux` from a single control tower. Keep using your native agent CLIs as-is—from the control tower you monitor status, dispatch targeted or broadcast instructions, run human-approved handoff chains and multi-reply fan-in summaries, and jump straight to any original pane in 1 step.

> Status: `0.x` pre-release. Check provider capability levels with `wmux providers`.

## Event collaboration preview (macOS)

With Go and tmux installed, double-click [event-preview.command](scripts/event-preview.command) in Finder from a source checkout. It uses a separate tmux server and state directory. Press `Ctrl+L`, then `n`, then `Ctrl+E` twice for the demo. Name the tower and press Enter. Try design, phase approval and automatic revision in a temporary directory without model calls.

Press `Ctrl+E` once for live collaboration. The default team combines design and implementation under one author and has a separate reviewer. Press `Ctrl+T` or `F3` to switch to a designer, developer and reviewer. The reviewer checks both design and implementation. Revision requests return to the author of that stage. New three-person teams are hidden in versions that only support pairs. Update `wmux` and `wmux-duo` together.

Press `Ctrl+R` in the live creation form to select **two-agent cross-review**. Press it again for the default pair. A writes the design and B reviews it. Once you approve a phase and its files, B implements it and A reviews it. Each revision goes back to the author and then to the other agent for another review. Selecting an existing `IMPLEMENT.md` skips design review.

Each task uses a separate model call. Calls include up to ten recent reviews and revision requests for the design and ten for the current phase. This history is cleared when you close the collaboration screen. If the reviewer requests another revision after three automatic fixes, work stops. You can reopen the full final feedback and review history until you start another task or close the screen.

Use Tab to check the project path and move through the provider and model fields for each role. Use Left and Right to select a Codex model, Antigravity model or Claude alias, or keep the CLI default. Multiple roles can use the same provider. Enter starts one session per role and locks these choices. If Antigravity requests workspace trust, review it in the role window and recheck the connection from the tower. Use a disposable project copy. Approved files are replaced in full. Detach with `Ctrl+B` then `D` to resume later.

After review, test the phase and confirm it passed to unlock the next phase, or request changes. Reopen the last error to see all files applied before a failure. With default tmux bindings, press `Ctrl+B`, `Ctrl+B`, then `d` to detach only the nested role window.

For an unreachable team, close its screen and press `d` in the list to remove its bookmark. Sessions and files remain, and the list can no longer reconnect to that team. To stop a running team, use the stop action inside the collaboration screen.

## Key Capabilities

- **Control Tower TUI (`wmux ui`)**: 3-column hairline workspace (Sessions · Activity Log · collapsible Detail `[Replies | Queue | Preview]`). Sort/group sessions by invite order, `tmux` session, project, most recent reply (sessions waiting for you and new replies on top; numbers stay with their sessions), or manual order (`K`/`J`) via `/sort` (`s`). Cards show role tags (`[role]`), git branch/worktree (`⎇ branch` / `(wt)`), unread reply badge (`★`), and attention alerts (`▲`). Send direct instructions with `!A msg`, `!1,2 msg` (multi-target), `!* msg` (broadcast), or `!! msg` (selected session), with `Tab` completion and per-tower input history.
- **Human-Approved Main Agent & Handoff Chains**: Ask the tower's main agent in natural language to plan multi-step handoffs (`A -> B -> C`) or multi-reply fan-in (`attach` replies from A, B, C to D). Plans are **proposed first**—review, toggle individual actions (`Space`), edit bodies inline (`e`), and approve only what you want. Missed handoffs are auto-detected (`⚠ 인계 대기`) with 1-key reply promotion (`p`).
- **Native Agent Coordination (`wmux mcp` & Structured CLI)**:
  - **Stdio MCP Server (`wmux mcp`)**: Expose `wmux_peers`, `wmux_tell`, `wmux_handoff`, `wmux_report`, `wmux_inbox`, and `wmux_receive` as native MCP tools (including optional structured handoff fields: `summary`, `files`, `verified`, `risks`) so agents coordinate cleanly without shell-escaping bugs or repeated Bash prompts. Run `wmux mcp config` for copy-pasteable setup snippets for Claude Code, Codex CLI, and Antigravity.
  - **CLI Structured I/O**: `wmux peers|inbox|tell|handoff|report` support `--json` (with self-repairable `code`, `reason`, `pending_ids`, `suggested_action`) and `--stdin` / `--body-file <path>`.
- **Visibility & Workflow Extensions**:
  - `wmux status --tmux`: Read-only 1-line summary (`wmux ◉2 ▲1 ★3`, silent/exit 0 when daemon is stopped) for tmux `status-right`.
  - `wmux jump --attention` (and TUI `/attention` / `A`): 1-step priority jump (`waiting_permission` → `waiting_input` → `error` → `missed_handoff` → `attention` → `unread`).
  - `/export [reply|report|log] [file]` and `wmux export`: Export replies, final reports, or activity logs as Markdown to clipboard or `0600` file.
  - **Workflow & Session-Set Presets (`/run`, `wmux template`)**: Store reusable JSON presets in `<state-dir>/templates/*.json` or `<project>/.wmux/templates/*.json` (plus built-ins `impl-review-docs`, `impl-review`) with `{{var}}` interpolation and role-based routing. Presets always go through human confirmation (`overlayProposal` / `wmux proposal confirm` and launch confirmation) before execution.
- **Remaining Limits (`/usage` · `wmux usage`)**: The tower heading shows what is left of the 5-hour and weekly limits of Codex, Antigravity (1.5.22+) and Claude Code, with `⚠` below 20%; `/usage` adds the reset times. wmux makes no model call and reads no credentials for this. Sessions signed in to different accounts are shown by account. Codex needs no setup; for the limits of each session there, press `c` (Claude) or `a` (Antigravity) in `/usage` to turn them on or off. It shows the settings file and asks for `y` first, and an existing status line is never replaced.
- **Default Tower & Join Suggestions**: The first daemon start makes a `Default` tower (sharing off) when there is none. With a tower screen open, agents newly started in tmux that no tower has show up as `◆ 새 에이전트 N개 · Ctrl+N 추가`; `Ctrl+N` opens the invite screen with them pre-selected and `Enter` invites them all. Nothing joins without that confirmation, and agents already seen are not suggested again.
- **Safety Guarantees**: Unknown deliveries are never auto-retried; daemon restart opens towers paused; changed/restarted panes block delivery; user config files (`~/.tmux.conf`, CLI configs) are never modified without explicit opt-in flags (`--persist`, `--apply-codex-rules`).

## Installation

Requires `tmux` 3.4+ on **macOS** or **Linux**.

### macOS (Homebrew + launchd)

```sh
brew install superlucky84/tap/wmux
brew services start wmux        # Auto-restores free prefix+v key on reboot
wmux setup                      # Optional read-only check (Codex & Claude rules)
wmux setup --apply-codex-rules  # Optional: append Codex allow rules to ~/.codex/rules/wmux.rules
wmux setup --apply-claude-statusline --apply-antigravity-statusline  # Optional: same as c / a in /usage (undo: --remove-...)
wmux keys install --persist     # Optional: add managed source-file line to ~/.tmux.conf
```

### Linux (Go / Binary + systemd user daemon)

```sh
go install github.com/superlucky84/wmux/cmd/wmux@latest
wmux daemon service install --enable   # Installs & starts ~/.config/systemd/user/wmux.service
# Or preview the unit file first:
wmux daemon service print
```

### MCP Server Registration (Optional)

Print ready-to-use snippets without editing any config files:

```sh
wmux mcp config
```

### Locale (`en` / `ko`)

Set `WMUX_LANG=en` for English CLI output (default is `ko`):

```sh
WMUX_LANG=en wmux help
WMUX_LANG=en wmux status
```

## tmux Status Bar Widget (Optional)

Add to `~/.tmux.conf` (wmux never edits `~/.tmux.conf` automatically):

```tmux
set -g status-right "#(wmux status --tmux) %H:%M"
```

## Development

Go 1.26+.

```sh
go vet ./...
go test -race ./...
GOOS=linux GOARCH=amd64 go build ./...
```

Full Korean documentation and design records live in [README.md](README.md) and [docs/](docs/).

## License

MIT
