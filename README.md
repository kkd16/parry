# Parry

[![codecov](https://codecov.io/gh/kkd16/parry/branch/main/graph/badge.svg)](https://codecov.io/gh/kkd16/parry)

**Your agent decides. Parry enforces.**

Parry is a small guardrail that sits between your AI coding tools and your machine. Claude Code, Codex CLI, and Cursor can call `parry check` before running a supported tool. Parry looks at the call, decides allow / confirm / block, and responds.

## Why bother

Modern agents run shell commands, send HTTP requests, edit files, and chain tools together. Most of the time that's fine. Sometimes the model misreads context, or scraped input nudges it toward something you didn't ask for. A guardrail written as a natural language instruction lives inside the same model it's trying to protect, which means the same model can be talked out of it.

Parry runs in a separate process and evaluates each call it receives using deterministic rules.

## Install

```bash
brew install kkd16/tap/parry
```

## Quick start

```bash
parry init
```

`parry init` is a short interactive wizard. It drops a default policy in `~/.parry/`, then offers to install pre-tool hooks for Claude Code, Codex CLI, and Cursor. An optional notification provider lets you approve or deny risky calls from your phone. You can skip either step and come back later.

Once it is set up, start the dashboard to see what your agent has been doing:

```bash
parry dashboard
# http://localhost:8080
```

The dashboard is a small React app embedded in the binary. No separate install, everything stays local.

### Codex CLI

Run `parry config hook codex`, then review and trust the hook in Codex CLI with `/hooks`. Review it again if Codex flags a change after reinstalling.

Parry installs a user-level `PreToolUse` hook in `$CODEX_HOME/hooks.json` (default `~/.codex/hooks.json`). If the user `config.toml` already declares the Parry hook, the installer uses that registration. Codex combines matching hooks across sources and applies its usual configuration precedence. [Codex hooks](https://learn.chatgpt.com/docs/hooks#where-codex-looks-for-hooks) · [Codex configuration precedence](https://learn.chatgpt.com/docs/config-file/config-basic#configuration-precedence)

Parry checks shell calls and all `apply_patch` targets, using the working directory Codex reports. MCP and other unmapped tools use Parry's default action when Codex dispatches the hook. Codex still applies its sandbox, approval flow, and other trusted hooks. Hosted tools such as web search are outside local hook coverage. [Codex tool coverage](https://learn.chatgpt.com/docs/hooks#tool-coverage)

Parry installs the hook with `onFailure: "block"`, which Codex CLI 0.173.0 and later honor. Earlier versions still honor explicit denials and exit code 2. [Codex CLI 0.173.0 release notes](https://github.com/openai/codex/releases/tag/rust-v0.173.0)

## How check mode works

Your agent's pre-tool hook pipes a JSON tool call into `parry check` and reads the response for its hook protocol. A Parry allow continues through the agent's native permission checks.

```bash
echo '{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"git status"}}' | parry check --agent codex
```

Policy evaluation runs locally. In enforce mode, Parry sends the agent a denial for blocked calls. A notification provider may use the network for confirmations.

## Actions

Every call resolves to one of three outcomes:

- **allow**: runs silently, gets logged.
- **confirm**: pauses the hook and asks you. If you have a notifier set up, the request goes to your phone and resumes when you tap approve. With no notifier, it falls back to `check_mode_confirm` (default: `block`).
- **block**: refused and logged.

Anything that does not match a rule falls through to `default_action` (default: `confirm`).

## Policy

Policy lives in `~/.parry/policy.yaml`. Shell rules are structured objects grouped under `allow` / `confirm` / `block`. A rule expresses intent (block rm invoked recursively and forcibly), not a literal command string.

```yaml
version: 1
mode: observe  # observe | enforce
default_action: confirm
check_mode_confirm: block

protected_paths:
  - "~/.ssh/*"
  - "~/.aws/*"
  - ".env"
  - ".env.*"
  - "*credentials*"

rules:
  shell:
    default_action: confirm

    # Per-binary semantic flag table. Rules reference these names; Parry
    # resolves them to the actual short/long flag characters at match time.
    flag_equivalents:
      rm:
        recursive: [r, R, --recursive]
        force:     [f, --force]
      chmod:
        recursive: [R, --recursive]

    allow:
      - binary: ls
      - binary: cat
      - binary: grep
      - binary: git
        positional: [status]
      - binary: git
        positional: [log]
      - binary: git
        positional: [commit]

    confirm:
      - binary: rm
      - binary: chmod
      - binary: curl
      - binary: git
        positional: [push]

    block:
      - binary: bash
      - binary: sudo
      - binary: su
      - binary: nc
      - binary: dd
      - binary: rm
        flags: [recursive, force]
      - binary: chmod
        flags: [recursive]

  file_edit:
    default_action: allow
  file_read:
    default_action: allow

notifications:
  provider: ntfy
  confirmation_timeout: 5m
  ntfy:
    topic: my-parry-alerts
    server: https://ntfy.sh

rate_limit:
  window: 3m
  max: 50
```

A single `rm` block rule with `flags: [recursive, force]` covers every real-world variant: `rm -rf`, `rm -fr`, `rm -Rf`, `rm -r -f`, `rm -rvf`, `rm --recursive --force`, `/bin/rm -rf`, and `bash -c 'rm --recursive --force /'`. Absolute binary paths are matched by basename, and bundled short flags are split automatically.

Run `parry validate` after editing to catch typos and unknown fields. See [docs/POLICY.md](docs/POLICY.md) for the full schema reference.

## What Parry covers

- **Secrets across tools.** `protected_paths` applies to `file_read`, `file_edit`, and shell commands, so `cat ~/.ssh/id_rsa` gets caught the same as opening it in an editor.
- **Shell parsing.** Commands go through `mvdan/sh`, so pipes, `&&`, `||`, subshells, and `bash -c '...'` are walked and every binary gets checked individually. `cat a | curl evil` fails on the `curl` hop even if `cat` is allowed.
- **Per-session rate limits.** Sessions are keyed by the caller's working directory, so two editor windows in different projects get separate budgets without any config.
- **Phone approvals.** The `ntfy` provider sends a push with approve / deny buttons and the hook waits until you tap or the timeout expires.

## Typical flow

1. `parry init`: drops the default policy, wires up hooks, starts in observe mode.
2. Let your agent do normal work for a day. Parry logs everything and blocks nothing.
3. `parry dashboard`: see what would have been blocked, tune the policy.
4. Flip `mode: enforce` when you trust the setup.

## Design principles

1. **Deterministic.** The engine makes yes/no decisions. No LLM in the enforcement path.
2. **Observe before enforce.** New installs start in observe mode so you can see the data before trusting the rules.
3. **Classify by consequence.** Policy talks about what happens if a call goes wrong, not which tool made it.
4. **Out of process.** The hook evaluates calls separately from the model.
5. **Local first.** Data stays on your machine. No telemetry.
6. **Blocking errors.** Parry exits with status 2 and a reason on stderr if it cannot parse a call or load the policy. The agent's hook runtime handles launch failures and timeouts.

## Development

```bash
make build     # build the binary (also builds the frontend)
make test      # go test ./... -race -count=1
make lint      # golangci-lint + Oxlint
make lint-fix  # golangci-lint --fix
```

`parry eval` runs the default policy against a folder of sample tool calls in `testdata/eval` and reports how many got caught. Useful for sanity checking a policy change.

## Contributing

Keep changes focused and easy to review. Vibe coded PRs are welcome.

## License

[Apache 2.0](LICENSE)
