package storage

import (
	"cs2bot/internal/domain"
	"testing"
	"time"
)

func TestOffsetKeepsLocalDigestHour(t *testing.T) {
	s := openTestStorage(t)
	if err := s.SetDigestEnabled(1, true); err != nil {
		t.Fatal(err)
	}
	for _, off := range []int{14, -12, 0, 3} {
		if err := s.SetUserOffset(1, off); err != nil {
			t.Fatal(err)
		}
		d, err := s.GetDigestSettings(1)
		if err != nil || !d.Enabled || d.UtcOffset != off || (d.HourUTC+off+24)%24 != 10 {
			t.Fatalf("%+v %v", d, err)
		}
	}
}

func TestOldReminderCannotMarkRescheduledMatch(t *testing.T) {
	s := openTestStorage(t)
	m := domain.Match{ID: 1, Time: time.Now().Add(time.Minute), Status: "not_started"}
	old := m
	for _, delay := range []time.Duration{0, time.Minute} {
		m.Time = old.Time.Add(delay)
		if _, err := s.ProcessMatch(t.Context(), m); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.MarkMatchAsNotified(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	due, err := s.GetMatchesForReminder()
	if err != nil || len(due) != 1 {
		t.Fatalf("due=%d err=%v", len(due), err)
	}
}
