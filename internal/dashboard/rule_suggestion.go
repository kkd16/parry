package dashboard

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/kkd16/parry/internal/check"
	"github.com/kkd16/parry/internal/policy"
	"github.com/kkd16/parry/internal/shellparse"
	"github.com/kkd16/parry/internal/store"
)

type ruleSuggestion struct {
	Tool      string `json:"tool"`
	Action    string `json:"action"`
	YAML      string `json:"yaml"`
	Duplicate bool   `json:"duplicate"`
	Warning   string `json:"warning,omitempty"`
}

func (s *Server) handleRuleSuggestion(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	eventID := intParam(q.Get("event_id"), 0, 0, 1_000_000_000)
	if eventID <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "event_id is required"})
		return
	}

	action := policy.Action(q.Get("action"))
	if !isSuggestionAction(action) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "action must be allow, confirm, or block"})
		return
	}

	ev, err := s.store.GetEvent(eventID)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "event not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	p, err := s.loadPolicy()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	suggestion := suggestRule(ev, p, action)
	writeJSON(w, http.StatusOK, suggestion)
}

func suggestRule(ev *store.EventRow, p *policy.Policy, action policy.Action) ruleSuggestion {
	tool := ev.ToolName
	switch tool {
	case "shell":
		return suggestShellRule(ev, p, action)
	case "file_read", "file_edit":
		return suggestFileRule(ev, p, action, tool)
	default:
		return ruleSuggestion{
			Tool:    tool,
			Action:  string(action),
			YAML:    fmt.Sprintf("# No precise policy rule can be suggested for %q yet.\n", ev.ToolName),
			Warning: "Parry does not have structured rules for this tool type yet.",
		}
	}
}

func suggestShellRule(ev *store.EventRow, p *policy.Policy, action policy.Action) ruleSuggestion {
	explanation := p.Explain(check.ToolShell, ev.ToolInput)
	if suggestion, ok := preRuleShellSuggestion(explanation, action); ok {
		return suggestion
	}

	selected := suggestionCommand(ev, p, explanation.Commands, action)
	cmd := selected.Command
	entry := policy.RuleEntry{Binary: cmd.Binary}
	if entry.Binary == "" {
		return ruleSuggestion{
			Tool:    "shell",
			Action:  string(action),
			YAML:    "# No shell binary was captured for this event.\n",
			Warning: "A shell rule needs a binary name.",
		}
	}

	entry.Positional = suggestedPositionals(p, entry.Binary, cmd.Positional)
	entry.Flags = suggestedSemanticFlags(p, entry.Binary, cmd)

	return ruleSuggestion{
		Tool:      "shell",
		Action:    string(action),
		YAML:      shellRuleYAML(action, entry),
		Duplicate: selected.Action == action,
		Warning:   shellWarning(entry),
	}
}

func preRuleShellSuggestion(explanation policy.Explanation, action policy.Action) (ruleSuggestion, bool) {
	if explanation.Unresolved {
		return ruleSuggestion{
			Tool:      "shell",
			Action:    string(action),
			YAML:      "# No precise policy rule can be suggested for this shell command.\n",
			Duplicate: action == policy.Block,
			Warning:   "This command contains unresolved shell syntax; Parry blocks it before binary rules are evaluated.",
		}, true
	}

	if hit := explanation.Protected; hit != nil {
		if action == policy.Block {
			yaml := "protected_paths:\n  - " + yamlScalar(hit.Arg) + "\n"
			return ruleSuggestion{
				Tool:      "shell",
				Action:    string(action),
				YAML:      yaml,
				Duplicate: true,
				Warning:   "protected_paths applies before shell rules.",
			}, true
		}
		return ruleSuggestion{
			Tool:      "shell",
			Action:    string(action),
			YAML:      "# No shell allow/confirm rule can override protected_paths for this command.\n",
			Duplicate: false,
			Warning:   "This command touches a protected path; protected_paths is evaluated before shell rules.",
		}, true
	}

	return ruleSuggestion{}, false
}

func suggestionCommand(ev *store.EventRow, p *policy.Policy, commands []policy.CommandExplanation, action policy.Action) policy.CommandExplanation {
	if len(commands) == 0 {
		cmd := shellparse.Command{Binary: ev.Binary, Resolved: ev.Binary != ""}
		return policy.CommandExplanation{Command: cmd, Action: p.ShellCommandAction(cmd)}
	}

	triggerAction := policy.Action(ev.Action)
	if !isSuggestionAction(triggerAction) {
		triggerAction = action
	}
	for _, command := range commands {
		if command.Action == triggerAction {
			return command
		}
	}
	for _, command := range commands {
		if command.Binary == ev.Binary {
			return command
		}
	}
	return commands[0]
}

