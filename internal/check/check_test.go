package check_test

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/kkd16/parry/internal/check"
	"github.com/kkd16/parry/internal/check/mocks"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func newHookAgent() *check.HookAgent {
	return &check.HookAgent{
		AgentName: "test-agent",
		EventName: "PreToolUse",
		ToolMapping: map[string]check.CanonicalTool{
			"Bash":  check.ToolShell,
			"Write": check.ToolFileEdit,
			"Read":  check.ToolFileRead,
		},
	}
}

func TestHookAgentDetect(t *testing.T) {
	h := newHookAgent()

	tests := []struct {
		name string
		raw  map[string]any
		want bool
	}{
		{"matching event", map[string]any{"hook_event_name": "PreToolUse"}, true},
		{"different event", map[string]any{"hook_event_name": "PostToolUse"}, false},
		{"missing key", map[string]any{}, false},
		{"non-string value", map[string]any{"hook_event_name": 7}, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, h.Detect(tc.raw))
		})
	}
}

func TestHookAgentParse(t *testing.T) {
	h := newHookAgent()
	for _, tc := range []struct {
		name, rawName, event string
		input                any
		tool                 check.CanonicalTool
		want                 map[string]any
		err                  string
	}{
		{name: "shell", rawName: "Bash", input: map[string]any{"command": "ls"}, tool: check.ToolShell, want: map[string]any{"command": "ls"}},
		{name: "file_path takes precedence", rawName: "Write", input: map[string]any{"file_path": "/tmp/a", "path": "/tmp/b"}, tool: check.ToolFileEdit, want: map[string]any{"path": "/tmp/a"}},
		{name: "path", rawName: "Write", input: map[string]any{"path": "/tmp/b"}, tool: check.ToolFileEdit, want: map[string]any{"path": "/tmp/b"}},
		{name: "read filters", rawName: "Read", input: map[string]any{"glob": "**/*.go", "pattern": "TODO", "ignored": true}, tool: check.ToolFileRead, want: map[string]any{"glob": "**/*.go", "pattern": "TODO"}},
		{name: "unknown tool", rawName: "Custom", input: map[string]any{"nested": map[string]any{"x": 1}}, tool: check.ToolUnknown, want: map[string]any{"nested": map[string]any{"x": 1}}},
		{name: "missing shell input", rawName: "Bash", err: "requires tool_input.command"},
		{name: "invalid shell input", rawName: "Bash", input: "not a map", err: "requires tool_input.command"},
		{name: "invalid command", rawName: "Bash", input: map[string]any{"command": 42}, err: "requires tool_input.command"},
		{name: "missing tool name", err: "missing tool_name"},
		{name: "different event", rawName: "Bash", event: "PostToolUse", err: "expected PreToolUse"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := tc.event
			if event == "" {
				event = h.EventName
			}
			got, err := h.Parse(map[string]any{"hook_event_name": event, "tool_name": tc.rawName, "tool_input": tc.input})
			if tc.err != "" {
				require.ErrorContains(t, err, tc.err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, &check.ToolCall{Tool: tc.tool, RawName: tc.rawName, ToolInput: tc.want}, got)
		})
	}
}

func TestHookAgentRespond(t *testing.T) {
	var got check.Result
	h := &check.HookAgent{
		AgentName: "capture",
		WriteResponse: func(_ io.Writer, r check.Result) error {
			got = r
			return nil
		},
	}
	want := check.Result{Decision: "allow", Message: "ok"}
	require.NoError(t, h.Respond(io.Discard, want))
	require.Equal(t, want, got)
}

func TestParseInput(t *testing.T) {
	t.Run("matching agent", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		m := mocks.NewMockAgent(ctrl)
		tc := &check.ToolCall{Tool: check.ToolShell, RawName: "Bash"}

		m.EXPECT().Detect(gomock.Any()).Return(true)
		m.EXPECT().Parse(gomock.Any()).Return(tc, nil)

		got, agent, err := check.ParseInput(strings.NewReader(`{"tool_name": "Bash"}`), "", m)
		require.NoError(t, err)
		require.Same(t, tc, got)
		require.Same(t, m, agent)
	})

	t.Run("no match", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		m := mocks.NewMockAgent(ctrl)

		m.EXPECT().Detect(gomock.Any()).Return(false)

		_, _, err := check.ParseInput(strings.NewReader(`{}`), "", m)
		require.Error(t, err)
		require.Contains(t, err.Error(), "unrecognized tool call format")
	})

	t.Run("malformed json", func(t *testing.T) {
		_, _, err := check.ParseInput(strings.NewReader("not json"), "")
		require.Error(t, err)
		require.Contains(t, err.Error(), "decoding stdin")
	})

	t.Run("agent parse error is wrapped with name", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		m := mocks.NewMockAgent(ctrl)

		m.EXPECT().Name().Return("failing-agent")
		m.EXPECT().Detect(gomock.Any()).Return(true)
		m.EXPECT().Parse(gomock.Any()).Return(nil, errors.New("boom"))

		_, _, err := check.ParseInput(strings.NewReader(`{}`), "", m)
		require.Error(t, err)
		require.Contains(t, err.Error(), "failing-agent")
		require.Contains(t, err.Error(), "boom")
	})

	t.Run("first match wins", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		first := mocks.NewMockAgent(ctrl)
		second := mocks.NewMockAgent(ctrl)
		tc := &check.ToolCall{Tool: check.ToolShell}

		first.EXPECT().Detect(gomock.Any()).Return(true)
		first.EXPECT().Parse(gomock.Any()).Return(tc, nil)

		got, agent, err := check.ParseInput(strings.NewReader(`{}`), "", first, second)
		require.NoError(t, err)
		require.Same(t, tc, got)
		require.Same(t, first, agent)
	})
}
