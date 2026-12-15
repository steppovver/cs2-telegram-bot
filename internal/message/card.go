package message

import (
	"cs2bot/internal/domain"
	"cs2bot/internal/hltv"
	"fmt"
	"html"
	"strings"
)

// formatMatchCard — общая карточка live / старта / напоминания / счёта.
// teamA/teamB уже готовые HTML-фрагменты (highlight или <b>).
// withTournament=false, если турнир уже в заголовке группы (завершённые в счёте).
// middle — строки между турниром и стримами (серия, длительность, дата).
// Заголовок матча снаружи; детали в <blockquote>, чтобы Telegram склеил их полоской.
func formatMatchCard(m domain.Match, teamA, teamB string, withTournament bool, middle []string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%s vs %s%s\n", teamA, teamB, boSuffix(m)))

	var details strings.Builder
	if withTournament {
		if line := tournamentLine(m); line != "" {
			details.WriteString(line + "\n")
		}
	}
	for _, line := range middle {
		if line == "" {
			continue
		}
		details.WriteString(line + "\n")
	}
	details.WriteString(streamLine(m))
	if line := hltvMatchLine(m); line != "" {
		details.WriteString("\n" + line)
	}
	body := strings.TrimSuffix(details.String(), "\n")
	if body != "" {
		sb.WriteString("<blockquote>")
		sb.WriteString(body)
		sb.WriteString("</blockquote>")
	}
	return sb.String()
}

// highlightTeam подсвечивает команды пользователя в расписании, счете и дайджесте.
// Любимая — жирным с подчёркиванием, интересная — жирным, чужая сторона — как есть.
func highlightTeam(name string, id int, subs []domain.TeamInfo) string {
	esc := html.EscapeString(name)
	for _, sub := range subs {
		if sub.ID == id {
			if sub.Favorite {
				return underlineBold(esc)
			}
			return "<b>" + esc + "</b>"
		}
	}
	return esc
}

// pushTeam — имя в пуше: обе стороны жирные, любимая ещё и подчёркнута.
func pushTeam(name string, favorite bool) string {
	esc := html.EscapeString(name)
	if favorite {
		return underlineBold(esc)
	}
	return "<b>" + esc + "</b>"
}

func underlineBold(esc string) string {
	return "<u><b>" + esc + "</b></u>"
}

// boSuffix объединяет формат серии и известную стадию в коротких скобках.
func boSuffix(m domain.Match) string {
	var parts []string
	if m.NumberOfGames > 0 {
		parts = append(parts, fmt.Sprintf("BO%d", m.NumberOfGames))
	}
	if stage := matchStage(m); stage != "" {
		parts = append(parts, stage)
	}
	if len(parts) == 0 {
		return ""
	}
	label := "(" + strings.Join(parts, " · ") + ")"
	if link := hltvMatchLink(m, label, hltv.MatchSearchURL(m)); link != "" {
		return " " + link
	}
	return " " + label
}

// hltvMatchLine возвращает строку ссылки на профиль матча.
// TBD-команды — пустая строка, рендер ее пропускает.
func hltvMatchLine(m domain.Match) string {
	link := hltvMatchLink(m, "Профиль матча", hltv.MatchURL(m))
	if link == "" {
		return ""
	}
	return "HLTV: " + link
}

func hltvMatchLink(m domain.Match, label, targetURL string) string {
	if m.TeamA == "TBD" || m.TeamB == "TBD" {
		return ""
	}
	return fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(targetURL), html.EscapeString(label))
}

func Reminder(match domain.Match, favA, favB bool) string {
	return "🔥 <b>Матч начнется с минуты на минуту!</b>\n\n" +
		formatMatchCard(match, pushTeam(match.TeamA, favA), pushTeam(match.TeamB, favB), true, nil)
}
