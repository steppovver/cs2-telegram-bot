package bot

import (
	"cs2bot/internal/domain"
	"log/slog"
)

// attachHLTV подставляет найденные ссылки в матчи (на месте). Нужен только
// для матчей, пришедших из API (события поллера): матчи из БД получают
// HLTVURL сразу в селектах storage. Нет ссылки — HLTVURL остается пустым
// и рендер использует поиск Google.
func (b *Bot) attachHLTV(matches []domain.Match) {
	if len(matches) == 0 {
		return
	}
	ids := make([]int, len(matches))
	for i, m := range matches {
		ids[i] = m.ID
	}
	urls, err := b.storage.GetHLTVURLs(ids)
	if err != nil {
		slog.Warn("Не удалось прочитать ссылки HLTV", slog.Any("error", err))
		return
	}
	for i := range matches {
		matches[i].HLTVURL = urls[matches[i].ID]
	}
}
