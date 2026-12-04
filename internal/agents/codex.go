package agents

import (
	"fmt"
	"os"

	"github.com/kkd16/parry/internal/check"
)

type codexHookAgent struct {
	check.HookAgent
}

var codexAgent = &codexHookAgent{check.HookAgent{
	AgentName: "codex",
	EventName: preToolUseEvent,
	ToolMapping: map[string]check.CanonicalTool{
		"Bash":        check.ToolShell,
		"apply_patch": check.ToolFileEdit,
	},
	WriteResponse: writePreToolUseResponse,
}}

func (a *codexHookAgent) Detect(raw map[string]any) bool {
	turn, _ := raw["turn_id"].(string)
	return turn != "" && a.HookAgent.Detect(raw)
}

func (a *codexHookAgent) Parse(raw map[string]any) (*check.ToolCall, error) {
	tc, err := a.HookAgent.Parse(raw)
	if err != nil || tc.Tool == check.ToolUnknown {
		return tc, err
	}
	cwd, _ := tc.ToolInput["workdir"].(string)
	if cwd == "" {
		cwd, _ = os.Getwd()
		tc.ToolInput["workdir"] = cwd
	}
	if tc.Tool == check.ToolFileEdit {
		input, _ := raw["tool_input"].(map[string]any)
		command, ok := input["command"].(string)
		if !ok {
			return nil, fmt.Errorf("%s requires tool_input.command", tc.RawName)
		}
		paths, aliases, err := codexPatchPaths(command, cwd)
		if err != nil {
			return nil, err
		}
		tc.ToolInput["paths"] = paths
		if len(aliases) > 0 {
			tc.ToolInput["resolved_paths"] = aliases
		}
	}
	return tc, nil
}
