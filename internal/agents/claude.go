package agents

import (
	"os"
	"path/filepath"

	"github.com/kkd16/parry/internal/check"
	"github.com/kkd16/parry/internal/setup"
)

var claudeAgent = &check.HookAgent{
	AgentName: "claude-code",
	EventName: preToolUseEvent,
	ToolMapping: map[string]check.CanonicalTool{
		"Bash":         check.ToolShell,
		"Monitor":      check.ToolShell,
		"Write":        check.ToolFileEdit,
		"Edit":         check.ToolFileEdit,
		"Read":         check.ToolFileRead,
		"Glob":         check.ToolFileRead,
		"Grep":         check.ToolFileRead,
		"NotebookEdit": check.ToolFileEdit,
	},
	WriteResponse: writePreToolUseResponse,
}

var claudeConfigurer = &setup.HookConfigurer{
	Name:     "claude",
	Path:     claudeConfigPath,
	EventKey: preToolUseEvent,
	MatchHandler: func(entry map[string]any) map[string]any {
		return findCommandHandler(entry, func(handler map[string]any) bool {
			return handler["type"] == "command" && handler["command"] == hookCommand
		})
	},
	UpdateHandler: func(handler map[string]any) bool {
		return addHookDefaults(handler, blockingCommandOptions)
	},
	Entry: map[string]any{
		"matcher": "",
		"hooks":   []any{commandHook(hookCommand, blockingCommandOptions)},
	},
}

func claudeConfigPath() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json"), nil
	}
	return setup.HomePath(".claude/settings.json")
}
