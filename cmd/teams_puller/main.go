package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"cs2bot/internal/api"
	"cs2bot/internal/config"
	"cs2bot/internal/storage"
)

func main() {
	configPath := flag.String("config", "config.json", "Путь к файлу конфигурации")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *configPath); err != nil {
		slog.Error("Обновление каталога", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, path string) error {
	cfg, err := config.Load(path)
	if err != nil {
		return fmt.Errorf("загрузка конфигурации: %w", err)
	}
	if cfg.PandaToken == "" {
		return fmt.Errorf("не задан pandascore_token")
	}
	db, err := storage.NewStorage(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("открытие БД: %w", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			slog.Error("Закрытие БД", "error", err)
		}
	}()
	teams, err := api.NewClient(cfg.PandaToken, cfg.APIRateLimit).FetchTeams(ctx)
	if err != nil {
		return fmt.Errorf("загрузка каталога: %w", err)
	}
	return db.ApplyCatalog(ctx, teams)
}
