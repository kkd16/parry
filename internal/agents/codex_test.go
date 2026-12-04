package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kkd16/parry/internal/check"
	"github.com/kkd16/parry/internal/policy"
	"github.com/kkd16/parry/internal/setup"
	"github.com/stretchr/testify/require"
)

func TestCodexHookProtocol(t *testing.T) {
	codexInput := `{"hook_event_name":"PreToolUse","turn_id":"turn-1","tool_name":"Bash","tool_input":{"command":"git status"}}`
	tc, agent, err := check.ParseInput(strings.NewReader(codexInput), "", Hooks()...)
	require.NoError(t, err)
	require.Equal(t, "codex", agent.Name())
	require.Equal(t, check.ToolShell, tc.Tool)
	require.Equal(t, "git status", tc.ToolInput["command"])

	sharedInput := `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"git status"}}`
	_, agent, err = check.ParseInput(strings.NewReader(sharedInput), "", Hooks()...)
	require.NoError(t, err)
	require.Equal(t, "claude-code", agent.Name())

	_, agent, err = check.ParseInput(strings.NewReader(sharedInput), "codex", Hooks()...)
	require.NoError(t, err)
	require.Equal(t, "codex", agent.Name())

	for _, tc := range []struct {
		input string
		err   string
	}{
		{`null`, "expected a single JSON object"},
		{sharedInput + `{}`, "expected a single JSON object"},
		{`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"git status"}}`, "expected PreToolUse"},
		{`{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":false}}`, "requires tool_input.command"},
	} {
		_, _, err := check.ParseInput(strings.NewReader(tc.input), "codex", Hooks()...)
		require.ErrorContains(t, err, tc.err)
	}

	unknown := `{"hook_event_name":"PreToolUse","tool_name":"mcp__example__read","tool_input":{"name":"report"}}`
	tc, _, err = check.ParseInput(strings.NewReader(unknown), "codex", Hooks()...)
	require.NoError(t, err)
	require.Equal(t, check.ToolUnknown, tc.Tool)
	require.Equal(t, map[string]any{"name": "report"}, tc.ToolInput)
}

func TestCodexPatchPolicy(t *testing.T) {
	workdir := t.TempDir()
	protect := filepath.Join(workdir, "private", "config")
	p := &policy.Policy{DefaultAction: policy.Allow, ProtectedPaths: []string{protect, ".env"}}
	raw := map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "apply_patch",
		"cwd":             workdir,
		"tool_input": map[string]any{
			"command": "*** Begin Patch\r\n" +
				"*** Add File: a.txt\r\n+hello\r\n" +
				"*** Delete File: b.txt\r\n" +
				"*** Update File: c.txt\r\n" +
				"*** Move to: private/config\r\n" +
				"@@\r\n *** Add File: .env\r\n-old\r\n+new\r\n" +
				"*** End Patch\r\n",
		},
	}
	tc, err := codexAgent.Parse(raw)
	require.NoError(t, err)
	require.Equal(t, check.ToolFileEdit, tc.Tool)
	require.Equal(t, []string{"a.txt", "b.txt", "c.txt", "private/config"}, check.PathList(tc.ToolInput["paths"]))
	require.NotContains(t, tc.ToolInput, "command")

	data, err := json.Marshal(tc.ToolInput)
	require.NoError(t, err)
	var storedInput map[string]any
	require.NoError(t, json.Unmarshal(data, &storedInput))
	explanation := p.Explain(tc.Tool, storedInput)
	require.Equal(t, policy.Block, explanation.Action)
	require.Equal(t, protect, explanation.Protected.Arg)

	p.ProtectedPaths = []string{".env"}
	require.Equal(t, policy.Allow, p.Explain(tc.Tool, storedInput).Action)

	raw["tool_input"] = map[string]any{"command": "invalid patch"}
	_, err = codexAgent.Parse(raw)
	require.ErrorContains(t, err, "invalid apply_patch boundaries")
}

func TestCodexUsesToolWorkingDirectory(t *testing.T) {
	workdir := t.TempDir()
	protected := filepath.Join(workdir, "restricted", "report.txt")
	p := &policy.Policy{DefaultAction: policy.Allow, ProtectedPaths: []string{protected}}
	tc, err := codexAgent.Parse(map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "Bash",
		"cwd":             workdir,
		"tool_input":      map[string]any{"command": "cat restricted/report.txt"},
	})
	require.NoError(t, err)
	explanation := p.Explain(tc.Tool, tc.ToolInput)
	require.Equal(t, policy.Block, explanation.Action)
	require.Equal(t, protected, explanation.Protected.Arg)
}

