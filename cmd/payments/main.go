package main

import (
	"log/slog"
	"os"
)

func main() {
	slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.Info("payments service: not yet implemented")
}
