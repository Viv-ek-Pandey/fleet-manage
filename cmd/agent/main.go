package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Viv-ek-Pandey/fleet-config-service/internal/agent"
)

func main() {
	os.Exit(run())
}

func run() int {
	return runWithArgs(os.Args[1:])
}

func runWithArgs(args []string) int {
	flags := flag.NewFlagSet("agent", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	healthcheck := flags.Bool("healthcheck", false, "check whether the agent state directory is writable")
	if err := flags.Parse(args); err != nil {
		return 1
	}
	if *healthcheck {
		stateDir := os.Getenv("FLEET_STATE_DIR")
		if stateDir == "" {
			stateDir = "/var/lib/agent"
		}
		if err := checkStateDirWritable(stateDir); err != nil {
			return 1
		}
		return 0
	}

	config, err := agent.LoadConfig(os.LookupEnv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: config.LogLevel}))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	client := agent.NewHTTPClient(config)
	defer client.CloseIdleConnections()
	deps := agent.Dependencies{
		Config:  config,
		Fetcher: client,
		Store:   agent.FileStore{Dir: config.StateDir},
		Logger:  logger,
		Random:  agent.NewRandomSource(),
		Sleeper: agent.TimerSleeper{},
		Now:     time.Now,
	}
	if err := agent.Run(ctx, deps); err != nil {
		logger.Error("agent stopped", "reason", err)
		return 1
	}
	return 0
}

func checkStateDirWritable(stateDir string) error {
	info, err := os.Stat(stateDir)
	if err != nil {
		return fmt.Errorf("inspect state directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("state path is not a directory")
	}
	temp, err := os.CreateTemp(stateDir, ".healthcheck-*")
	if err != nil {
		return fmt.Errorf("create state healthcheck file: %w", err)
	}
	name := temp.Name()
	if err := temp.Close(); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("close state healthcheck file: %w", err)
	}
	if err := os.Remove(name); err != nil {
		return fmt.Errorf("remove state healthcheck file %q: %w", filepath.Base(name), err)
	}
	return nil
}
