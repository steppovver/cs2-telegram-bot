package bot

import (
	"context"
	"sync"
	"time"

	"cs2bot/internal/config"
	"cs2bot/internal/domain"

	"gopkg.in/telebot.v3"
)

type Storage interface {
	GetUserSubscriptions(userID int64) ([]domain.TeamInfo, error)
	GetSubscribedTeamIDs() ([]string, error)
	GetScheduleMatches(userID int64, untilUnix int64, withTournaments bool) (live, upcoming []domain.Match, err error)
	GetScoreMatches(userID int64, withTournaments bool) ([]domain.Match, error)
	GetMatchesForReminder() ([]domain.Match, error)
	GetMatchFans(teamAID, teamBID int) ([]domain.MatchFan, error)
	ProcessMatch(m domain.Match) (domain.MatchChange, error)
	GetUpcomingMatches(ctx context.Context) ([]domain.Match, error)
	DeleteMatch(ctx context.Context, id int) error
	MarkMatchAsNotified(ctx context.Context, match domain.Match) error
	CleanOldMatches()
	CleanStaleRunningMatches(apiMatchIDs map[int]bool)
	Subscribe(userID, teamID int64, teamName string, favorite bool) error
	Unsubscribe(userID, teamID int64) error
	RemoveUser(userID int64) error
	GetStats() (domain.BotStats, error)
	SearchTeams(query string) ([]domain.SearchedTeam, error)
	GetTeamsByIDs(ids []int) ([]domain.TeamInfo, error)
	GetDigestSettings(userID int64) (domain.DigestSettings, error)
	SetDigestEnabled(userID int64, enabled bool) error
	SetDigestHour(userID int64, hour int) error
	GetUserOffset(userID int64) (int, error)
	SetUserOffset(userID int64, offset int) error
	GetUserOffsets(userIDs []int64) (map[int64]int, error)
	GetDigestDueUsers(hourUTC int, slot string) ([]domain.DigestDueUser, error)
	MarkDigestSent(userID int64, date string) error
	GetHLTVURLs(matchIDs []int) (map[int]string, error)
	FillStreamChannels(matches []domain.Match)
	GetTournamentsForUser(userID int64) ([]domain.TournamentInfo, error)
	SubscribeTournament(userID int64, tournamentID int) error
	UnsubscribeTournament(userID int64, tournamentID int) error
	HasTournamentSubscriptions(userID int64) (bool, error)
	GetUsersByTournamentID(tournamentID int) ([]int64, error)
	GetActiveSubscribedTournamentIDs() ([]string, error)
	CleanFinishedTournaments()
}

type PandaClient interface {
	FetchMatchByID(ctx context.Context, id int) (*domain.Match, error)
	FetchMatchesByTeamIDs(ctx context.Context, teamIDs []string, since time.Time) ([]domain.Match, error)
	FetchMatchesBySerieIDs(ctx context.Context, serieIDs []string, since time.Time) ([]domain.Match, error)
	// APIUsage: запросов за текущий UTC-час (локальный счётчик), последний
	// остаток лимита (-1 если ответов еще не было) и лимит в час из конфига.
	APIUsage() (used, remaining, limit int)
}

type BroadcastTask struct {
	UserID int64
	Text   string
}

// Version, BuildDate и BuildCommit подставляются при сборке через ldflags
// (см. deploy/deploy.sh). По умолчанию — dev-сборка.
var (
	Version     = "dev"
	BuildDate   = "unknown"
	BuildCommit = "unknown"
)

type Bot struct {
	handlers [8]chan func()

	telebot      *telebot.Bot
	storage      Storage
	panda        PandaClient
	defaultTeams []domain.TeamInfo

	broadcastCh chan BroadcastTask

	mainMenu       *telebot.ReplyMarkup
	btnSchedule    telebot.Btn
	btnScore       telebot.Btn
	btnSubscribe   telebot.Btn
	btnTournaments telebot.Btn
	btnDigest      telebot.Btn

	awaitingHour   map[int64]bool
	awaitingHourMu sync.Mutex

	awaitingTZ   map[int64]bool
	awaitingTZMu sync.Mutex

	digestHours []int

	// apiWarnMu защищает гистерезис запаса лимита и уведомление админам.
	apiWarnMu         sync.Mutex
	apiWarnAt         time.Time // последнее сообщение админам; throttle раз в час
	apiPaceRestricted bool      // выключили динамику на ≤ headroom, ждём остаток > target
	pollFallback      time.Duration

	// pollPace* — последняя пауза живого поллера для строки в /admin.
	pollPaceMu         sync.Mutex
	pollPaceKnown      bool
	pollPaceDelay      time.Duration
	pollPaceMode       pollPaceMode
	pollPaceRestricted bool

	admins map[int64]bool
}