func positionalPrefix(rule, cmd []string) bool {
	if len(rule) > len(cmd) {
		return false
	}
	for i := range rule {
		if rule[i] != cmd[i] {
			return false
		}
	}
	return true
}

func isSuggestionAction(action policy.Action) bool {
	return action == policy.Allow || action == policy.Confirm || action == policy.Block
}

func suggestedPositionals(p *policy.Policy, binary string, positional []string) []string {
	if len(positional) == 0 {
		return nil
	}
	rule := p.Rules["shell"]
	if rule == nil {
		return nil
	}

	var best []string
	for _, entry := range rule.Entries() {
		if entry.Binary != binary || len(entry.Positional) == 0 {
			continue
		}
		if len(entry.Positional) > len(best) && positionalPrefix(entry.Positional, positional) {
			best = entry.Positional
		}
	}
	if len(best) > 0 {
		return append([]string(nil), best...)
	}
	return nil
}

func suggestedSemanticFlags(p *policy.Policy, binary string, cmd shellparse.Command) []string {
	rule := p.Rules["shell"]
	if rule == nil || rule.FlagEquivalents == nil {
		return nil
	}
	equivalents := rule.FlagEquivalents[binary]
	if len(equivalents) == 0 {
		return nil
	}

	names := make([]string, 0, len(equivalents))
	for name := range equivalents {
		names = append(names, name)
	}
	slices.Sort(names)

	var out []string
	for _, name := range names {
		for _, form := range equivalents[name] {
			short, long := shellparse.ClassifyFlagForm(form)
			if short != "" && cmd.ShortFlags[short] {
				out = append(out, name)
				break
			}
			if long != "" && cmd.LongFlags[long] {
				out = append(out, name)
				break
			}
		}
	}
	return out
}

func shellRuleYAML(action policy.Action, entry policy.RuleEntry) string {
	var b strings.Builder
	b.WriteString("rules:\n")
	b.WriteString("  shell:\n")
	b.WriteString("    " + string(action) + ":\n")
	b.WriteString("      - binary: " + yamlScalar(entry.Binary) + "\n")
	if len(entry.Positional) > 0 {
		b.WriteString("        positional: " + yamlInlineList(entry.Positional) + "\n")
	}
	if len(entry.Flags) > 0 {
		b.WriteString("        flags: " + yamlInlineList(entry.Flags) + "\n")
	}
	return b.String()
}

func shellWarning(entry policy.RuleEntry) string {
	if len(entry.Positional) == 0 && len(entry.Flags) == 0 {
		return "This rule applies to every invocation of this binary."
	}
	return ""
}

func suggestFileRule(ev *store.EventRow, p *policy.Policy, action policy.Action, tool string) ruleSuggestion {
	input := ev.ToolInput
	if ev.File != "" && input["path"] == nil && input["paths"] == nil {
		input = make(map[string]any, len(ev.ToolInput)+1)
		maps.Copy(input, ev.ToolInput)
		input["path"] = ev.File
	}
	explanation := p.Explain(check.CanonicalTool(tool), input)
	target := fileSuggestionTarget(ev)
	if hit := explanation.Protected; hit != nil {
		target = hit.Arg
	}
	duplicate := explanation.Action == action

	if action == policy.Block && target != "" {
		yaml := "protected_paths:\n  - " + yamlScalar(target) + "\n"
		return ruleSuggestion{
			Tool:      tool,
			Action:    string(action),
			YAML:      yaml,
			Duplicate: duplicate,
			Warning:   "protected_paths applies across shell, file reads, and file edits.",
		}
	}

	yaml := "rules:\n  " + tool + ":\n    default_action: " + string(action) + "\n"
	warning := "File rules currently support only default actions; this applies to every " + tool + " event."
	if target == "" {
		warning = "No file path was captured. " + warning
	}
	return ruleSuggestion{
		Tool:      tool,
		Action:    string(action),
		YAML:      yaml,
		Duplicate: duplicate,
		Warning:   warning,
	}
}

func fileSuggestionTarget(ev *store.EventRow) string {
	if ev.File != "" {
		return ev.File
	}
	if path, _ := ev.ToolInput["path"].(string); path != "" {
		return path
	}
	glob, _ := ev.ToolInput["glob"].(string)
	return glob
}

func yamlInlineList(values []string) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, yamlScalar(v))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func yamlScalar(s string) string {
	return fmt.Sprintf("%q", s)
}
