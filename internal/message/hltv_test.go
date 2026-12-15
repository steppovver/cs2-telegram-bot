package message

import (
	"cs2bot/internal/domain"
	"strings"
	"testing"
	"time"
)

func TestHltvMatchLine(t *testing.T) {
	m := domain.Match{TeamA: "Team Falcons", TeamB: "TYLOO", Tournament: "ESL Pro League"}
	line := hltvMatchLine(m)
	if !strings.HasPrefix(line, "HLTV: <a href=\"https://www.google.com/search?") {
		t.Errorf("hltvMatchLine = %q", line)
	}
	if !strings.HasSuffix(line, "\">Профиль матча</a>") {
		t.Errorf("hltvMatchLine = %q", line)
	}

	for _, m := range []domain.Match{
		{TeamA: "TBD", TeamB: "TYLOO"},
		{TeamA: "G2", TeamB: "TBD"},
	} {
		if got := hltvMatchLine(m); got != "" {
			t.Errorf("hltvMatchLine(TBD) = %q, want пусто", got)
		}
	}

	cached := domain.Match{
		TeamA: "G2", TeamB: "NAVI",
		HLTVURL: "https://www.hltv.org/matches/1/g2-vs-navi",
		Time:    time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC),
	}
	if got := hltvMatchLine(cached); !strings.Contains(got, cached.HLTVURL) {
		t.Errorf("hltvMatchLine с кешем = %q", got)
	}
}