func TestCodexPatchChecksResolvedPaths(t *testing.T) {
	workdir := t.TempDir()
	protected, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Symlink(protected, filepath.Join(workdir, "linked-folder")))
	require.NoError(t, os.Symlink(filepath.Join(protected, "existing.txt"), filepath.Join(workdir, "linked-file")))
	require.NoError(t, os.WriteFile(filepath.Join(protected, "existing.txt"), []byte("old\n"), 0o600))
	p := &policy.Policy{DefaultAction: policy.Allow, ProtectedPaths: []string{protected + "/*"}}

	for _, example := range []struct {
		name  string
		patch string
		want  policy.Action
	}{
		{"new file and parents", "*** Add File: linked-folder/new/note.txt\n+hello", policy.Block},
		{"existing file", "*** Update File: linked-file\n@@\n-old\n+new", policy.Block},
		{"delete entry only", "*** Delete File: linked-file", policy.Allow},
		{"delete through parent", "*** Delete File: linked-folder/existing.txt", policy.Block},
		{"same basename elsewhere", "*** Add File: elsewhere/note.txt\n+hello", policy.Allow},
	} {
		t.Run(example.name, func(t *testing.T) {
			tc, err := codexAgent.Parse(map[string]any{
				"hook_event_name": "PreToolUse",
				"tool_name":       "apply_patch",
				"cwd":             workdir,
				"tool_input":      map[string]any{"command": "*** Begin Patch\n" + example.patch + "\n*** End Patch"},
			})
			require.NoError(t, err)
			require.Equal(t, example.want, p.Explain(tc.Tool, tc.ToolInput).Action)
		})
	}
}

func TestCodexPatchEnvelope(t *testing.T) {
	targets, _, err := codexPatchPaths("<<'EOF'\r\n*** Begin Patch\r\n*** Environment ID: local\r\n*** Add File: a space.txt\r\n+hello\r\n*** End Patch\r\nEOF\r\n", "")
	require.NoError(t, err)
	require.Equal(t, []string{"a space.txt"}, targets)
}

func TestCodexHookConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	path, err := codexConfigPath()
	require.NoError(t, err)
	require.Equal(t, filepath.Join(home, ".codex", "hooks.json"), path)

	override := t.TempDir()
	resolved, err := filepath.EvalSymlinks(override)
	require.NoError(t, err)
	t.Setenv("CODEX_HOME", override)
	path, err = codexConfigPath()
	require.NoError(t, err)
	require.Equal(t, filepath.Join(resolved, "hooks.json"), path)

	const existing = `{"description":"Existing hooks","metadata":9007199254740993,"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"echo audit"}]}],"Stop":[]}}`
	require.NoError(t, os.WriteFile(path, []byte(existing), 0o600))
	installed, err := codexConfigurer.Installed()
	require.NoError(t, err)
	require.False(t, installed)
	_, status, err := codexConfigurer.Install()
	require.NoError(t, err)
	require.Equal(t, setup.Installed, status)
	_, status, err = codexConfigurer.Install()
	require.NoError(t, err)
	require.Equal(t, setup.AlreadyInstalled, status)
	installed, err = codexConfigurer.Installed()
	require.NoError(t, err)
	require.True(t, installed)
	out, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(out), "9007199254740993")
	require.JSONEq(t, `{"description":"Existing hooks","metadata":9007199254740993,"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"echo audit"}]},{"hooks":[{"type":"command","command":"parry check --agent codex","onFailure":"block","timeout":600}]}],"Stop":[]}}`, string(out))

	t.Setenv("CODEX_HOME", filepath.Join(override, "missing"))
	_, err = codexConfigPath()
	require.ErrorContains(t, err, "CODEX_HOME")
}

