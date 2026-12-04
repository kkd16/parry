package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/kkd16/parry/configs"
	"github.com/kkd16/parry/internal/notify"
	"github.com/kkd16/parry/internal/paths"
	"github.com/kkd16/parry/internal/ui"
	"golang.org/x/term"
)

type InitCmd struct{}

func (i *InitCmd) Run() error {
	dir, err := paths.Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating config dir: %w", err)
	}

	policyPath, err := paths.PolicyFile()
	if err != nil {
		return err
	}
	if _, err := os.Stat(policyPath); err == nil {
		ui.Info("already set up")
		ui.Detail("policy", policyPath)
		ui.Break()
		return nil
	}

	if err := os.WriteFile(policyPath, configs.DefaultPolicy, 0o644); err != nil {
		return fmt.Errorf("writing default policy: %w", err)
	}

	ui.Success("parry is set up")
	ui.Detail("config", dir)
	ui.Detail("policy", policyPath)
	ui.Detail("mode", "observe "+ui.Dimf("(edit policy, then parry validate)"))
	ui.Break()

	if term.IsTerminal(int(os.Stdin.Fd())) {
		wizardHooks()
		wizardNotifications(policyPath)
	}

	return nil
}

func readChoice() string {
	var s string
	_, _ = fmt.Scanln(&s)
	return strings.TrimSpace(s)
}

func wizardNotifications(policyPath string) {
	providers := notify.AllProviders()
	if len(providers) == 0 {
		return
	}

	ui.Info("step 2/2: notifications")
	fmt.Println("   Approve or deny tool calls from your phone via push notifications.")
	fmt.Println()
	for i, p := range providers {
		fmt.Printf("   [%d] %s\n", i+1, p.Name())
	}
	fmt.Println("   [s] skip")
	fmt.Println()
	fmt.Print("   select: ")
	choice := readChoice()

	if choice == "s" || choice == "S" || choice == "" {
		return
	}

	idx := 0
	if _, err := fmt.Sscanf(choice, "%d", &idx); err != nil || idx < 1 || idx > len(providers) {
		ui.Warn("invalid selection, skipping")
		ui.Break()
		return
	}

	result, err := providers[idx-1].RunSetup(policyPath)
	if err != nil {
		ui.Error(fmt.Sprintf("notification setup failed: %v", err))
		return
	}
	renderSetupResult(result)
}
