package main

import (
	"context"
	"fmt"
	"os"

	"github.com/kkd16/parry/internal/agents"
	"github.com/kkd16/parry/internal/check"
	"github.com/kkd16/parry/internal/paths"
	"github.com/kkd16/parry/internal/runtime"
	"github.com/kkd16/parry/internal/ui"
)

type CheckCmd struct {
	Agent string `help:"Select the hook protocol explicitly."`
}

func (c *CheckCmd) Run() error {
	tc, agent, err := check.ParseInput(os.Stdin, c.Agent, agents.Hooks()...)
	if err != nil {
		failCheck(err)
	}

	engine, err := paths.LoadPolicy()
	if err != nil {
		failCheck(err)
	}

	dbPath, err := paths.DBFile()
	if err != nil {
		failCheck(err)
	}
	rt := runtime.New(engine, dbPath)
	ctx, cancel := context.WithTimeout(context.Background(), agents.CheckTimeout)
	defer cancel()
	v := rt.Decide(ctx, tc)

	ui.LogCheck(v.Action, tc.Summary())
	if err := agent.Respond(os.Stdout, check.Result{Decision: v.Respond, Message: v.Message}); err != nil {
		failCheck(fmt.Errorf("encoding response: %w", err))
	}
	return nil
}

func failCheck(err error) {
	ui.Error(err.Error())
	os.Exit(check.ExitBlock)
}
