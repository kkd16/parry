package policy

import (
	"path/filepath"

	"github.com/kkd16/parry/internal/check"
	"github.com/kkd16/parry/internal/shellparse"
)

type MatchedRule struct {
	Action      Action     `json:"action"`
	Entry       *RuleEntry `json:"entry,omitempty"`
	Specificity int        `json:"specificity"`
	IsDefault   bool       `json:"is_default"`
}

type CommandExplanation struct {
	Command shellparse.Command `json:"-"`
	Binary  string             `json:"binary"`
	Action  Action             `json:"action"`
	Matched MatchedRule        `json:"matched"`
}

type ProtectedHit struct {
	Pattern string `json:"pattern"`
	Arg     string `json:"arg"`
}

type Explanation struct {
	Action     Action               `json:"action"`
	Tool       string               `json:"tool"`
	Default    Action               `json:"default"`
	Unresolved bool                 `json:"unresolved"`
	Protected  *ProtectedHit        `json:"protected,omitempty"`
	Commands   []CommandExplanation `json:"commands,omitempty"`
}

func (p *Policy) Explain(tool check.CanonicalTool, toolInput map[string]any) Explanation {
	if p == nil {
		return Explanation{Action: Block, Tool: string(tool)}
	}

	ex := Explanation{
		Tool:    string(tool),
		Default: p.ToolDefaultAction(string(tool)),
	}
	ex.Action = ex.Default
	workdir, _ := toolInput["workdir"].(string)
	var cmds []shellparse.Command
	var paths []string

	switch tool {
	case check.ToolShell:
		cmd, _ := toolInput["command"].(string)
		if cmd == "" {
			return ex
		}

		cmds = shellparse.Parse(cmd)
		if shellparse.HasUnresolved(cmds) {
			ex.Unresolved = true
			ex.Action = Block
			return ex
		}

		paths = pathCandidates(shellparse.ExtractArgs(cmds), workdir)
	case check.ToolFileEdit, check.ToolFileRead:
		for _, key := range []string{"path", "glob"} {
			if v, _ := toolInput[key].(string); v != "" {
				paths = append(paths, v)
			}
		}
		paths = pathCandidates(append(paths, check.PathList(toolInput["paths"])...), workdir)
		paths = append(paths, check.PathList(toolInput["resolved_paths"])...)
	}
	if pattern, arg, ok := p.FirstProtected(paths); ok {
		ex.Protected = &ProtectedHit{Pattern: pattern, Arg: arg}
		ex.Action = Block
		return ex
	}
	if len(cmds) > 0 {
		var worst Action
		for _, cmd := range cmds {
			ce := p.explainShellCommand(cmd)
			worst = strictest(worst, ce.Action)
			ex.Commands = append(ex.Commands, ce)
		}
		ex.Action = worst
	}

	return ex
}

func pathCandidates(paths []string, workdir string) []string {
	candidates := make([]string, 0, 2*len(paths))
	hasWorkdir := filepath.IsAbs(workdir)
	for _, path := range paths {
		candidates = append(candidates, path)
		if hasWorkdir && !filepath.IsAbs(path) {
			candidates = append(candidates, filepath.Join(workdir, path))
		}
		if clean := filepath.Clean(path); clean != path {
			candidates = append(candidates, clean)
		}
	}
	return candidates
}

func (p *Policy) explainShellCommand(cmd shellparse.Command) CommandExplanation {
	fallback := p.ToolDefaultAction("shell")
	ce := CommandExplanation{Command: cmd, Binary: cmd.Binary}

	rule := p.Rules["shell"]
	if rule == nil {
		ce.Action = fallback
		ce.Matched = MatchedRule{Action: fallback, IsDefault: true}
		return ce
	}

	action, m := matchBinaryDetail(cmd, rule.byBinary, fallback)
	ce.Action = action
	if m == nil {
		ce.Matched = MatchedRule{Action: action, IsDefault: true}
		return ce
	}
	ce.Matched = MatchedRule{Action: m.Action, Entry: &m.Entry, Specificity: m.Specificity}
	return ce
}
