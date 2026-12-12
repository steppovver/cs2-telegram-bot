package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"cs2bot/internal/api"
	"cs2bot/internal/bot"
	"cs2bot/internal/config"
	"cs2bot/internal/hltv"
	"cs2bot/internal/storage"
	"cs2bot/internal/youtube"

	"github.com/lmittmann/tint"
	"gopkg.in/telebot.v3"
)

func main() {
	configPath := flag.String("config", "config.json", "Путь к файлу конфигурации")
	showVersion := flag.Bool("version", false, "Показать версию сборки и выйти")
	flag.Parse()

	if *showVersion {
		fmt.Printf("cs2bot %s\nсборка: %s\nкоммит: %s\n", bot.Version, bot.BuildDate, bot.BuildCommit)
		return
	}

	if err := run(*configPath); err != nil {
		slog.Error("Ошибка запуска бота", "error", err)
		os.Exit(1)
	}
}

func run(configPath string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("загрузка конфигурации: %w", err)
	}

	logLevel := slog.LevelInfo
	if cfg.Debug {
		logLevel = slog.LevelDebug
	}

	slog.SetDefault(slog.New(tint.NewTextHandler(os.Stdout, &tint.Options{
		Level:      logLevel,
		TimeFormat: time.TimeOnly,
	})))

	if cfg.TelegramToken == "" || cfg.PandaToken == "" {
		return fmt.Errorf("не заданы telegram_token или pandascore_token")
	}

	searchProvider, ok := config.NormalizeSearchProvider(cfg.SearchProvider)
	if !ok {
		slog.Warn("Неизвестный search_provider, резолвер ссылок HLTV выключен", slog.String("value", cfg.SearchProvider))
	}
	hltvSearch, err := hltv.NewSearchProvider(searchProvider, cfg.SearchBaseURL)
	if err != nil {
		return fmt.Errorf("Ошибка настройки поиска ссылок HLTV: %w", err)
	}
	db, err := storage.NewStorage(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("Ошибка инициализации БД: %w", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			slog.Error("Закрытие БД", "error", err)
		}
	}()

	pandaClient := api.NewClient(cfg.PandaToken, cfg.APIRateLimit)

	poller, err := bot.NewTelegramPoller(cfg)
	if err != nil {
		return fmt.Errorf("Ошибка настройки режима Telegram: %w", err)
	}

	tb, err := telebot.NewBot(telebot.Settings{
		Token:       cfg.TelegramToken,
		Client:      &http.Client{Timeout: 15 * time.Second},
		Synchronous: true,
		OnError: func(err error, _ telebot.Context) {
			slog.Warn("Ошибка Telegram", "error", bot.RedactToken(err, cfg.TelegramToken))
		},
		Poller: poller,
	})
	if err != nil {
		if wp, ok := poller.(*bot.WebhookPoller); ok {
			if closeErr := wp.Close(); closeErr != nil {
				slog.Warn("Закрытие webhook", "error", closeErr)
			}
		}
		return fmt.Errorf("создание бота: %s", bot.RedactToken(err, cfg.TelegramToken))
	}

	bot.PrepareTelegramMode(tb, cfg)

	if err := tb.SetCommands([]telebot.Command{
		{Text: "start", Description: "Открыть главное меню"},
	}); err != nil {
		tb.OnError(err, nil)
	}

	botApp := bot.New(tb, db, pandaClient, cfg.DefaultTeams, cfg.DigestPresetHours, cfg.AdminIDs)
	botApp.RegisterHandlers()

	hltvResolver := hltv.NewResolver(db, hltvSearch)
	youtubeResolver := youtube.NewResolver(db, nil)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var wg sync.WaitGroup
	wg.Go(func() { botApp.StartPoller(ctx, time.Duration(cfg.PollIntervalSec)*time.Second) })
	wg.Go(func() { hltvResolver.Start(ctx) })
	wg.Go(func() { youtubeResolver.Start(ctx) })
	wg.Go(func() { botApp.StartMatchReminders(ctx) })
	wg.Go(func() { botApp.StartBroadcaster(ctx) })
	wg.Go(func() { botApp.StartDailyDigest(ctx) })
	wg.Go(botApp.Start)
	slog.Info("Бот запущен")
	<-ctx.Done()
	stop()
	botApp.Stop()
	wg.Wait()
	slog.Info("Сервис остановлен")
	return nil
}
