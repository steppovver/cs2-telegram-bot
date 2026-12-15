package bot

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"cs2bot/internal/config"
	"cs2bot/internal/domain"
)

// pollHistoryWindow — глубина опроса каждого цикла. Совпадает с горизонтом
// CleanOldMatches (24 часа): старше в БД всё равно ничего не лежит.
const pollHistoryWindow = 24 * time.Hour

// StartPoller опрашивает предстоящие/live/завершённые матчи одним запросом.
// Пауза между циклами динамическая (apiPaceTargetPercent лимита в час) с
// гистерезисом запаса; иначе и пока заголовок неизвестен — fallback
// (poll_interval_seconds). Каждый цикл тянет окно begin_at >= now-24h.
func (b *Bot) StartPoller(ctx context.Context, fallback time.Duration) {
	if fallback <= 0 {
		fallback = time.Duration(config.DefaultPollIntervalSec) * time.Second
	}
	b.pollFallback = fallback
	slog.Info("Воркер опроса матчей запущен", slog.Duration("fallback_interval", fallback))

	for {
		delay := b.runPollerCycle(ctx, fallback)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			slog.Info("Воркер опрашивания матчей завершил работу")
			return
		case <-timer.C:
		}
	}
}

// mergePlayoffMatches добавляет к матчам команд плей-офф матчи серий.
// Групповые стадии чужих команд не сохраняем: их слишком много.
func mergePlayoffMatches(teamMatches, serieMatches []domain.Match) []domain.Match {
	seen := make(map[int]bool, len(teamMatches))
	for _, m := range teamMatches {
		seen[m.ID] = true
	}
	for _, m := range serieMatches {
		if !m.IsPlayoff || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		teamMatches = append(teamMatches, m)
	}
	return teamMatches
}

func (b *Bot) runPollerCycle(ctx context.Context, fallback time.Duration) time.Duration {
	slog.Debug("Запуск цикла обновления матчей")

	idsToFetch, err := b.storage.GetSubscribedTeamIDs()
	if err != nil {
		slog.Error("Ошибка получения ID команд из БД", slog.Any("error", err))
		return b.applyPollPace(nextPollDelay(-1, 0, 0, fallback, b.paceRestricted()))
	}
	// Без полного ответа по сериям нельзя чистить зависшие running:
	// идущие турнирные матчи ушли бы в post_match.
	serieIDs, err := b.storage.GetActiveSubscribedTournamentIDs()
	seriesOK := err == nil
	if err != nil {
		slog.Error("Ошибка получения подписанных турниров из БД", slog.Any("error", err))
	}
	if len(idsToFetch) == 0 && len(serieIDs) == 0 {
		_, remaining, limit := b.panda.APIUsage()
		pace := nextPollDelay(remaining, limit, 0, fallback, b.paceRestricted())
		b.maybeNotifyAPIHeadroom(ctx, remaining, limit, pace.Restricted)
		return b.applyPollPace(pace)
	}

	since := time.Now().Add(-pollHistoryWindow)

	usedBefore, _, _ := b.panda.APIUsage()
	matches, err := b.panda.FetchMatchesByTeamIDs(ctx, idsToFetch, since)
	if err == nil && len(serieIDs) > 0 {
		serieMatches, serr := b.panda.FetchMatchesBySerieIDs(ctx, serieIDs, since)
		if serr != nil {
			slog.Error("Ошибка запроса матчей турниров из API", slog.Any("error", serr))
			seriesOK = false
		} else {
			matches = mergePlayoffMatches(matches, serieMatches)
		}
	}
	if err == nil && seriesOK {
		matches = b.reconcileUpcomingMatches(ctx, matches)
	}
	usedAfter, remaining, limit := b.panda.APIUsage()
	cycleReqs := usedAfter - usedBefore
	if cycleReqs < 0 {
		// Счётчик used обнулился на границе UTC-часа внутри цикла.
		cycleReqs = usedAfter
	}
	pace := nextPollDelay(remaining, limit, cycleReqs, fallback, b.paceRestricted())
	b.maybeNotifyAPIHeadroom(ctx, remaining, limit, pace.Restricted)
	delay := b.applyPollPace(pace)
	b.logAPIUsage()

	if err != nil {
		slog.Error("Ошибка запроса матчей из API", slog.Any("error", err))
		return delay
	}

	// Собираем ID матчей из ответа API
	apiMatchIDs := make(map[int]bool, len(matches))
	for _, m := range matches {
		apiMatchIDs[m.ID] = true
	}

	// Собираем события цикла, рассылка — одним сообщением на пользователя
	// после цикла (иначе при пачке новых матчей каждому прилетает спам).
	var events []domain.MatchEvent
	var processed, finished int
	for _, match := range matches {
		if ctx.Err() != nil {
			return delay
		}
		change, err := b.storage.ProcessMatch(ctx, match)
		if err != nil {
			slog.Error("Ошибка сохранения матча", slog.Int("match_id", match.ID), slog.Any("error", err))
			continue
		}
		processed++
		if match.Status == "finished" {
			finished++
		}

		if !change.Any() {
			continue
		}

		// Матчи без времени начала (begin_at=null в API) не рассылаем:
		// иначе спамим датой 01.01.0001, а CleanOldMatches все равно их сотрет.
		if match.Time.IsZero() {
			continue
		}

		kind, ok := classifyMatchUpdate(change, match)
		if !ok {
			continue
		}
		events = append(events, domain.MatchEvent{
			Match:       match,
			Kind:        kind,
			TimeChanged: change.TimeChanged,
		})
	}

	if ctx.Err() != nil {
		return delay
	}
	if len(events) > 0 {
		b.broadcastMatchEvents(ctx, events)
	}

	if seriesOK {
		b.storage.CleanStaleRunningMatches(ctx, apiMatchIDs)
	}
	b.storage.CleanOldMatches()
	b.storage.CleanFinishedTournaments()

	if len(events) > 0 || len(matches) > 0 {
		var started, news int
		for _, ev := range events {
			switch ev.Kind {
			case domain.EventStarted:
				started++
			case domain.EventNew:
				news++
			}
		}
		slog.Info("Цикл обновления матчей",
			slog.Int("api_matches", len(matches)),
			slog.Int("processed", processed),
			slog.Int("finished", finished),
			slog.Int("events", len(events)),
			slog.Int("started", started),
			slog.Int("new", news),
			slog.Time("since", since),
			slog.Duration("next_delay", delay),
			slog.Bool("pace_restricted", pace.Restricted))
	} else {
		slog.Debug("Цикл обновления матчей",
			slog.Duration("next_delay", delay),
			slog.Int("cycle_reqs", cycleReqs),
			slog.Bool("pace_restricted", pace.Restricted))
	}
	return delay
}

