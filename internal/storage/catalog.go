package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"cs2bot/internal/domain"
)

const idChunk = 500

// ApplyCatalog приводит teams/players к снимку API одной транзакцией.
// Пустой ответ не пишет ничего. Команды сохраняются даже без игроков.
// Команды, которых нет в ответе, удаляются вместе с подписками.
func (s *Storage) ApplyCatalog(ctx context.Context, teams []domain.CatalogTeam) error {
	if len(teams) == 0 {
		return errors.New("каталог команд пуст, справочник не изменён")
	}

	byID := make(map[int64]domain.CatalogTeam, len(teams))
	seen := make([]int64, 0, len(teams))
	for _, team := range teams {
		if team.ID <= 0 || strings.TrimSpace(team.Name) == "" {
			return fmt.Errorf("неполные данные команды %d", team.ID)
		}
		for _, p := range team.Players {
			if p.ID <= 0 || strings.TrimSpace(p.Name) == "" {
				return fmt.Errorf("неполные данные игрока команды %d", team.ID)
			}
		}
		if _, ok := byID[team.ID]; !ok {
			seen = append(seen, team.ID)
		}
		byID[team.ID] = team
	}

	var rosterIDs []int64
	var roster []domain.CatalogTeam
	for _, id := range seen {
		team := byID[id]
		if len(team.Players) == 0 {
			continue
		}
		rosterIDs = append(rosterIDs, id)
		roster = append(roster, team)
	}

	slog.Info("Применение каталога команд",
		slog.Int("всего_команд", len(seen)),
		slog.Int("с_составом", len(roster)),
		slog.Int("без_состава", len(seen)-len(roster)))

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("открытие транзакции: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DROP TABLE IF EXISTS catalog_seen`); err != nil {
		return fmt.Errorf("очистка catalog_seen: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE IF EXISTS catalog_roster`); err != nil {
		return fmt.Errorf("очистка catalog_roster: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE catalog_seen (id INTEGER PRIMARY KEY)`); err != nil {
		return fmt.Errorf("создание catalog_seen: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE catalog_roster (id INTEGER PRIMARY KEY)`); err != nil {
		return fmt.Errorf("создание catalog_roster: %w", err)
	}
	if err := insertIDs(ctx, tx, "catalog_seen", seen); err != nil {
		return err
	}
	if err := insertIDs(ctx, tx, "catalog_roster", rosterIDs); err != nil {
		return err
	}

	teamStmt, err := tx.PrepareContext(ctx, `INSERT INTO teams (id, name) VALUES (?, ?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name`)
	if err != nil {
		return fmt.Errorf("подготовка вставки команд: %w", err)
	}
	defer teamStmt.Close()

	playerStmt, err := tx.PrepareContext(ctx, `INSERT INTO players (id, team_id, name) VALUES (?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, team_id=excluded.team_id`)
	if err != nil {
		return fmt.Errorf("подготовка вставки игроков: %w", err)
	}
	defer playerStmt.Close()

	for _, id := range seen {
		team := byID[id]
		if _, err := teamStmt.ExecContext(ctx, team.ID, team.Name); err != nil {
			return fmt.Errorf("вставка команды %d: %w", team.ID, err)
		}
	}

	res, err := tx.ExecContext(ctx, `DELETE FROM players WHERE team_id IN (SELECT id FROM catalog_roster)`)
	if err != nil {
		return fmt.Errorf("очистка обновляемых составов: %w", err)
	}
	cleared, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("число очищенных игроков: %w", err)
	}
	playersInserted := 0
	for _, team := range roster {
		for _, p := range team.Players {
			if _, err := playerStmt.ExecContext(ctx, p.ID, team.ID, p.Name); err != nil {
				return fmt.Errorf("вставка игрока %d: %w", p.ID, err)
			}
			playersInserted++
		}
	}
	slog.Info("Составы перезаписаны",
		slog.Int("команд", len(roster)),
		slog.Int64("удалено_старых_игроков", cleared),
		slog.Int("вставлено_игроков", playersInserted))
	res, err = tx.ExecContext(ctx, `DELETE FROM players WHERE team_id NOT IN (SELECT id FROM catalog_roster)`)
	if err != nil {
		return fmt.Errorf("удаление устаревших составов: %w", err)
	}
	stalePlayers, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("число устаревших игроков: %w", err)
	}
	if stalePlayers > 0 {
		slog.Info("Удалены устаревшие составы", slog.Int64("игроков", stalePlayers))
	}

	res, err = tx.ExecContext(ctx, `DELETE FROM teams WHERE id NOT IN (SELECT id FROM catalog_seen)`)
	if err != nil {
		return fmt.Errorf("удаление пропавших команд: %w", err)
	}
	removed, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("число удалённых команд: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("коммит каталога: %w", err)
	}
	slog.Info("Каталог применён",
		slog.Int("команд_с_составом", len(roster)),
		slog.Int64("удалено_пропавших_команд", removed))

	return nil
}

func insertIDs(ctx context.Context, tx *sql.Tx, table string, ids []int64) error {
	for start := 0; start < len(ids); start += idChunk {
		end := min(start+idChunk, len(ids))
		part := ids[start:end]
		placeholders := make([]string, len(part))
		args := make([]any, len(part))
		for i, id := range part {
			placeholders[i] = "(?)"
			args[i] = id
		}
		q := "INSERT INTO " + table + " (id) VALUES " + strings.Join(placeholders, ",")
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("запись id в %s: %w", table, err)
		}
	}
	return nil
}
