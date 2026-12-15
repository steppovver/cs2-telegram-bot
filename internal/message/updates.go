package message

import (
	"cs2bot/internal/domain"
	"fmt"
	"sort"
	"strings"
)

// Updates собирает все события цикла для одного юзера
// в одно сообщение, группируя по типу.
func Updates(evts []domain.MatchEvent, off int) string {
	var news, started, opponents, times []domain.MatchEvent
	for _, ev := range evts {
		switch ev.Kind {
		case domain.EventNew:
			news = append(news, ev)
		case domain.EventStarted:
			started = append(started, ev)
		case domain.EventOpponent:
			opponents = append(opponents, ev)
		case domain.EventTimeChanged:
			times = append(times, ev)
		}
	}
	// Внутри каждой секции — по времени начала, ближайшие сверху.
	byTime := func(a, b domain.MatchEvent) bool { return a.Match.Time.Before(b.Match.Time) }
	sort.Slice(started, func(i, j int) bool { return byTime(started[i], started[j]) })
	sort.Slice(news, func(i, j int) bool { return byTime(news[i], news[j]) })
	sort.Slice(opponents, func(i, j int) bool { return byTime(opponents[i], opponents[j]) })
	sort.Slice(times, func(i, j int) bool { return byTime(times[i], times[j]) })

	var sb strings.Builder
	if len(started) > 0 {
		sb.WriteString("🔴 <b>Матчи начались!</b>\n\n")
		for i, ev := range started {
			if i > 0 {
				sb.WriteString("➖➖➖➖➖➖➖\n")
			}
			teamA := pushTeam(ev.Match.TeamA, ev.FavA)
			teamB := pushTeam(ev.Match.TeamB, ev.FavB)
			sb.WriteString(formatMatchCard(ev.Match, teamA, teamB, true, nil) + "\n\n")
		}
	}
	if len(news) > 0 {
		sb.WriteString("🆕 <b>Новые матчи!</b>\n\n")
		for _, ev := range news {
			timeStr := formatTGTime(ev.Match.Time, "dt", "15:04 02.01", off)
			sb.WriteString(fmt.Sprintf("🛡 %s vs %s\n⏰ Время: %s\n\n",
				pushTeam(ev.Match.TeamA, ev.FavA), pushTeam(ev.Match.TeamB, ev.FavB), timeStr))
		}
	}
	if len(opponents) > 0 {
		sb.WriteString("🔄 <b>Определились соперники!</b>\n\n")
		for _, ev := range opponents {
			timeStr := formatTGTime(ev.Match.Time, "dt", "15:04 02.01", off)
			timeLabel := "Время"
			if ev.TimeChanged {
				timeLabel = "Новое время"
			}
			sb.WriteString(fmt.Sprintf("🛡 %s vs %s\n⏰ %s: %s\n\n",
				pushTeam(ev.Match.TeamA, ev.FavA), pushTeam(ev.Match.TeamB, ev.FavB), timeLabel, timeStr))
		}
	}
	if len(times) > 0 {
		sb.WriteString("⚠️ <b>Время матчей изменено!</b>\n\n")
		for _, ev := range times {
			timeStr := formatTGTime(ev.Match.Time, "dt", "15:04 02.01", off)
			sb.WriteString(fmt.Sprintf("🛡 %s vs %s\n⏰ Новое время: %s\n\n",
				pushTeam(ev.Match.TeamA, ev.FavA), pushTeam(ev.Match.TeamB, ev.FavB), timeStr))
		}
	}
	return strings.TrimSuffix(sb.String(), "\n")
}