func TestCodexHookInstallPreservesConfig(t *testing.T) {
	for _, example := range []struct {
		name     string
		existing string
		want     string
		status   setup.InstallStatus
	}{
		{
			name:     "upgrades existing registration without moving it",
			existing: `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"parry check --agent codex","timeout":42},{"type":"command","command":"echo audit"}]}]}}`,
			want:     `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"parry check --agent codex","timeout":42,"onFailure":"block"},{"type":"command","command":"echo audit"}]}]}}`,
			status:   setup.Updated,
		},
		{
			name:     "preserves explicit failure policy",
			existing: `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"parry check --agent codex","onFailure":"continue"}]}]}}`,
			want:     `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"parry check --agent codex","onFailure":"continue"}]}]}}`,
			status:   setup.AlreadyInstalled,
		},
		{name: "rejects invalid hooks", existing: `{"hooks":[]}`},
		{name: "rejects invalid event", existing: `{"hooks":{"PreToolUse":{}}}`},
		{name: "rejects trailing value", existing: `{} []`},
	} {
		t.Run(example.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("CODEX_HOME", dir)
			target := filepath.Join(dir, "linked.json")
			link := filepath.Join(dir, "hooks.json")
			require.NoError(t, os.WriteFile(target, []byte(example.existing), 0o640))
			require.NoError(t, os.Symlink("linked.json", link))
			_, status, err := codexConfigurer.Install()
			actual, readErr := os.ReadFile(target)
			require.NoError(t, readErr)
			if example.want == "" {
				require.Error(t, err)
				require.Equal(t, example.existing, string(actual))
			} else {
				require.NoError(t, err)
				require.Equal(t, example.status, status)
				require.JSONEq(t, example.want, string(actual))
			}
			info, err := os.Stat(target)
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0o640), info.Mode().Perm())
			gotLink, err := os.Readlink(link)
			require.NoError(t, err)
			require.Equal(t, "linked.json", gotLink)
		})
	}
}

func TestCodexHookAlreadyConfiguredInline(t *testing.T) {
	for _, command := range []string{codexHookCommand, "parry check"} {
		t.Run(command, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("CODEX_HOME", dir)
			inline := filepath.Join(dir, "config.toml")
			text := "[[hooks.PreToolUse]]\nmatcher = 'Bash'\n\n[[hooks.PreToolUse.hooks]]\ntype = 'command'\ncommand = '" + command + "'\n"
			require.NoError(t, os.WriteFile(inline, []byte(text), 0o600))
			configured, err := codexConfigurer.Installed()
			require.NoError(t, err)
			require.True(t, configured)
			found, status, err := codexConfigurer.Install()
			require.NoError(t, err)
			require.Equal(t, setup.AlreadyInstalled, status)
			wantInline, err := filepath.EvalSymlinks(inline)
			require.NoError(t, err)
			require.Equal(t, wantInline, found)
			require.NoFileExists(t, filepath.Join(dir, "hooks.json"))
			actual, err := os.ReadFile(inline)
			require.NoError(t, err)
			require.Equal(t, text, string(actual))
		})
	}
}

func TestCodexInlineHookUsesExactTOMLKeys(t *testing.T) {
	const command = "type='command'\ncommand='parry check'\n"
	for _, tc := range []struct {
		name, config string
		want         setup.InstallStatus
	}{
		{"case-sensitive root", "[[Hooks.PreToolUse]]\n[[Hooks.PreToolUse.hooks]]\n" + command, setup.Installed},
		{"case-sensitive event", "[[hooks.pretooluse]]\n[[hooks.pretooluse.hooks]]\n" + command, setup.Installed},
		{"case-sensitive group", "[[hooks.PreToolUse]]\n[[hooks.PreToolUse.Hooks]]\n" + command, setup.Installed},
		{"case-sensitive command", "[[hooks.PreToolUse]]\n[[hooks.PreToolUse.hooks]]\ntype='command'\nCommand='parry check'\n", setup.NotInstalled},
		{"coexisting table spellings", "[[hooks.PreToolUse]]\n[[hooks.PreToolUse.hooks]]\n" + command + "[Hooks]\n", setup.AlreadyInstalled},
		{"inline array", "[hooks]\nPreToolUse=[{hooks=[{type='command', command='parry check'}]}]\n", setup.AlreadyInstalled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("CODEX_HOME", dir)
			configPath := filepath.Join(dir, "config.toml")
			require.NoError(t, os.WriteFile(configPath, []byte(tc.config), 0o600))

			_, status, err := codexConfigurer.Install()
			require.Equal(t, tc.want, status)
			if status == setup.NotInstalled {
				require.ErrorContains(t, err, "command hook requires a string command")
			} else {
				require.NoError(t, err)
			}
			if status == setup.Installed {
				require.FileExists(t, filepath.Join(dir, "hooks.json"))
			} else {
				require.NoFileExists(t, filepath.Join(dir, "hooks.json"))
			}
			data, err := os.ReadFile(configPath)
			require.NoError(t, err)
			require.Equal(t, tc.config, string(data))
		})
	}
}
