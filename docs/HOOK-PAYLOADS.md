# Hook payloads

Parry receives one JSON object on stdin. The agent sets `hook_event_name`, `tool_name`, and `tool_input`. Parry uses the reported working directory to resolve relative paths.

| Agent | Event | User config | Allow response |
| --- | --- | --- | --- |
| Claude Code | `PreToolUse` | `$CLAUDE_CONFIG_DIR/settings.json`, default `~/.claude/settings.json` | Empty stdout |
| Codex CLI | `PreToolUse` | `$CODEX_HOME/hooks.json`, default `~/.codex/hooks.json` | Empty stdout |
| Cursor | `preToolUse` | `~/.cursor/hooks.json` | `{"permission":"allow"}` |

Allow responses let the agent continue through its native permission checks.

## Claude Code and Codex CLI

Both report shell calls as `Bash` with `tool_input.command`. Claude Code also reports shell-based `Monitor` calls and sends `tool_input.notebook_path` for notebook edits. Tools requiring a different parser, such as PowerShell, use the policy’s default action. [Claude Code hooks](https://code.claude.com/docs/en/hooks#pretooluse)

Codex reports native patches as `apply_patch` with the patch text in `tool_input.command`. Its `turn_id` distinguishes auto-detected payloads from Claude Code's. Parry's installed Codex hook also selects the protocol with `--agent codex`. [Codex hooks](https://learn.chatgpt.com/docs/hooks#pretooluse)

Both accept the same denial response with exit status 0.

```json
{
  "hookSpecificOutput": {
    "hookEventName": "PreToolUse",
    "permissionDecision": "deny",
    "permissionDecisionReason": "Blocked by Parry"
  }
}
```

`onFailure: "block"` covers hook failures on Claude Code 2.1.295 and Codex CLI 0.173.0 and later. Earlier versions can still block on explicit denials and exit code 2. [Claude Code failure handling](https://code.claude.com/docs/en/hooks#block-the-action-when-a-hook-fails) · [Codex CLI release notes](https://github.com/openai/codex/releases/tag/rust-v0.173.0)

## Cursor

Cursor reports `Shell` with `tool_input.command`. It can supply the tool directory as `tool_input.working_directory` or `tool_input.cwd`. Parry also recognizes `Read`, `Glob`, `Grep`, `Write`, and `Delete`. [Hook payload reference](https://docs.grok.com/build/agents-window/hooks#pretooluse) · [Cursor CLI release notes](https://prod.cursor.com/docs/release-notes)

```json
{"permission":"deny","user_message":"Blocked by Parry","agent_message":"Blocked by Parry"}
```

Parry's Cursor hook sets `failClosed: true` and exits with status 0 when returning JSON.