// reconcileUpcomingMatches вызывается только после полного успешного опроса
// команд и серий. Исчезновение из списка само по себе не повод удалять матч.
func (b *Bot) reconcileUpcomingMatches(ctx context.Context, matches []domain.Match) []domain.Match {
	upcoming, err := b.storage.GetUpcomingMatches(ctx)
	if err != nil {
		slog.Error("Ошибка выборки матчей для сверки", slog.Any("error", err))
		return matches
	}
	seen := make(map[int]bool, len(matches))
	for _, m := range matches {
		seen[m.ID] = true
	}
	for _, old := range upcoming {
		if ctx.Err() != nil {
			return matches
		}
		if seen[old.ID] {
			continue
		}
		current, err := b.panda.FetchMatchByID(ctx, old.ID)
		if err != nil {
			slog.Error("Ошибка проверки пропавшего матча", slog.Int("match_id", old.ID), slog.Any("error", err))
			continue
		}
		// Сравниваем ID без учёта порядка: переименование и перестановка
		// участников не означают смену соперника.
		if current != nil && ((old.TeamAID == current.TeamAID && old.TeamBID == current.TeamBID) ||
			(old.TeamAID == current.TeamBID && old.TeamBID == current.TeamAID)) {
			matches = append(matches, *current)
			continue
		}
		if err := b.storage.DeleteMatch(ctx, old.ID); err != nil {
			slog.Error("Ошибка удаления пропавшего матча", slog.Int("match_id", old.ID), slog.Any("error", err))
			continue
		}
		slog.Info("Удалён пропавший матч: отмена, 404 или смена участников", slog.Int("match_id", old.ID))
	}
	return matches
}

// logAPIUsage пишет сводку использования REST API.
// remaining — правда от сервера, used — запросы этого процесса с запуска
// (рестарты и teams_puller мимо счетчика).
func (b *Bot) logAPIUsage() {
	used, remaining, limit := b.panda.APIUsage()
	slog.Info("Использование PandaScore API",
		slog.Int("remaining", remaining),
		slog.Int("limit", limit),
		slog.Int("used_since_start", used))
}

// paceRestricted читает флаг гистерезиса запаса лимита.
func (b *Bot) paceRestricted() bool {
	b.apiWarnMu.Lock()
	defer b.apiWarnMu.Unlock()
	return b.apiPaceRestricted
}

// applyPollPace сохраняет паузу для /admin и возвращает её длительность.
func (b *Bot) applyPollPace(pace pollPace) time.Duration {
	b.pollPaceMu.Lock()
	b.pollPaceKnown = true
	b.pollPaceDelay = pace.Delay
	b.pollPaceMode = pace.Mode
	b.pollPaceRestricted = pace.Restricted
	b.pollPaceMu.Unlock()
	return pace.Delay
}

// maybeNotifyAPIHeadroom шлёт админам сообщение при выключении динамики
// (переход в restricted: остаток ≤ headroom%). Пока ждём остаток > target% — молчим.
func (b *Bot) maybeNotifyAPIHeadroom(ctx context.Context, remaining, limit int, nowRestricted bool) {
	if limit <= 0 || remaining < 0 {
		return
	}

	b.apiWarnMu.Lock()
	notify := shouldNotifyHeadroom(b.apiPaceRestricted, nowRestricted, b.apiWarnAt, time.Now())
	b.apiPaceRestricted = nowRestricted
	if notify {
		b.apiWarnAt = time.Now()
	}
	b.apiWarnMu.Unlock()
	if !notify {
		return
	}

	fallback := b.pollFallback
	if fallback <= 0 {
		fallback = time.Duration(config.DefaultPollIntervalSec) * time.Second
	}
	slog.Info("Опрос матчей на фиксированном интервале: остаток лимита ≤ headroom",
		slog.Int("remaining", remaining),
		slog.Int("limit", limit),
		slog.Int("headroom_pct", apiPaceHeadroomPercent),
		slog.Int("resume_pct", apiPaceTargetPercent),
		slog.Duration("delay", fallback))
	text := fmt.Sprintf("⚠️ Остаток лимита PandaScore ≤ %d%%: %d/%d.\nОпрос на фиксированном интервале %s до остатка > %d%%.",
		apiPaceHeadroomPercent, remaining, limit, fallback.Round(time.Second), apiPaceTargetPercent)
	for id := range b.admins {
		ok, dropped := b.enqueueToUser(ctx, id, text)
		if dropped > 0 {
			slog.Error("Не удалось поставить уведомление о лимите API в очередь",
				slog.Int64("admin_id", id),
				slog.Int("dropped", dropped))
		}
		if !ok {
			return
		}
	}
}
