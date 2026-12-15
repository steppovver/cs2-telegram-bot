package message

import (
	"fmt"
	"html"
	"strings"
	"time"

	"cs2bot/internal/domain"
)

// Score рендерит идущие и завершенные матчи. withTournaments
// влияет только на текст пустого ответа.
func Score(matches []domain.Match, subs []domain.TeamInfo, utcOffset int, withTournaments bool) string {
	var running, finished []domain.Match
	for _, m := range matches {
		switch m.Status {
		case "running":
			running = append(running, m)
		case "finished", "post_match":
			finished = append(finished, m)
		}
	}
	// Обе группы — по возрастанию времени начала, как отдает селект.

	if len(running) == 0 && len(finished) == 0 {
		if withTournaments {
			return "Пока нет матчей со счетом для ваших команд и турниров."
		}
		return "Пока нет матчей со счетом для ваших команд."
	}

	var sb strings.Builder
	writeGroup := func(title string, group []domain.Match, needDivider *bool) {
		if len(group) == 0 {
			return
		}
		if *needDivider {
			sb.WriteString("➖➖➖➖➖➖➖\n")
		}
		sb.WriteString(title + "\n\n")
		for i, m := range group {
			if i > 0 {
				sb.WriteString("➖➖➖➖➖➖➖\n")
			}
			sb.WriteString(buildScoreBlock(m, subs, utcOffset, false, true))
		}
		sb.WriteString("\n")
		*needDivider = true
	}

	// Завершенные режем по турнирам: заголовок группы + матчи.
	// Турнир в карточке не дублируем — он уже в заголовке группы.
	writeFinished := func(group []tournamentGroup, needDivider *bool) {
		if len(group) == 0 {
			return
		}
		if *needDivider {
			sb.WriteString("➖➖➖➖➖➖➖\n")
		}
		sb.WriteString("✅ <b>Завершенные:</b>\n\n")
		for gi, g := range group {
			if gi > 0 {
				sb.WriteString("➖➖➖➖➖➖➖\n")
			}
			sb.WriteString(tournamentHeader(g) + "\n")
			for mi, m := range g.Matches {
				if mi > 0 {
					sb.WriteString("➖➖➖➖➖➖➖\n")
				}
				sb.WriteString(buildScoreBlock(m, subs, utcOffset, true, false))
			}
		}
		sb.WriteString("\n")
		*needDivider = true
	}

	needDivider := false
	writeGroup("🔴 <b>Сейчас идут:</b>", running, &needDivider)
	writeFinished(groupMatchesByTournament(finished), &needDivider)

	return strings.TrimSuffix(sb.String(), "\n")
}

// buildScoreBlock форматирует один матч со счетом на общей карточке.
// showDate=true добавляет строку даты проведения (для завершенных).
// withTournament=false, если турнир уже в заголовке группы.
func buildScoreBlock(m domain.Match, subs []domain.TeamInfo, utcOffset int, showDate, withTournament bool) string {
	var middle []string
	if showDate && !m.Time.IsZero() {
		middle = append(middle, fmt.Sprintf("Сыгран: %s", formatTGTime(m.Time, "dt", "02.01 15:04", utcOffset)))
	}
	if line := seriesLine(m); line != "" {
		middle = append(middle, line)
	}
	if line := durationLine(m); line != "" {
		middle = append(middle, line)
	}
	return formatMatchCard(m,
		highlightTeam(m.TeamA, m.TeamAID, subs),
		highlightTeam(m.TeamB, m.TeamBID, subs),
		withTournament, middle) + "\n"
}

// seriesLine строит строку счета серии в порядке команд заголовка.
// Нет данных — пустая строка (блок пропускается).
func seriesLine(m domain.Match) string {
	if len(m.Results) == 0 {
		return ""
	}
	scores := make(map[int]int, len(m.Results))
	for _, r := range m.Results {
		scores[r.TeamID] = r.Score
	}
	a, okA := scores[m.TeamAID]
	bb, okB := scores[m.TeamBID]
	if !okA || !okB {
		return ""
	}
	format := "Серия"
	if m.NumberOfGames > 0 {
		format = fmt.Sprintf("Серия (BO%d)", m.NumberOfGames)
	}
	return fmt.Sprintf("%s: %s %d — %d %s",
		format, html.EscapeString(m.TeamA), a, bb, html.EscapeString(m.TeamB))
}

// durationLine строит строку длительности: для идущих — от начала до сейчас,
// для завершенных — от начала до конца. Нет данных — пустая строка.
func durationLine(m domain.Match) string {
	if m.Time.IsZero() {
		return ""
	}
	if m.Status == "running" {
		if d := time.Since(m.Time); d > 0 {
			return "Идет: " + formatDuration(d)
		}
		return ""
	}
	if !m.EndAt.IsZero() && m.EndAt.After(m.Time) {
		return "Длился: " + formatDuration(m.EndAt.Sub(m.Time))
	}
	return ""
}

// formatDuration показывает длительность как "47 мин" или "1 ч 23 мин".
func formatDuration(d time.Duration) string {
	total := int(d.Minutes())
	if total < 1 {
		return "меньше минуты"
	}
	if total < 60 {
		return fmt.Sprintf("%d мин", total)
	}
	return fmt.Sprintf("%d ч %02d мин", total/60, total%60)
}
