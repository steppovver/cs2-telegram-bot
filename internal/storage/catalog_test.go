package storage

import (
	"context"
	"testing"

	"cs2bot/internal/domain"
)

func TestApplyCatalogReplacesRosterAndDropsGoneTeams(t *testing.T) {
	s := openTestStorage(t)
	db := s.db
	if _, err := db.Exec(`INSERT INTO users (id) VALUES (1)`); err != nil {
		t.Fatalf("user: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO teams (id, name) VALUES (10, 'Gone'), (20, 'Stay'), (30, 'Empty')`); err != nil {
		t.Fatalf("teams: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO players (id, team_id, name) VALUES (101, 10, 'old-gone'), (201, 20, 'left'), (301, 30, 'was-here')`); err != nil {
		t.Fatalf("players: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO subscriptions (user_id, team_id) VALUES (1, 10), (1, 20), (1, 30)`); err != nil {
		t.Fatalf("subs: %v", err)
	}

	err := s.ApplyCatalog(context.Background(), []domain.CatalogTeam{
		{ID: 20, Name: "Stay", Players: []domain.CatalogPlayer{{ID: 202, Name: "new"}}},
		{ID: 30, Name: "Renamed"},
		{ID: 40, Name: "NoRoster"},
	})
	if err != nil {
		t.Fatalf("applyCatalog: %v", err)
	}

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM teams WHERE id = 10`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("пропавшая команда осталась в teams")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM subscriptions WHERE team_id = 10`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("подписка на пропавшую команду осталась")
	}

	var name string
	if err := db.QueryRow(`SELECT name FROM teams WHERE id = 20`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "Stay" {
		t.Fatalf("имя команды = %q", name)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM players WHERE team_id = 20 AND id = 201`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("ушедший игрок остался в составе")
	}
	if err := db.QueryRow(`SELECT name FROM players WHERE id = 202`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "new" {
		t.Fatalf("новый игрок = %q", name)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM subscriptions WHERE team_id = 20`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("подписка на живую команду = %d", n)
	}

	if err := db.QueryRow(`SELECT name FROM teams WHERE id = 30`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "Renamed" {
		t.Fatalf("имя команды без состава = %q", name)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM players WHERE team_id = 30`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("старый состав команды без игроков остался")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM teams WHERE id = 40`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("новая команда без состава отсутствует в каталоге")
	}
}

func TestApplyCatalogEmptyDoesNotWrite(t *testing.T) {
	s := openTestStorage(t)
	db := s.db
	if _, err := db.Exec(`INSERT INTO teams (id, name) VALUES (1, 'Keep')`); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyCatalog(context.Background(), nil); err == nil {
		t.Fatal("пустой каталог должен быть ошибкой")
	}
	var name string
	if err := db.QueryRow(`SELECT name FROM teams WHERE id = 1`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "Keep" {
		t.Fatalf("имя = %q", name)
	}
}

func TestCatalogRejectsPartialData(t *testing.T) {
	s := openTestStorage(t)
	if err := s.Subscribe(1, 1, "Keep", true); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyCatalog(t.Context(), []domain.CatalogTeam{{ID: 2, Name: "New"}, {ID: 3}}); err == nil {
		t.Fatal("принят неполный каталог")
	}
	subs, err := s.GetUserSubscriptions(1)
	if err != nil || len(subs) != 1 || subs[0].ID != 1 {
		t.Fatal(subs, err)
	}
}
