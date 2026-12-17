package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/joseernestoRH/heimdall/backend/internal/agent/runtime"
)

func main() {
	cfg, err := runtime.ParseConfig(os.Args[1:], os.Getenv)
	if err != nil {
		if errors.Is(err, runtime.ErrUsage) {
			fmt.Fprintln(os.Stderr, err.Error())
			os.Exit(2)
		}
		fmt.Fprintf(os.Stderr, "heimdall-agent: %v\n", err)
		os.Exit(2)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if err := runtime.Run(ctx, cfg, logger); err != nil {
		fmt.Fprintf(os.Stderr, "heimdall-agent: %v\n", err)
		os.Exit(1)
	}
}
