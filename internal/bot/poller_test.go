package bot

import (
	"testing"
	"time"

	"cs2bot/internal/domain"
)

func TestClassifyMatchUpdate(t *testing.T) {
	tests := []struct {
		name                                                            string
		isNew, timeChanged, minorTimeShift, teamsChanged, statusChanged bool
		status, oldStatus                                               string
		wantKind                                                        domain.EventKind
		wantOK                                                          bool
	}{
		{name: "new", isNew: true, status: "not_started", wantKind: domain.EventNew, wantOK: true},
		{name: "new postponed", isNew: true, status: "postponed", wantOK: false},
		{name: "new finished silent", isNew: true, status: "finished", wantOK: false},
		{name: "finished opponent silent", teamsChanged: true, status: "finished", wantOK: false},
		{name: "finished time silent", timeChanged: true, status: "finished", wantOK: false},
		{name: "started", statusChanged: true, status: "running", oldStatus: "not_started", wantKind: domain.EventStarted, wantOK: true},
		{name: "opponent", teamsChanged: true, status: "not_started", wantKind: domain.EventOpponent, wantOK: true},
		{name: "time", timeChanged: true, status: "postponed", oldStatus: "not_started", wantKind: domain.EventTimeChanged, wantOK: true},
		{name: "minor time only", timeChanged: true, minorTimeShift: true, status: "not_started", wantOK: false},
		{name: "minor time with opponent", timeChanged: true, minorTimeShift: true, teamsChanged: true, status: "not_started", wantKind: domain.EventOpponent, wantOK: true},
		{name: "postponed status only", statusChanged: true, status: "postponed", oldStatus: "not_started", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kind, ok := classifyMatchUpdate(domain.MatchChange{
				IsNew: tt.isNew, TimeChanged: tt.timeChanged, MinorTimeShift: tt.minorTimeShift,
				TeamsChanged: tt.teamsChanged, StatusChanged: tt.statusChanged, OldStatus: tt.oldStatus,
			}, domain.Match{Status: tt.status, TeamA: "A", TeamB: "B"})
			if ok != tt.wantOK || (ok && kind != tt.wantKind) {
				t.Fatalf("classifyMatchUpdate() = (%v, %v), want (%v, %v)", kind, ok, tt.wantKind, tt.wantOK)
			}
		})
	}
}

func TestOpponentUpdates(t *testing.T) {
	_, st := newTournamentTestBot(t)
	match := domain.Match{ID: 1, TeamA: "A", TeamAID: 10, Time: time.Now().Add(time.Hour), Status: "not_started"}
	for _, step := range []struct {
		opponent string
		id       int
		wantPush bool
	}{
		{"TBD", 0, false},
		{"B", 20, true},
		{"B", 20, false},
		{"C", 30, true},
	} {
		match.TeamB, match.TeamBID = step.opponent, step.id
		change, err := st.ProcessMatch(t.Context(), match)
		if err != nil {
			t.Fatal(err)
		}
		kind, ok := classifyMatchUpdate(change, match)
		if ok != step.wantPush || (ok && kind != domain.EventOpponent) {
			t.Fatalf("opponent %s: kind=%v push=%v, want opponent push=%v", step.opponent, kind, ok, step.wantPush)
		}
	}
}
