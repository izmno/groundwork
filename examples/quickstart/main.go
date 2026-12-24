// Command quickstart is a service main: load one struct, then run until the
// process is signaled.
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/Izmno/groundwork/app"
	"github.com/Izmno/groundwork/conf"
)

type Config struct {
	Port     int           `default:"8080"`
	LogLevel slog.Level    `default:"info"`
	Timeout  time.Duration `default:"5s"`
	DB       struct {
		URL string `conf:"required,secret"`
	}
}

func main() {
	if err := run(); err != nil {
		slog.Error("exiting", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := conf.Load[Config](conf.Prefix("orders"))
	if err != nil {
		return err
	}
	a := app.New()
	a.Add(app.RunFunc("worker", func(ctx context.Context) error {
		slog.Info("worker running", "port", cfg.Port, "level", cfg.LogLevel, "timeout", cfg.Timeout)
		<-ctx.Done()
		return nil
	}))
	return a.Run(context.Background())
}
