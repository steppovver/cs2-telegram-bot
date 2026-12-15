package bot

import (
	"context"
	"cs2bot/internal/domain"
	"cs2bot/internal/message"
	"fmt"
	"log/slog"
)

// classifyMatchUpdate решает, какое уведомление слать по изменению матча.
// postponed не даёт «новый матч»: иначе связка с CleanOldMatches повторяет
// рассылку каждую минуту. finished — только в БД для кнопки 📊, без пуша.
// Смена времени или соперника уходит как обычно. ok=false — событие не нужно.
func classifyMatchUpdate(c domain.MatchChange, match domain.Match) (domain.EventKind, bool) {
	status := match.Status
	switch {
	case match.TeamA == "TBD" || match.TeamB == "TBD" || status == "finished":
		return 0, false
	case c.IsNew && status == "postponed":
		return 0, false
	case c.IsNew:
		return domain.EventNew, true
	case status == "running" && c.StatusChanged && c.OldStatus != "running":
		return domain.EventStarted, true
	case c.TeamsChanged:
		return domain.EventOpponent, true
	case c.TimeChanged && !c.MinorTimeShift:
		return domain.EventTimeChanged, true
	default:
		return 0, false
	}
}

// broadcastMatchEvents раскладывает события цикла по пользователям и шлет
// каждому одно объединенное сообщение (время — в его поясе).
func (b *Bot) broadcastMatchEvents(ctx context.Context, events []domain.MatchEvent) {
	// Ссылка HLTV нужна только карточкам "Матчи начались": подтягиваем из кеша.
	var startedIdx []int
	var startedMatches []domain.Match
	for i, ev := range events {
		if ev.Kind == domain.EventStarted {
			startedIdx = append(startedIdx, i)
			startedMatches = append(startedMatches, ev.Match)
		}
	}
	b.attachHLTV(startedMatches)

	b.storage.FillStreamChannels(startedMatches)
	for j, i := range startedIdx {
		events[i].Match = startedMatches[j]
	}

	userEvents := make(map[int64][]domain.MatchEvent)
	for _, ev := range events {
		fans, err := b.matchEventRecipients(ev)
		if err != nil {
			slog.Error("Ошибка получения подписчиков матча",
				slog.String("team_a", ev.Match.TeamA),
				slog.String("team_b", ev.Match.TeamB),
				slog.Any("error", err))
			continue
		}
		for _, fan := range fans {
			copyEv := ev
			copyEv.FavA = fan.FavoriteA
			copyEv.FavB = fan.FavoriteB
			userEvents[fan.UserID] = append(userEvents[fan.UserID], copyEv)
		}
	}
	if len(userEvents) == 0 {
		return
	}

	ids := make([]int64, 0, len(userEvents))
	for id := range userEvents {
		ids = append(ids, id)
	}
	offsets, err := b.storage.GetUserOffsets(ids)
	if err != nil {
		slog.Error("Ошибка получения часовых поясов", slog.Any("error", err))
		offsets = make(map[int64]int, len(ids))
	}

	slog.Info("Добавление объединенных уведомлений в очередь",
		slog.Int("events", len(events)),
		slog.Int("recipients", len(userEvents)))

	dropped := 0
	for userID, evts := range userEvents {
		ok, d := b.enqueueToUser(ctx, userID, message.Updates(evts, offsets[userID]))
		dropped += d
		if !ok {
			return
		}
	}

	if dropped > 0 {
		slog.Warn("Очередь рассылки переполнена, часть уведомлений отброшена",
			slog.Int("dropped", dropped),
			slog.Int("recipients", len(userEvents)),
			slog.Int("queue_len", len(b.broadcastCh)),
		)
	}
}

// matchEventRecipients объединяет подписчиков команд и плей-офф турнира.
func (b *Bot) matchEventRecipients(ev domain.MatchEvent) ([]domain.MatchFan, error) {
	fans, err := b.storage.GetMatchFans(ev.Match.TeamAID, ev.Match.TeamBID)
	if err != nil {
		return nil, fmt.Errorf("подписчики команд: %w", err)
	}
	if ev.Kind == domain.EventTimeChanged {
		return favoriteFans(fans), nil
	}
	if !ev.Match.IsPlayoff || ev.Match.TournamentID == 0 {
		return fans, nil
	}
	tUsers, err := b.storage.GetUsersByTournamentID(ev.Match.TournamentID)
	if err != nil {
		return nil, fmt.Errorf("подписчики турнира: %w", err)
	}
	seen := make(map[int64]bool, len(fans))
	for _, f := range fans {
		seen[f.UserID] = true
	}
	for _, u := range tUsers {
		if !seen[u] {
			seen[u] = true
			fans = append(fans, domain.MatchFan{UserID: u})
		}
	}
	return fans, nil
}

func favoriteFans(fans []domain.MatchFan) []domain.MatchFan {
	out := make([]domain.MatchFan, 0, len(fans))
	for _, f := range fans {
		if f.HasFavorite() {
			out = append(out, f)
		}
	}
	return out
}
