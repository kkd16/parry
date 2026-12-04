package main

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/kkd16/parry/internal/paths"
	"github.com/kkd16/parry/internal/policy"
	"github.com/kkd16/parry/internal/ui"
)

type ValidateCmd struct{}

func (v *ValidateCmd) Run() error {
	path, err := paths.PolicyFile()
	if err != nil {
		return err
	}
	engine := policy.NewEngine()
	if err := engine.Load(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("no policy file at %s. Run parry init first", path)
		}
		return fmt.Errorf("validating policy: %w", err)
	}

	p := engine.Policy()
	ui.Success("policy looks good")
	ui.Detail("file", path)
	ui.Detail("mode", p.Mode)
	ui.Detail("rules", fmt.Sprintf("%d", len(p.Rules)))

	ruleCount := 0
	for _, r := range p.Rules {
		ruleCount += r.MatcherCount()
	}
	ui.Detail("entries", fmt.Sprintf("%d classified", ruleCount))
	ui.Detail("parry paths", fmt.Sprintf("%d protected", len(p.ParryPaths)))
	ui.Detail("user paths", fmt.Sprintf("%d protected", len(p.ProtectedPaths)))
	ui.Break()
	return nil
}
