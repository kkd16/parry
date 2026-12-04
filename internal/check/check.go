package check

//go:generate go tool mockgen -destination=mocks/agent.go -package=mocks github.com/kkd16/parry/internal/check Agent

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"strings"
)

const (
	ExitAllow = 0
	ExitBlock = 2
)

type CanonicalTool string

const (
	ToolShell    CanonicalTool = "shell"
	ToolFileEdit CanonicalTool = "file_edit"
	ToolFileRead CanonicalTool = "file_read"
	ToolUnknown  CanonicalTool = "unknown"
)

type ToolCall struct {
	Tool      CanonicalTool  `json:"tool"`
	RawName   string         `json:"raw_name"`
	ToolInput map[string]any `json:"tool_input"`
}

func PathList(value any) []string {
	if paths, ok := value.([]string); ok {
		return paths
	}
	values, _ := value.([]any)
	paths := make([]string, 0, len(values))
	for _, v := range values {
		if path, ok := v.(string); ok && path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}

func (tc *ToolCall) Summary() string {
	if cmd, _ := tc.ToolInput["command"].(string); cmd != "" {
		return cmd
	}
	if tc.Tool == ToolFileEdit {
		if paths := PathList(tc.ToolInput["paths"]); len(paths) > 0 {
			return tc.RawName + " " + strings.Join(paths, ", ")
		}
	}
	return tc.RawName
}

type Result struct {
	Decision string
	Message  string
}

type Agent interface {
	Name() string
	Detect(raw map[string]any) bool
	Parse(raw map[string]any) (*ToolCall, error)
	Respond(w io.Writer, result Result) error
}

func normalizeInput(canonical CanonicalTool, raw map[string]any) map[string]any {
	input := make(map[string]any)
	switch canonical {
	case ToolShell:
		input["command"], _ = raw["command"].(string)
	case ToolFileEdit, ToolFileRead:
		for _, key := range []string{"file_path", "path", "notebook_path"} {
			if path, ok := raw[key].(string); ok {
				input["path"] = path
				break
			}
		}
		if g, ok := raw["glob"].(string); ok {
			input["glob"] = g
		}
		if p, ok := raw["pattern"].(string); ok {
			input["pattern"] = p
		}
	default:
		maps.Copy(input, raw)
	}
	return input
}

type HookAgent struct {
	AgentName     string
	EventName     string
	ToolMapping   map[string]CanonicalTool
	WriteResponse func(w io.Writer, result Result) error
}

func (h *HookAgent) Name() string { return h.AgentName }

func (h *HookAgent) Detect(raw map[string]any) bool {
	event, _ := raw["hook_event_name"].(string)
	return event == h.EventName
}

func (h *HookAgent) Parse(raw map[string]any) (*ToolCall, error) {
	if !h.Detect(raw) {
		return nil, fmt.Errorf("expected %s hook event", h.EventName)
	}
	toolName, _ := raw["tool_name"].(string)
	if toolName == "" {
		return nil, fmt.Errorf("missing tool_name")
	}
	rawInput, _ := raw["tool_input"].(map[string]any)
	tool, ok := h.ToolMapping[toolName]
	if !ok || (toolName == "Monitor" && rawInput["command"] == nil) {
		tool = ToolUnknown
	}
	if _, ok := rawInput["command"].(string); tool == ToolShell && !ok {
		return nil, fmt.Errorf("%s requires tool_input.command", toolName)
	}
	input := normalizeInput(tool, rawInput)
	tc := &ToolCall{Tool: tool, RawName: toolName, ToolInput: input}
	if tool == ToolUnknown {
		return tc, nil
	}
	workdir := hookWorkdir(raw, rawInput, tool)
	if toolName == "Glob" {
		if pattern, ok := input["pattern"]; ok && input["glob"] == nil {
			input["glob"] = pattern
		}
		path, _ := input["path"].(string)
		if dir := resolveToolDirectory(workdir, path); dir != "" {
			workdir = dir
			input["path"] = dir
		}
	}
	if workdir != "" {
		input["workdir"] = workdir
	}
	return tc, nil
}

func hookWorkdir(raw, input map[string]any, tool CanonicalTool) string {
	workdir, _ := raw["cwd"].(string)
	if !filepath.IsAbs(workdir) {
		workdir = ""
		if roots := PathList(raw["workspace_roots"]); len(roots) == 1 && filepath.IsAbs(roots[0]) {
			workdir = roots[0]
		}
	}
	if tool == ToolShell {
		for _, key := range []string{"working_directory", "cwd"} {
			path, _ := input[key].(string)
			if dir := resolveToolDirectory(workdir, path); dir != "" {
				return dir
			}
		}
	}
	return workdir
}

func resolveToolDirectory(workdir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	if path != "" && workdir != "" {
		return filepath.Join(workdir, path)
	}
	return ""
}

func (h *HookAgent) Respond(w io.Writer, result Result) error {
	return h.WriteResponse(w, result)
}

func ParseInput(r io.Reader, name string, agents ...Agent) (*ToolCall, Agent, error) {
	var raw map[string]any
	decoder := json.NewDecoder(r)
	if err := decoder.Decode(&raw); err != nil {
		return nil, nil, fmt.Errorf("decoding stdin: %w", err)
	}
	if raw == nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		return nil, nil, fmt.Errorf("decoding stdin: expected a single JSON object")
	}

	for _, a := range agents {
		if (name == "" && a.Detect(raw)) || (name != "" && name == a.Name()) {
			tc, err := a.Parse(raw)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", a.Name(), err)
			}
			return tc, a, nil
		}
	}

	if name != "" {
		return nil, nil, fmt.Errorf("unknown hook agent %q", name)
	}
	return nil, nil, fmt.Errorf("unrecognized tool call format")
}
