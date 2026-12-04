package main

import (
	"fmt"
	"log"
	"net"
	"os"

	"github.com/kkd16/parry/internal/dashboard"
	"github.com/kkd16/parry/internal/paths"
	"github.com/kkd16/parry/internal/ui"
)

type DashboardCmd struct {
	Port  int  `name:"port" short:"p" default:"8080" help:"Port to listen on."`
	Debug bool `name:"debug" short:"d" help:"Print HTTP requests and debug info to stderr."`
}

func (d *DashboardCmd) Run() error {
	policyPath, err := paths.PolicyFile()
	if err != nil {
		return err
	}
	if _, err := os.Stat(policyPath); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("parry is not initialized. Run parry init to create %s", policyPath)
		}
		return fmt.Errorf("checking policy file: %w", err)
	}
	dbPath, err := paths.DBFile()
	if err != nil {
		return err
	}

	var opts []dashboard.Option
	if d.Debug {
		opts = append(opts, dashboard.WithLogger(log.New(os.Stderr, "dashboard: ", log.LstdFlags)))
	}

	srv, err := dashboard.New(dbPath, opts...)
	if err != nil {
		return fmt.Errorf("starting dashboard: %w", err)
	}
	defer func() { _ = srv.Close() }()

	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", d.Port))
	if err != nil {
		return fmt.Errorf("starting dashboard: %w", err)
	}

	ui.Success("dashboard running")
	ui.Detail("url", fmt.Sprintf("http://localhost:%d", listener.Addr().(*net.TCPAddr).Port))
	if d.Debug {
		ui.Detail("debug", "enabled")
	}
	ui.Break()

	return srv.Serve(listener)
}
