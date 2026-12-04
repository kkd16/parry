package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/kkd16/parry/internal/agents"
	"github.com/kkd16/parry/internal/setup"
	"github.com/kkd16/parry/internal/ui"
	"golang.org/x/term"
)

type ConfigHookCmd struct {
	Agent string `arg:"" optional:"" help:"Agent to configure (claude, codex, cursor)."`
}

func (h *ConfigHookCmd) Run() error {
	configurers := agents.Configurers()
	if h.Agent != "" {
		var names []string
		for _, cfg := range configurers {
			if cfg.Name == h.Agent {
				return installHooks(cfg)
			}
			names = append(names, cfg.Name)
		}
		return fmt.Errorf("unknown agent %q (available: %s)", h.Agent, strings.Join(names, ", "))
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return fmt.Errorf("agent argument required in non-interactive mode")
	}

	ui.Info("select an agent to configure")
	selected, err := selectHookAgents(configurers, "q")
	if err != nil {
		return err
	}
	return installHooks(selected...)
}

func wizardHooks() {
	ui.Info("step 1/2: hook setup")
	fmt.Println("   Install parry hooks to check tool calls exposed by your agent.")
	selected, err := selectHookAgents(agents.Configurers(), "s")
	if err != nil {
		ui.Warn("invalid selection, skipping")
		ui.Break()
		return
	}
	if err := installHooks(selected...); err != nil {
		ui.Error(err.Error())
	}
}

func selectHookAgents(configurers []*setup.HookConfigurer, skip string) ([]*setup.HookConfigurer, error) {
	fmt.Println()
	for i, cfg := range configurers {
		fmt.Printf("   [%d] %s\n", i+1, cfg.Name)
	}
	fmt.Println("   [a] all")
	if skip == "s" {
		fmt.Println("   [s] skip")
	}
	fmt.Println()
	fmt.Print("   select: ")
	choice := strings.ToLower(readChoice())
	switch choice {
	case "", skip:
		return nil, nil
	case "a":
		return configurers, nil
	}
	index, err := strconv.Atoi(choice)
	if err != nil || index < 1 || index > len(configurers) {
		return nil, fmt.Errorf("invalid selection")
	}
	return configurers[index-1 : index], nil
}

func installHooks(configurers ...*setup.HookConfigurer) error {
	var errs []error
	for _, cfg := range configurers {
		path, status, err := cfg.Install()
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", cfg.Name, err))
			continue
		}
		switch status {
		case setup.AlreadyInstalled:
			ui.Info("parry hook already configured for " + cfg.Name)
		case setup.Installed:
			ui.Success("parry hook installed for " + cfg.Name)
		case setup.Updated:
			ui.Success("parry hook updated for " + cfg.Name)
		}
		ui.Detail("config", path)
		if cfg.Name == "codex" {
			ui.Info("open Codex CLI and trust the Parry hook in /hooks")
		}
		ui.Break()
	}
	return errors.Join(errs...)
}
