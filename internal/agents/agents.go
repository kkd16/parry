package agents

import (
	"encoding/json"
	"io"
	"maps"
	"time"

	"github.com/kkd16/parry/internal/check"
	"github.com/kkd16/parry/internal/setup"
)

const (
	hookCommand        = "parry check"
	preToolUseEvent    = "PreToolUse"
	hookTimeoutSeconds = 600
	CheckTimeout       = (hookTimeoutSeconds - 15) * time.Second
)

var blockingCommandOptions = map[string]any{
	"type": "command", "timeout": hookTimeoutSeconds, "onFailure": "block",
}

type preToolUseOutput struct {
	HookEventName            string `json:"hookEventName"`
	PermissionDecision       string `json:"permissionDecision"`
	PermissionDecisionReason string `json:"permissionDecisionReason,omitempty"`
}

func writePreToolUseResponse(w io.Writer, result check.Result) error {
	if result.Decision == "allow" {
		return nil
	}
	return json.NewEncoder(w).Encode(map[string]preToolUseOutput{
		"hookSpecificOutput": {
			HookEventName:            preToolUseEvent,
			PermissionDecision:       result.Decision,
			PermissionDecisionReason: result.Message,
		},
	})
}

func commandHook(command string, options map[string]any) map[string]any {
	handler := maps.Clone(options)
	handler["command"] = command
	return handler
}

func addHookDefaults(handler, options map[string]any) bool {
	if handler["async"] == true {
		return false
	}
	updated := false
	for key, value := range options {
		if _, exists := handler[key]; !exists {
			handler[key] = value
			updated = true
		}
	}
	return updated
}

func Hooks() []check.Agent {
	return []check.Agent{codexAgent, claudeAgent, cursorAgent}
}

func Configurers() []*setup.HookConfigurer {
	return []*setup.HookConfigurer{claudeConfigurer, codexConfigurer, cursorConfigurer}
}

func findCommandHandler(entry map[string]any, match func(map[string]any) bool) map[string]any {
	hooks, _ := entry["hooks"].([]any)
	for _, hook := range hooks {
		if handler, ok := hook.(map[string]any); ok && match(handler) {
			return handler
		}
	}
	return nil
}
