package main

import (
	"fmt"

	"github.com/kkd16/parry/internal/agents"
	"github.com/kkd16/parry/internal/paths"
	"github.com/kkd16/parry/internal/policy"
	"github.com/kkd16/parry/internal/ui"
)

type ConfigCmd struct {
	Status ConfigStatusCmd `cmd:"" default:"withargs" hidden:"" help:"Show configuration status."`
	Hook   ConfigHookCmd   `cmd:"" help:"Install Parry hooks in your agent."`
	Notify ConfigNotifyCmd `cmd:"" help:"Configure notifications."`
	Mode   ConfigModeCmd   `cmd:"" help:"View or set enforcement mode."`
}

type ConfigStatusCmd struct{}

func (c *ConfigStatusCmd) Run() error {
	engine, err := paths.LoadPolicy()
	if err != nil {
		ui.Warn("policy not found")
		ui.Info("run " + ui.Boldf("parry init") + " to get started")
		ui.Break()
		return nil
	}
	p := engine.Policy()

	ui.Info("parry configuration")
	ui.Break()

	ui.SectionHeader("Hooks")
	for _, cfg := range agents.Configurers() {
		installed, err := cfg.Installed()
		if err != nil {
			ui.Detail("  "+cfg.Name, ui.Redf("error: %v", err))
			continue
		}
		if installed {
			ui.Detail("  "+cfg.Name, ui.Greenf("installed"))
		} else {
			ui.Detail("  "+cfg.Name, ui.Dimf("not installed"))
		}
	}

	ui.Separator()
	ui.SectionHeader("Notifications")
	if p.NotificationsEnabled() {
		ui.Detail("  provider", ui.Greenf("%s", p.Notifications.Provider))
	} else {
		ui.Detail("  provider", ui.Dimf("none"))
	}

	ui.Separator()
	ui.SectionHeader("Policy")
	ui.Detail("  mode", p.Mode)
	ui.Detail("  rules", fmt.Sprintf("%d", len(p.Rules)))
	ruleCount := 0
	for _, r := range p.Rules {
		ruleCount += r.MatcherCount()
	}
	ui.Detail("  entries", fmt.Sprintf("%d classified", ruleCount))
	ui.Break()
	return nil
}

type ConfigModeCmd struct {
	Mode string `arg:"" optional:"" help:"Mode to set (observe or enforce)."`
}

func (m *ConfigModeCmd) Run() error {
	if m.Mode == "" {
		engine, err := paths.LoadPolicy()
		if err != nil {
			return err
		}
		p := engine.Policy()
		ui.Info("current mode: " + ui.Boldf("%s", p.Mode))
		ui.Break()
		return nil
	}

	if m.Mode != "observe" && m.Mode != "enforce" {
		return fmt.Errorf("invalid mode %q: must be \"observe\" or \"enforce\"", m.Mode)
	}

	path, err := paths.PolicyFile()
	if err != nil {
		return err
	}
	if err := policy.SetMode(path, m.Mode); err != nil {
		return err
	}

	ui.Success("mode set to " + ui.Boldf("%s", m.Mode))
	ui.Break()
	return nil
}
