package bot

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"gopkg.in/telebot.v3"
)

func (b *Bot) handleDigestMenu(c telebot.Context) error {
	if c.Sender() == nil {
		return nil
	}
	settings, err := b.storage.GetDigestSettings(c.Sender().ID)
	if err != nil {
		slog.Error("Ошибка получения настроек дайджеста", slog.Int64("user_id", c.Sender().ID), slog.Any("error", err))
		return c.Send("Не удалось загрузить настройки. Попробуйте позже.", telebot.NoPreview)
	}
	wall := wallHour(settings.HourUTC, settings.UtcOffset)
	return c.Send(digestStatusText(settings.Enabled, wall, settings.UtcOffset), telebot.ModeHTML, b.buildDigestKeyboardRaw(settings.Enabled, wall, settings.UtcOffset), telebot.NoPreview)
}

func (b *Bot) handleDigestCallback(c telebot.Context) error {
	if c.Callback() == nil || c.Sender() == nil {
		return nil
	}
	userID := c.Sender().ID
	data := strings.TrimSpace(c.Callback().Data)

	switch {
	case data == "toggle":
		b.setInput(userID, inputNone)
		settings, err := b.storage.GetDigestSettings(userID)
		if err != nil {
			slog.Error("Ошибка получения настроек дайджеста", slog.Int64("user_id", userID), slog.Any("error", err))
			return c.Respond(&telebot.CallbackResponse{Text: "Внутренняя ошибка. Попробуйте позже."})
		}
		if err := b.storage.SetDigestEnabled(userID, !settings.Enabled); err != nil {
			slog.Error("Ошибка изменения настроек дайджеста", slog.Int64("user_id", userID), slog.Any("error", err))
			return c.Respond(&telebot.CallbackResponse{Text: "Не удалось сохранить."})
		}
		settings.Enabled = !settings.Enabled
		slog.Info("Дайджест переключен", slog.Int64("user_id", userID), slog.Bool("enabled", settings.Enabled))
		toast := "Ежедневный дайджест включен!"
		if !settings.Enabled {
			toast = "Ежедневный дайджест выключен."
		}
		_ = c.Respond(&telebot.CallbackResponse{Text: toast})
		return b.editDigestMessage(c, settings.Enabled, wallHour(settings.HourUTC, settings.UtcOffset), settings.UtcOffset)

	case data == "tz_minus" || data == "tz_plus":
		b.setInput(userID, inputNone)
		settings, err := b.storage.GetDigestSettings(userID)
		if err != nil {
			return c.Respond(&telebot.CallbackResponse{Text: "Внутренняя ошибка. Попробуйте позже."})
		}
		wall := wallHour(settings.HourUTC, settings.UtcOffset)
		off := settings.UtcOffset
		if data == "tz_minus" {
			off--
			if off < minUTCOffset {
				off = maxUTCOffset
			}
		} else {
			off++
			if off > maxUTCOffset {
				off = minUTCOffset
			}
		}
		// SetUserOffset сохраняет местный час в той же транзакции.
		if err := b.storage.SetUserOffset(userID, off); err != nil {
			slog.Error("Ошибка изменения пояса", slog.Int64("user_id", userID), slog.Any("error", err))
			return c.Respond(&telebot.CallbackResponse{Text: "Не удалось сохранить."})
		}
		_ = c.Respond(&telebot.CallbackResponse{Text: fmt.Sprintf("Часовой пояс: UTC%+d", off)})
		return b.editDigestMessage(c, settings.Enabled, wall, off)

	case data == "tz_custom":
		b.setInput(userID, inputOffset)
		_ = c.Respond(&telebot.CallbackResponse{Text: "Введите сдвиг"})
		return c.Send("Введите сдвиг от UTC в часах от -12 до +14 (например: 3, -5, +10):", b.mainMenu, telebot.NoPreview)

	case data == "tz_noop":
		return c.Respond()

	case data == "hour_custom":
		off, err := b.storage.GetUserOffset(userID)
		if err != nil {
			return fmt.Errorf("часовой пояс: %w", err)
		}
		b.setInput(userID, inputHour)
		if err := c.Respond(&telebot.CallbackResponse{Text: "Введите час"}); err != nil {
			c.Bot().OnError(err, c)
		}
		return c.Send(fmt.Sprintf("Введите час от 0 до 23 в вашем поясе (UTC%+d), в который присылать дайджест:", off), b.mainMenu, telebot.NoPreview)

	case strings.HasPrefix(data, "hour_"):
		b.setInput(userID, inputNone)
		wall, err := strconv.Atoi(strings.TrimPrefix(data, "hour_"))
		if err != nil || wall < 0 || wall > 23 {
			return c.Respond(&telebot.CallbackResponse{Text: "Некорректный час."})
		}
		settings, err := b.storage.GetDigestSettings(userID)
		if err != nil {
			return c.Respond(&telebot.CallbackResponse{Text: "Внутренняя ошибка. Попробуйте позже."})
		}
		if err := b.storage.SetDigestHour(userID, wantUTCHour(wall, settings.UtcOffset)); err != nil {
			slog.Error("Ошибка изменения часа дайджеста", slog.Int64("user_id", userID), slog.Any("error", err))
			return c.Respond(&telebot.CallbackResponse{Text: "Не удалось сохранить."})
		}
		_ = c.Respond(&telebot.CallbackResponse{Text: fmt.Sprintf("Время дайджеста: %d:00 UTC%+d", wall, settings.UtcOffset)})
		return b.editDigestMessage(c, settings.Enabled, wall, settings.UtcOffset)

	default:
		return c.Respond(&telebot.CallbackResponse{Text: "Неизвестное действие."})
	}
}