func New(b *telebot.Bot, s Storage, p PandaClient, defaultTeams []domain.TeamInfo, digestPresetHours []int, adminIDs []int64) *Bot {
	menu := &telebot.ReplyMarkup{ResizeKeyboard: true, IsPersistent: true}
	admins := make(map[int64]bool, len(adminIDs))
	for _, id := range adminIDs {
		admins[id] = true
	}
	botApp := &Bot{
		telebot:        b,
		storage:        s,
		panda:          p,
		defaultTeams:   defaultTeams,
		digestHours:    config.NormalizeDigestHours(digestPresetHours),
		admins:         admins,
		awaitingHour:   make(map[int64]bool),
		awaitingTZ:     make(map[int64]bool),
		broadcastCh:    make(chan BroadcastTask, 10000),
		mainMenu:       menu,
		btnSchedule:    menu.Text("📅 Узнать расписание"),
		btnScore:       menu.Text("📊 Счет матчей"),
		btnSubscribe:   menu.Text("🔔 Подписки на команды"),
		btnTournaments: menu.Text("🏆 Подписки на турниры"),
		btnDigest:      menu.Text("⏰ Дайджест"),
	}

	botApp.mainMenu.Reply(
		botApp.mainMenu.Row(botApp.btnSchedule),
		botApp.mainMenu.Row(botApp.btnScore),
		botApp.mainMenu.Row(botApp.btnSubscribe, botApp.btnTournaments),
		botApp.mainMenu.Row(botApp.btnDigest),
	)

	return botApp
}

func (b *Bot) RegisterHandlers() {
	// Синхронный telebot передаёт работу ограниченному числу обработчиков.
	// Один отправитель всегда попадает к одному работнику, в порядке приёма.
	b.telebot.Use(func(next telebot.HandlerFunc) telebot.HandlerFunc {
		return func(c telebot.Context) error {
			var id uint64
			if sender := c.Sender(); sender != nil {
				id = uint64(sender.ID)
			}
			b.handlers[id%uint64(len(b.handlers))] <- func() {
				if err := next(c); err != nil {
					b.telebot.OnError(err, c)
				}
			}
			return nil
		}
	}, b.loggingMiddleware)

	b.telebot.Handle("/start", b.handleStart)
	b.telebot.Handle("/version", b.handleVersion)
	b.telebot.Handle("/admin", b.handleAdmin)
	b.telebot.Handle(&b.btnSchedule, b.handleSchedule)
	b.telebot.Handle(&b.btnScore, b.handleScore)
	b.telebot.Handle(&b.btnSubscribe, b.handleSubscribe)
	b.telebot.Handle(&b.btnTournaments, b.handleTournamentsMenu)
	b.telebot.Handle(&b.btnDigest, b.handleDigestMenu)
	b.telebot.Handle(telebot.OnText, b.handleTextSearch)
	b.telebot.Handle("\fsub_", b.handleToggleSub)
	b.telebot.Handle("\ftsub", b.handleTournamentCallback)
	b.telebot.Handle("\fdigest", b.handleDigestCallback)
	b.telebot.Handle("\fadmin", b.handleAdminCallback)
}

// isAdmin проверяет ID по списку admin_ids из конфига.
// Задел под будущие админ-команды — проверка в одном месте.
func (b *Bot) isAdmin(userID int64) bool {
	return b.admins[userID]
}

func (b *Bot) Start() {
	var wg sync.WaitGroup
	for i := range b.handlers {
		jobs := make(chan func())
		b.handlers[i] = jobs
		wg.Go(func() {
			for handle := range jobs {
				handle()
			}
		})
	}
	b.telebot.Start()
	for _, jobs := range b.handlers {
		close(jobs)
	}
	wg.Wait()
}

func (b *Bot) Stop() {
	b.telebot.Stop()
}
