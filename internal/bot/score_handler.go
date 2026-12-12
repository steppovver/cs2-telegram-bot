package bot

import (
	"cs2bot/internal/message"
	"fmt"
	"log/slog"

	"gopkg.in/telebot.v3"
)

// handleScore показывает счет по явному запросу (кнопка 📊): идущие сейчас
// и завершенные матчи команд пользователя. Только из БД, без API.
// Счет нигде не пушится сам — защита от спойлеров.
func (b *Bot) handleScore(c telebot.Context) error {
	if c.Sender() == nil {
		return nil
	}
	userID := c.Sender().ID
	text, err := b.buildScoreView(userID)
	if err != nil {
		slog.Error("Ошибка получения матчей со счетом", slog.Int64("user_id", userID), slog.Any("error", err))
		return c.Send("Ошибка получения счета.", telebot.NoPreview)
	}
	return b.sendChunked(c, text)
}

// buildScoreView собирает текст счета: матчи команд и плей-офф
// подписанных турниров.
func (b *Bot) buildScoreView(userID int64) (string, error) {
	subs, err := b.storage.GetUserSubscriptions(userID)
	if err != nil {
		return "", fmt.Errorf("подписки на команды: %w", err)
	}
	hasTournaments, err := b.storage.HasTournamentSubscriptions(userID)
	if err != nil {
		return "", err
	}
	if len(subs) == 0 && !hasTournaments {
		return noSubscriptionsText, nil
	}

	matches, err := b.storage.GetScoreMatches(userID, hasTournaments)
	if err != nil {
		return "", fmt.Errorf("матчи со счетом: %w", err)
	}
	utcOffset, err := b.storage.GetUserOffset(userID)
	if err != nil {
		return "", fmt.Errorf("часовой пояс: %w", err)
	}
	return message.Score(matches, subs, utcOffset, hasTournaments), nil
}