func (b *Bot) editDigestMessage(c telebot.Context, enabled bool, hour, utcOffset int) error {
	if c.Message() == nil {
		return nil
	}
	return c.Edit(digestStatusText(enabled, hour, utcOffset), b.buildDigestKeyboardRaw(enabled, hour, utcOffset), telebot.ModeHTML)
}

func digestStatusText(enabled bool, hour, utcOffset int) string {
	status := "выключен ❌"
	if enabled {
		status = "включен ✅"
	}
	return fmt.Sprintf("⏰ <b>Ежедневный дайджест</b>\n\nСтатус: %s\nВремя: %d:00 UTC%+d\n\nКаждое утро пришлем матчи ваших команд на 24 часа вперед. Если матчей нет — промолчим.",
		status, hour, utcOffset)
}

func (b *Bot) buildDigestKeyboardRaw(enabled bool, hour, utcOffset int) *telebot.ReplyMarkup {
	menu := &telebot.ReplyMarkup{}

	toggleText := "Включить"
	if enabled {
		toggleText = "Выключить"
	}
	rows := []telebot.Row{
		menu.Row(menu.Data(toggleText, "digest", "toggle")),
	}

	var hourRow []telebot.Btn
	for _, h := range b.digestHours {
		text := fmt.Sprintf("%d:00", h)
		if h == hour {
			text = "✅ " + text
		}
		hourRow = append(hourRow, menu.Data(text, "digest", fmt.Sprintf("hour_%d", h)))
	}
	rows = append(rows, menu.Row(hourRow...))
	rows = append(rows, menu.Row(menu.Data("⌨ Свой час", "digest", "hour_custom")))

	tzLabel := fmt.Sprintf("🌍 UTC%+d", utcOffset)
	rows = append(rows, menu.Row(
		menu.Data("➖", "digest", "tz_minus"),
		menu.Data(tzLabel, "digest", "tz_noop"),
		menu.Data("➕", "digest", "tz_plus"),
	))
	rows = append(rows, menu.Row(menu.Data("⌨ Свой пояс", "digest", "tz_custom")))

	menu.Inline(rows...)
	return menu
}
