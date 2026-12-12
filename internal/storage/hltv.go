package storage

import (
	"fmt"
	"strings"
	"time"

	"cs2bot/internal/domain"
)

// SetMatchHLTV сохраняет результат поиска страницы матча на HLTV.
// Пустой url с checkedAt означает "искали, не нашли" (повтор по TTL).
func (s *Storage) SetMatchHLTV(matchID int, url string, checkedAt time.Time) error {
	if _, err := s.db.Exec(`UPDATE matches SET hltv_url = ?, hltv_checked_at = ? WHERE id = ?`,
		url, checkedAt.Unix(), matchID); err != nil {
		return fmt.Errorf("сохранение ссылки HLTV матча %d: %w", matchID, err)
	}
	return nil
}

// GetHLTVURLs возвращает найденные ссылки HLTV для набора матчей.
// Матчи без ссылки в результат не попадают.
func (s *Storage) GetHLTVURLs(matchIDs []int) (map[int]string, error) {
	out := make(map[int]string, len(matchIDs))
	if len(matchIDs) == 0 {
		return out, nil
	}
	const chunk = 500
	for start := 0; start < len(matchIDs); start += chunk {
		part := matchIDs[start:min(start+chunk, len(matchIDs))]

		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		rows, err := s.db.Query(`SELECT id, hltv_url FROM matches WHERE hltv_url != '' AND id IN (`+placeholders+`)`, args...)
		if err != nil {
			return nil, fmt.Errorf("чтение ссылок HLTV: %w", err)
		}
		for rows.Next() {
			var id int
			var u string
			if err := rows.Scan(&id, &u); err != nil {
				rows.Close()
				return nil, fmt.Errorf("скан ссылки HLTV: %w", err)
			}
			out[id] = u
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, fmt.Errorf("чтение ссылок HLTV: %w", err)
		}
	}
	return out, nil
}

// GetMatchesForHLTVResolve возвращает матчи с известными командами,
// начало которых попадает в [from, to], у которых ссылка HLTV еще не найдена
// и последняя попытка поиска была до retryBefore (или не было вовсе).
// Название турнира нужно для проверки найденной страницы.
func (s *Storage) GetMatchesForHLTVResolve(from, to, retryBefore time.Time) ([]domain.Match, error) {
	rows, err := s.db.Query(`
		SELECT m.id, m.team_a, m.team_b, m.begin_at, COALESCE(t.name, '')
		FROM matches m
		LEFT JOIN tournaments t ON t.id = m.tournament_id
		WHERE m.begin_at >= ? AND m.begin_at <= ?
		  AND m.team_a != 'TBD' AND m.team_b != 'TBD'
		  AND m.hltv_url = '' AND m.hltv_checked_at < ?
		ORDER BY m.begin_at ASC
	`, from.Unix(), to.Unix(), retryBefore.Unix())
	if err != nil {
		return nil, fmt.Errorf("выборка матчей для HLTV: %w", err)
	}
	defer rows.Close()

	var matches []domain.Match
	for rows.Next() {
		var m domain.Match
		var unixTime int64
		if err := rows.Scan(&m.ID, &m.TeamA, &m.TeamB, &unixTime, &m.Tournament); err != nil {
			return nil, fmt.Errorf("скан матча для HLTV: %w", err)
		}
		m.Time = time.Unix(unixTime, 0)
		matches = append(matches, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("выборка матчей для HLTV: %w", err)
	}
	return matches, nil
}
