package agents

import (
	"encoding/json"
	"io"

	"github.com/kkd16/parry/internal/check"
	"github.com/kkd16/parry/internal/setup"
)

type cursorResponse struct {
	Permission   string `json:"permission"`
	UserMessage  string `json:"user_message,omitempty"`
	AgentMessage string `json:"agent_message,omitempty"`
}

var cursorHookOptions = map[string]any{"failClosed": true, "timeout": hookTimeoutSeconds}

var cursorAgent = &check.HookAgent{
	AgentName: "cursor",
	EventName: "preToolUse",
	ToolMapping: map[string]check.CanonicalTool{
		"Shell":  check.ToolShell,
		"Read":   check.ToolFileRead,
		"Glob":   check.ToolFileRead,
		"Write":  check.ToolFileEdit,
		"Grep":   check.ToolFileRead,
		"Delete": check.ToolFileEdit,
	},
	WriteResponse: func(w io.Writer, result check.Result) error {
		return json.NewEncoder(w).Encode(cursorResponse{
			Permission:   result.Decision,
			UserMessage:  result.Message,
			AgentMessage: result.Message,
		})
	},
}

var cursorConfigurer = &setup.HookConfigurer{
	Name:     "cursor",
	Path:     func() (string, error) { return setup.HomePath(".cursor/hooks.json") },
	EventKey: "preToolUse",
	MatchHandler: func(entry map[string]any) map[string]any {
		if entry["command"] == hookCommand {
			return entry
		}
		return nil
	},
	UpdateHandler: func(handler map[string]any) bool {
		return addHookDefaults(handler, cursorHookOptions)
	},
	Entry:    commandHook(hookCommand, cursorHookOptions),
	Defaults: map[string]any{"version": 1},
}
