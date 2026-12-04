package agents

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kkd16/parry/internal/check"
	"github.com/kkd16/parry/internal/policy"
	"github.com/kkd16/parry/internal/setup"
	"github.com/stretchr/testify/require"
)

func TestClaudeAndCursorNormalizeToolPaths(t *testing.T) {
	root := t.TempDir()
	subdir := filepath.Join(root, "subdir")
	secret := filepath.Join(subdir, "private.txt")
	rules := &policy.Policy{DefaultAction: policy.Allow, ProtectedPaths: []string{secret}}
	for _, tc := range []struct {
		name, event, rawName string
		input                map[string]any
		cwd                  string
		tool                 check.CanonicalTool
	}{
		{"Claude shell", "PreToolUse", "Bash", map[string]any{"command": "cat private.txt"}, subdir, check.ToolShell},
		{"Claude monitor", "PreToolUse", "Monitor", map[string]any{"command": "tail private.txt"}, subdir, check.ToolShell},
		{"Claude notebook", "PreToolUse", "NotebookEdit", map[string]any{"notebook_path": "private.txt"}, subdir, check.ToolFileEdit},
		{"Cursor shell directory", "preToolUse", "Shell", map[string]any{"command": "cat private.txt", "working_directory": subdir}, root, check.ToolShell},
		{"Cursor CLI relative directory", "preToolUse", "Shell", map[string]any{"command": "cat private.txt", "cwd": "subdir"}, root, check.ToolShell},
		{"Cursor CLI workspace fallback", "preToolUse", "Read", map[string]any{"path": "subdir/private.txt"}, "", check.ToolFileRead},
		{"Cursor glob search directory", "preToolUse", "Glob", map[string]any{"pattern": "private.txt", "path": subdir}, root, check.ToolFileRead},
		{"Cursor relative glob search directory", "preToolUse", "Glob", map[string]any{"pattern": "private.txt", "path": "subdir"}, root, check.ToolFileRead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{
				"hook_event_name": tc.event, "tool_name": tc.rawName, "tool_input": tc.input,
				"cwd": tc.cwd, "workspace_roots": []string{root},
			})
			require.NoError(t, err)
			call, _, err := check.ParseInput(bytes.NewReader(raw), "", Hooks()...)
			require.NoError(t, err)
			require.Equal(t, tc.tool, call.Tool)
			require.Equal(t, policy.Block, rules.Explain(call.Tool, call.ToolInput).Action)
		})
	}
}

func TestHookResponsesPreserveNativePermissions(t *testing.T) {
	const preToolUseDeny = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Blocked by Parry"}}`
	for _, tc := range []struct {
		agent       check.Agent
		allow, deny string
	}{
		{claudeAgent, "", preToolUseDeny},
		{codexAgent, "", preToolUseDeny},
		{cursorAgent, `{"permission":"allow"}`, `{"permission":"deny","user_message":"Blocked by Parry","agent_message":"Blocked by Parry"}`},
	} {
		t.Run(tc.agent.Name(), func(t *testing.T) {
			var output bytes.Buffer
			require.NoError(t, tc.agent.Respond(&output, check.Result{Decision: "allow"}))
			require.Equal(t, tc.allow, string(bytes.TrimSpace(output.Bytes())))
			output.Reset()
			require.NoError(t, tc.agent.Respond(&output, check.Result{Decision: "deny", Message: "Blocked by Parry"}))
			require.JSONEq(t, tc.deny, output.String())
		})
	}
}

func TestClaudeMonitorWithoutShellCommandUsesDefaultPolicy(t *testing.T) {
	call, err := claudeAgent.Parse(map[string]any{
		"hook_event_name": "PreToolUse", "tool_name": "Monitor", "tool_input": map[string]any{"url": "wss://example.test/events"},
	})
	require.NoError(t, err)
	require.Equal(t, check.ToolUnknown, call.Tool)
}

func TestUpgradeClaudeAndCursorHooks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "custom-claude"))
	for _, tc := range []struct {
		cfg       *setup.HookConfigurer
		path      string
		old, want string
	}{
		{claudeConfigurer, "custom-claude/settings.json",
			`{"hooks":{"PreToolUse":[{"matcher":"","hooks":[{"type":"command","command":"parry check","timeout":60}]}]}}`,
			`{"hooks":{"PreToolUse":[{"matcher":"","hooks":[{"type":"command","command":"parry check","timeout":60,"onFailure":"block"}]}]}}`},
		{cursorConfigurer, ".cursor/hooks.json",
			`{"version":1,"hooks":{"preToolUse":[{"command":"parry check","failClosed":false}]}}`,
			`{"version":1,"hooks":{"preToolUse":[{"command":"parry check","failClosed":false,"timeout":600}]}}`},
	} {
		t.Run(tc.cfg.Name, func(t *testing.T) {
			path := filepath.Join(home, tc.path)
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
			require.NoError(t, os.WriteFile(path, []byte(tc.old), 0o600))
			gotPath, status, err := tc.cfg.Install()
			require.NoError(t, err)
			require.Equal(t, path, gotPath)
			require.Equal(t, setup.Updated, status)
			raw, err := os.ReadFile(path)
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(raw))
			_, status, err = tc.cfg.Install()
			require.NoError(t, err)
			require.Equal(t, setup.AlreadyInstalled, status)
		})
	}
}
