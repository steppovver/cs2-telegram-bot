package message

import (
	"cs2bot/internal/domain"
	"strings"
	"testing"
	"time"
)

func TestBuildCombinedUpdateMessageStarsFavorite(t *testing.T) {
	ev := domain.MatchEvent{
		Kind: domain.EventNew,
		Match: domain.Match{
			TeamA: "G2", TeamB: "NAVI", TeamAID: 1, TeamBID: 2,
			Time: time.Date(2026, 11, 3, 15, 0, 0, 0, time.UTC),
		},
		FavA: true,
	}
	got := Updates([]domain.MatchEvent{ev}, 3)
	if !strings.Contains(got, "<u><b>G2</b></u>") {
		t.Fatalf("нет подчёркивания у любимой: %q", got)
	}
	if !strings.Contains(got, "<b>NAVI</b>") || strings.Contains(got, "<u><b>NAVI</b></u>") {
		t.Fatalf("чужая сторона жирная и без подчёркивания: %q", got)
	}
}

func TestBuildCombinedUpdateMessageShowsCurrentMatchDetails(t *testing.T) {
	const matchDetails = "🛡 <b>Spirit</b> vs <b>G2</b>\n"
	const currentTime = `<tg-time unix="1794480600" format="dt">13:50 12.11 UTC+3</tg-time>`
	tests := []struct {
		name string

		Kind        domain.EventKind
		TimeChanged bool
		heading     string
		timeLabel   string
	}{
		{"rescheduled", domain.EventTimeChanged, true, "⚠️ <b>Время матчей изменено!</b>", "Новое время"},
		{"opponent determined or replaced", domain.EventOpponent, false, "🔄 <b>Определились соперники!</b>", "Время"},
		{"opponent and time changed", domain.EventOpponent, true, "🔄 <b>Определились соперники!</b>", "Новое время"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ev := domain.MatchEvent{
				Kind:        tt.Kind,
				TimeChanged: tt.TimeChanged,
				Match: domain.Match{
					TeamA: "Spirit",
					TeamB: "G2",
					Time:  time.Date(2026, 11, 12, 10, 50, 0, 0, time.UTC),
				},
			}
			want := tt.heading + "\n\n" + matchDetails + "⏰ " + tt.timeLabel + ": " + currentTime + "\n"
			if got := Updates([]domain.MatchEvent{ev}, 3); got != want {
				t.Fatalf("Updates() = %q, want %q", got, want)
			}
		})
	}
}
