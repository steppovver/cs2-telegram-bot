package message

import (
	"fmt"
	"strings"
	"time"

	"cs2bot/internal/domain"
)

// Schedule собирает текст расписания/дайджеста.
// header — опциональная шапка (у дайджеста); тело одинаковое: live, затем upcoming.
func Schedule(header string, live, upcoming []domain.Match, subs []domain.TeamInfo, utcOffset int) string {
	var sb strings.Builder
	if header != "" {
		sb.WriteString(header)
		sb.WriteString("\n\n")
	}

	if len(live) > 0 {
		sb.WriteString("🔴 <b>Сейчас играют:</b>\n\n")
		for i, match := range live {
			teamA := highlightTeam(match.TeamA, match.TeamAID, subs)
			teamB := highlightTeam(match.TeamB, match.TeamBID, subs)
			if i > 0 {
				sb.WriteString("➖➖➖➖➖➖➖\n")
			}
			sb.WriteString(formatMatchCard(match, teamA, teamB, true, nil))
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}

	if len(upcoming) > 0 {
		now := time.Now()
		sb.WriteString("📅 <b>Матчи:</b>\n\n")
		for gi, group := range groupMatchesByTournament(upcoming) {
			if gi > 0 {
				sb.WriteString("➖➖➖➖➖➖➖\n")
			}
			sb.WriteString(tournamentHeader(group) + "\n")
			for _, match := range group.Matches {
				timeStr := formatUpcomingMatchTime(match.Time, now, utcOffset)
				teamA := highlightTeam(match.TeamA, match.TeamAID, subs)
				teamB := highlightTeam(match.TeamB, match.TeamBID, subs)
				sb.WriteString(fmt.Sprintf("%s | %s vs %s%s\n", timeStr, teamA, teamB, boSuffix(match)))
			}
		}
		sb.WriteString("\n")
	}

	return sb.String()
}
