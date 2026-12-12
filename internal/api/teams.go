package api

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"cs2bot/internal/domain"
)

const (
	teamsAPI     = "https://api.pandascore.co/csgo/teams"
	teamsPerPage = 100
)

// FetchTeams забирает каталог команд целиком. Пустая страница — конец.
// Сбойная страница повторяется до maxAttempts раз, как страницы матчей:
// сеть, 429 и 5xx ждут и пробуют снова, прочий 4xx сразу ошибка.
func (c *Client) FetchTeams(ctx context.Context) ([]domain.CatalogTeam, error) {
	var all []domain.CatalogTeam
	seen := make(map[int64]bool)
	for page := 1; ; page++ {
		if page > 1 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
		}
		pageURL := fmt.Sprintf("%s?page[number]=%d&page[size]=%d", teamsAPI, page, teamsPerPage)
		var batch []domain.CatalogTeam
		if _, err := c.getPage(ctx, pageURL, &batch); err != nil {
			return nil, fmt.Errorf("страница %d: %w", page, err)
		}
		if batch == nil {
			return nil, fmt.Errorf("страница %d: ожидался массив команд", page)
		}
		if len(batch) == 0 {
			return all, nil
		}
		before := len(seen)
		for _, team := range batch {
			seen[team.ID] = true
		}
		if len(seen) == before {
			return nil, fmt.Errorf("страница %d не содержит новых команд", page)
		}
		all = append(all, batch...)
		slog.Debug("Страница каталога", "page", page, "teams", len(batch))
	}
}
