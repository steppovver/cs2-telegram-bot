package storage

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"cs2bot/internal/domain"
)

// matchSelectCols — общий набор колонок для выборок domain.Match.
// JOIN tournaments t обязателен у вызывающего запроса.
const matchSelectCols = `m.id, m.team_a, m.team_b, m.begin_at, COALESCE(m.end_at, 0), m.team_a_id, m.team_b_id, COALESCE(m.status, ''), COALESCE(m.streams_json, '[]'), COALESCE(m.score_json, '[]'), m.tournament_id, COALESCE(t.name, ''), COALESCE(t.begin_at, 0), m.hltv_url, m.is_playoff, COALESCE(t.end_at, 0)`

// userMatchFilter — матчи пользователя: его команды, а при включенном
// флаге еще и плей-офф подписанных турниров.
// Параметры: user_id, withTournaments (0/1), user_id.
const userMatchFilter = `(
	EXISTS (SELECT 1 FROM subscriptions s WHERE s.user_id = ? AND s.team_id IN (m.team_a_id, m.team_b_id))
	OR (? = 1 AND m.is_playoff = 1 AND EXISTS (
		SELECT 1 FROM tournament_subscriptions ts WHERE ts.user_id = ? AND ts.tournament_id = m.tournament_id))
)`

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (s *Storage) ProcessMatch(ctx context.Context, m domain.Match) (domain.MatchChange, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.MatchChange{}, err
	}
	defer tx.Rollback()

	// Турнир — отдельной строкой: имя/старт живут в tournaments,
	// в matches только ключ. Без serie (id=0) — пропускаем, матч
	// ляжет в корзину "Прочие".
	if m.TournamentID != 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO tournaments (id, name, begin_at, end_at, updated_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET name = excluded.name, begin_at = excluded.begin_at,
				end_at = CASE WHEN excluded.end_at > 0 THEN excluded.end_at ELSE tournaments.end_at END,
				updated_at = excluded.updated_at`,
			m.TournamentID, m.Tournament, endAtUnix(m.TournamentBeginAt), endAtUnix(m.TournamentEndAt), time.Now().Unix()); err != nil {
			return domain.MatchChange{}, err
		}
		// Связь переживает CleanOldMatches: по ней меню турниров находит
		// серии, где команда уже вылетела.
		for _, teamID := range []int{m.TeamAID, m.TeamBID} {
			if teamID == 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO tournament_teams (tournament_id, team_id) VALUES (?, ?)`,
				m.TournamentID, teamID); err != nil {
				return domain.MatchChange{}, err
			}
		}
	}

	var dbTimeUnix int64
	var dbTeamA, dbTeamB, dbStatus string
	var dbNotified int

	err = tx.QueryRowContext(ctx, `SELECT begin_at, team_a, team_b, COALESCE(status, ''), COALESCE(notified, 0) FROM matches WHERE id = ?`, m.ID).
		Scan(&dbTimeUnix, &dbTeamA, &dbTeamB, &dbStatus, &dbNotified)

	if err == sql.ErrNoRows {
		slog.Debug("ProcessMatch new",
			slog.Int("match_id", m.ID),
			slog.String("teams", fmt.Sprintf("%s vs %s", m.TeamA, m.TeamB)),
			slog.String("status", m.Status),
			slog.Int64("begin_at", m.Time.Unix()),
		)
		_, err = tx.ExecContext(ctx,
			`INSERT INTO matches (id, team_a, team_b, team_a_id, team_b_id, begin_at, end_at, status, streams_json, score_json, tournament_id, is_playoff) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			m.ID, m.TeamA, m.TeamB, m.TeamAID, m.TeamBID, m.Time.Unix(), endAtUnix(m.EndAt), m.Status, encodeStreams(m.Streams), encodeScore(m), m.TournamentID, boolInt(m.IsPlayoff),
		)
		if err != nil {
			return domain.MatchChange{}, err
		}
		if err := tx.Commit(); err != nil {
			return domain.MatchChange{}, err
		}
		return domain.MatchChange{IsNew: true}, nil
	} else if err != nil {
		return domain.MatchChange{}, err
	}

	oldTime := time.Unix(dbTimeUnix, 0)
	timeChanged := dbTimeUnix != m.Time.Unix()
	change := domain.MatchChange{
		TimeChanged:    timeChanged,
		MinorTimeShift: timeChanged && m.Time.Sub(oldTime).Abs() < domain.MinorTimeShift,
		TeamsChanged:   !sameTeamPair(dbTeamA, dbTeamB, m.TeamA, m.TeamB),
		StatusChanged:  dbStatus != m.Status,
		OldTime:        oldTime,
		OldTeamA:       dbTeamA,
		OldTeamB:       dbTeamB,
		OldStatus:      dbStatus,
	}

	slog.Debug("ProcessMatch update",
		slog.Int("match_id", m.ID),
		slog.String("teams", fmt.Sprintf("%s vs %s", m.TeamA, m.TeamB)),
		slog.Bool("time_changed", change.TimeChanged),
		slog.Bool("minor_time_shift", change.MinorTimeShift),
		slog.Bool("teams_changed", change.TeamsChanged),
		slog.Bool("status_changed", change.StatusChanged),
	)

	// Крупный сдвиг времени перевооружает напоминание "за 5 минут": иначе
	// после уже отправленного напоминания повторное не придет никогда.
	// Мелкие задержки (< MinorTimeShift) флаг не трогают — иначе флуд.
	newNotified := dbNotified
	if change.TimeChanged && !change.MinorTimeShift {
		newNotified = 0
	}

	// Смена соперника делает найденную страницу HLTV неверной: сбрасываем
	// ссылку, резолвер найдет ее заново для новой пары.
	resetHLTV := 0
	if change.TeamsChanged {
		resetHLTV = 1
	}

	_, err = tx.ExecContext(ctx,
		`UPDATE matches SET begin_at = ?, end_at = ?, team_a = ?, team_b = ?, team_a_id = ?, team_b_id = ?, status = ?, notified = ?, streams_json = ?, score_json = ?, tournament_id = ?, is_playoff = ?,
			hltv_url = CASE WHEN ? = 1 THEN '' ELSE hltv_url END,
			hltv_checked_at = CASE WHEN ? = 1 THEN 0 ELSE hltv_checked_at END
		WHERE id = ?`,
		m.Time.Unix(), endAtUnix(m.EndAt), m.TeamA, m.TeamB, m.TeamAID, m.TeamBID, m.Status, newNotified, encodeStreams(m.Streams), encodeScore(m), m.TournamentID, boolInt(m.IsPlayoff),
		resetHLTV, resetHLTV, m.ID,
	)
	if err != nil {
		return domain.MatchChange{}, err
	}

	if err := tx.Commit(); err != nil {
		return domain.MatchChange{}, err
	}
	return change, nil
}

// sameTeamPair сравнивает пары команд без учета порядка: API не гарантирует
// порядок opponents, и простая перестановка местами — не смена соперника.
func sameTeamPair(a1, b1, a2, b2 string) bool {
	return (a1 == a2 && b1 == b2) || (a1 == b2 && b1 == a2)
}

// GetScheduleMatches возвращает live и предстоящие матчи пользователя одним запросом.
// untilUnix — правая граница для upcoming (begin_at <= untilUnix); 0 = без границы.
// Live (status=running) в окно не режется. withTournaments добавляет
// плей-офф матчи подписанных турниров.
func (s *Storage) GetScheduleMatches(userID int64, untilUnix int64, withTournaments bool) (live, upcoming []domain.Match, err error) {
	nowUnix := time.Now().Unix()
	rows, err := s.db.Query(`
		SELECT `+matchSelectCols+`
		FROM matches m
		LEFT JOIN tournaments t ON t.id = m.tournament_id
		WHERE `+userMatchFilter+` AND (
			m.status = 'running'
			OR (m.status IN ('not_started', 'postponed')
				AND m.begin_at >= ? AND (? = 0 OR m.begin_at <= ?))
		)
		ORDER BY m.begin_at ASC
	`, userID, boolInt(withTournaments), userID, nowUnix-24*60*60, untilUnix, untilUnix)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var matches []domain.Match
	for rows.Next() {
		m, err := scanMatchRow(rows)
		if err != nil {
			return nil, nil, fmt.Errorf("чтение матча: %w", err)
		}
		matches = append(matches, m)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	s.FillStreamChannels(matches)
	for _, m := range matches {
		if m.Status == "running" {
			live = append(live, m)
		} else {
			upcoming = append(upcoming, m)
		}
	}
	return live, upcoming, nil
}

// GetScoreMatches возвращает матчи со счетом для кнопки 📊: идущие сейчас
// и завершенные (finished + локальный post_match). Только из БД, без API.
// not_started сюда не попадают — счета у них нет. withTournaments — как
// в GetScheduleMatches.
func (s *Storage) GetScoreMatches(userID int64, withTournaments bool) ([]domain.Match, error) {
	rows, err := s.db.Query(`
		SELECT `+matchSelectCols+`
		FROM matches m
		LEFT JOIN tournaments t ON t.id = m.tournament_id
		WHERE `+userMatchFilter+` AND m.status IN ('running', 'finished', 'post_match')
		ORDER BY m.begin_at ASC
	`, userID, boolInt(withTournaments), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var matches []domain.Match
	for rows.Next() {
		m, err := scanMatchRow(rows)
		if err != nil {
			return nil, fmt.Errorf("чтение матча: %w", err)
		}
		matches = append(matches, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.FillStreamChannels(matches)
	return matches, nil
}

// GetUpcomingMatches возвращает ID матча и участников для сверки с API.
func (s *Storage) GetUpcomingMatches(ctx context.Context) ([]domain.Match, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, COALESCE(team_a_id, 0), COALESCE(team_b_id, 0)
		FROM matches WHERE begin_at > ? AND status IN ('not_started', 'postponed')
		ORDER BY begin_at, id`, time.Now().Unix())
	if err != nil {
		return nil, fmt.Errorf("матчи для сверки: %w", err)
	}
	defer rows.Close()
	var matches []domain.Match
	for rows.Next() {
		var m domain.Match
		if err := rows.Scan(&m.ID, &m.TeamAID, &m.TeamBID); err != nil {
			return nil, fmt.Errorf("чтение матча для сверки: %w", err)
		}
		matches = append(matches, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("обход матчей для сверки: %w", err)
	}
	return matches, nil
}

func (s *Storage) DeleteMatch(ctx context.Context, id int) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM matches WHERE id = ?`, id); err != nil {
		return fmt.Errorf("удаление матча %d: %w", id, err)
	}
	return nil
}

func (s *Storage) CleanOldMatches() {
	res, err := s.db.Exec(`DELETE FROM matches WHERE begin_at < ?`, time.Now().Add(-24*time.Hour).Unix())
	if err != nil {
		slog.Error("Ошибка при очистке старых матчей", slog.Any("error", err))
		return
	}
	if n, err := res.RowsAffected(); err == nil && n > 0 {
		slog.Info("Очистка старых матчей", slog.Int64("deleted", n))
	}
}

// staleRunningIDs возвращает id из running, которых нет в ответе API.
func staleRunningIDs(running []int, apiMatchIDs map[int]bool) []int {
	var stale []int
	for _, id := range running {
		if !apiMatchIDs[id] {
			stale = append(stale, id)
		}
	}
	return stale
}

// CleanStaleRunningMatches переводит в post_match матчи со статусом running,
// которых больше нет в ответе API. Разницу считаем в Go: NOT IN нельзя
// чанковать (каждый чанк пометил бы матчи из соседних чанков как зависшие),
// а UPDATE ... IN (stale) чанкуется безопасно. Все в одной транзакции.
func (s *Storage) CleanStaleRunningMatches(ctx context.Context, apiMatchIDs map[int]bool) {
	slog.Debug("CleanStaleRunningMatches", slog.Int("api_matches", len(apiMatchIDs)))

	n, err := s.markStaleRunning(ctx, apiMatchIDs)
	if err != nil {
		slog.Error("Ошибка при очистке зависших running-матчей", slog.Any("error", err))
		return
	}
	if n > 0 {
		slog.Info("Зависшие running-матчи переведены в post_match", slog.Int64("updated", n))
	}
}

func (s *Storage) markStaleRunning(ctx context.Context, apiMatchIDs map[int]bool) (int64, error) {
	// Чанкуем IN-клаузу под лимит переменных SQLite (999/32766).
	const chunkSize = 500

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("открытие транзакции: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT id FROM matches WHERE status = 'running'`)
	if err != nil {
		return 0, fmt.Errorf("выборка running-матчей: %w", err)
	}
	var running []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, fmt.Errorf("чтение id running-матча: %w", err)
		}
		running = append(running, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("обход running-матчей: %w", err)
	}
	// Закрываем до UPDATE: в транзакции одно соединение.
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("закрытие выборки running-матчей: %w", err)
	}

	stale := staleRunningIDs(running, apiMatchIDs)
	var updated int64
	for start := 0; start < len(stale); start += chunkSize {
		end := min(start+chunkSize, len(stale))
		chunk := stale[start:end]
		args := make([]any, len(chunk))
		placeholders := make([]string, len(chunk))
		for i, id := range chunk {
			args[i] = id
			placeholders[i] = "?"
		}
		res, err := tx.ExecContext(ctx, `UPDATE matches SET status = 'post_match'
			WHERE status = 'running' AND id IN (`+strings.Join(placeholders, ",")+`)`, args...)
		if err != nil {
			return 0, fmt.Errorf("обновление зависших матчей: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil {
			updated += n
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("коммит: %w", err)
	}
	return updated, nil
}

func (s *Storage) GetMatchesForReminder() ([]domain.Match, error) {
	now := time.Now().Unix()
	fiveMinsLater := now + (5 * 60)

	rows, err := s.db.Query(`
		SELECT `+matchSelectCols+`
		FROM matches m
		LEFT JOIN tournaments t ON t.id = m.tournament_id
		WHERE m.begin_at > ? AND m.begin_at <= ? AND m.notified = 0 AND m.status IN ('not_started','postponed')
	`, now, fiveMinsLater)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var matches []domain.Match
	for rows.Next() {
		m, err := scanMatchRow(rows)
		if err != nil {
			return nil, fmt.Errorf("чтение матча: %w", err)
		}
		matches = append(matches, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.FillStreamChannels(matches)
	return matches, nil
}

func (s *Storage) MarkMatchAsNotified(ctx context.Context, match domain.Match) error {
	_, err := s.db.ExecContext(ctx, `UPDATE matches SET notified = 1 WHERE id = ? AND begin_at = ?`, match.ID, match.Time.Unix())
	return err
}
