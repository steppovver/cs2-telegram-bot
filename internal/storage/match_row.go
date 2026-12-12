package storage

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"cs2bot/internal/domain"
)

// encodeStreams сериализует весь список стримов в JSON для колонки streams_json.
// Лимит max_streams_per_match применяется при рендере, а не в БД, чтобы смена
// конфига не требовала перефетча API.
func encodeStreams(streams []domain.MatchStream) string {
	if len(streams) == 0 {
		return "[]"
	}
	b, err := json.Marshal(streams)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// decodeStreams разбирает streams_json обратно в слайс.
// Пустые/битые значения дают nil — рендер покажет fallback на поиск.
func decodeStreams(raw sql.NullString) []domain.MatchStream {
	s := ""
	if raw.Valid {
		s = strings.TrimSpace(raw.String)
	}
	if s == "" || s == "[]" {
		return nil
	}
	var out []domain.MatchStream
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil
	}
	// Отсекаем мусор без URL на случай старых/битых записей.
	kept := out[:0]
	for _, st := range out {
		if strings.TrimSpace(st.URL) == "" {
			continue
		}
		kept = append(kept, st)
	}
	return kept
}

// scorePayload — формат колонки score_json: счет, карты и метаданные матча.
type scorePayload struct {
	Results   []domain.MatchResult `json:"results"`
	Games     []domain.MatchGame   `json:"games"`
	NumGames  int                  `json:"num_games"`
	StageName string               `json:"stage_name,omitempty"`
	RoundName string               `json:"round_name,omitempty"`
}

// encodeScore сериализует счет серии и карты для колонки score_json.
func encodeScore(m domain.Match) string {
	if len(m.Results) == 0 && len(m.Games) == 0 && m.NumberOfGames == 0 && m.StageName == "" && m.RoundName == "" {
		return "[]"
	}
	b, err := json.Marshal(scorePayload{
		Results: m.Results, Games: m.Games, NumGames: m.NumberOfGames,
		StageName: m.StageName, RoundName: m.RoundName,
	})
	if err != nil {
		return "[]"
	}
	return string(b)
}

// decodeScore разбирает score_json обратно в матч.
// Пустые/битые значения оставляют Results/Games/NumberOfGames пустыми.
func decodeScore(raw sql.NullString, m *domain.Match) {
	s := ""
	if raw.Valid {
		s = strings.TrimSpace(raw.String)
	}
	if s == "" || s == "[]" {
		return
	}
	var p scorePayload
	if err := json.Unmarshal([]byte(s), &p); err != nil {
		return
	}
	m.Results = p.Results
	m.Games = p.Games
	m.NumberOfGames = p.NumGames
	m.StageName = p.StageName
	m.RoundName = p.RoundName
}

// endAtUnix переводит EndAt в unix для БД: 0 = неизвестно.
func endAtUnix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// fillTournament переносит данные JOIN-строки tournaments в матч.
// Нет строки (id=0) — поля остаются пустыми, рендер положит матч
// в корзину "Прочие".
func fillTournament(m *domain.Match, name sql.NullString, beginUnix, endUnix int64) {
	if name.Valid {
		m.Tournament = name.String
	}
	if beginUnix > 0 {
		m.TournamentBeginAt = time.Unix(beginUnix, 0)
	}
	if endUnix > 0 {
		m.TournamentEndAt = time.Unix(endUnix, 0)
	}
}

// scanMatchRow читает строку с колонками matchSelectCols в domain.Match.
func scanMatchRow(rows *sql.Rows) (domain.Match, error) {
	var m domain.Match
	var unixTime, endUnix int64
	var teamAID, teamBID sql.NullInt64
	var status string
	var streamsRaw, scoreRaw, tournamentName sql.NullString
	var tournamentBegin, tournamentEnd int64
	var isPlayoff int
	if err := rows.Scan(
		&m.ID, &m.TeamA, &m.TeamB, &unixTime, &endUnix,
		&teamAID, &teamBID, &status, &streamsRaw, &scoreRaw,
		&m.TournamentID, &tournamentName, &tournamentBegin, &m.HLTVURL,
		&isPlayoff, &tournamentEnd,
	); err != nil {
		return domain.Match{}, err
	}
	m.Time = time.Unix(unixTime, 0)
	if endUnix > 0 {
		m.EndAt = time.Unix(endUnix, 0)
	}
	m.TeamAID = int(teamAID.Int64)
	m.TeamBID = int(teamBID.Int64)
	m.Status = status
	m.Streams = decodeStreams(streamsRaw)
	decodeScore(scoreRaw, &m)
	fillTournament(&m, tournamentName, tournamentBegin, tournamentEnd)
	m.IsPlayoff = isPlayoff != 0
	return m, nil
}
