package bot

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"gopkg.in/telebot.v3"
)

type inputKind int

const (
	inputNone inputKind = iota
	inputHour
	inputOffset
)

type digestInput struct {
	kind    inputKind
	expires time.Time
}

func (b *Bot) setInput(userID int64, kind inputKind) {
	b.inputMu.Lock()
	defer b.inputMu.Unlock()
	if kind == inputNone {
		delete(b.inputs, userID)
		return
	}
	b.inputs[userID] = digestInput{kind, time.Now().Add(30 * time.Minute)}
}

func (b *Bot) expireInputs(now time.Time) {
	b.inputMu.Lock()
	defer b.inputMu.Unlock()
	for id, input := range b.inputs {
		if !now.Before(input.expires) {
			delete(b.inputs, id)
		}
	}
}

func (b *Bot) pendingInput(userID int64) inputKind {
	b.inputMu.Lock()
	defer b.inputMu.Unlock()
	input := b.inputs[userID]
	if !time.Now().Before(input.expires) {
		return inputNone
	}
	return input.kind
}

func (b *Bot) saveDigestInput(c telebot.Context, kind inputKind) error {
	id := c.Sender().ID
	raw := strings.TrimSpace(c.Message().Text)
	var value int
	if kind == inputHour {
		hour, err := strconv.Atoi(raw)
		if err != nil || hour < 0 || hour > 23 {
			return c.Send("Нужно число от 0 до 23. Попробуйте еще раз:", b.mainMenu, telebot.NoPreview)
		}
		value = hour
	} else {
		off, ok := parseUTCOffset(raw)
		if !ok {
			return c.Send("Нужно число от -12 до +14. Например: 3, -5, +10. Попробуйте еще раз:", b.mainMenu, telebot.NoPreview)
		}
		value = off
	}
	b.setInput(id, inputNone)
	settings, err := b.storage.GetDigestSettings(id)
	if err != nil {
		slog.Error("Чтение настроек дайджеста", "user_id", id, "error", err)
		return c.Send("Не удалось сохранить. Попробуйте позже.", b.mainMenu, telebot.NoPreview)
	}
	wall := wallHour(settings.HourUTC, settings.UtcOffset)
	off := settings.UtcOffset
	var text string
	if kind == inputHour {
		wall = value
		err = b.storage.SetDigestHour(id, wantUTCHour(wall, off))
		text = fmt.Sprintf("Время дайджеста: %d:00 UTC%+d", wall, off)
	} else {
		off = value
		err = b.storage.SetUserOffset(id, off)
		text = fmt.Sprintf("Часовой пояс: UTC%+d", off)
	}
	if err != nil {
		slog.Error("Запись настроек дайджеста", "user_id", id, "error", err)
		return c.Send("Не удалось сохранить. Попробуйте позже.", b.mainMenu, telebot.NoPreview)
	}
	if err := c.Send(text, b.mainMenu, telebot.NoPreview); err != nil {
		return fmt.Errorf("подтверждение настроек: %w", err)
	}
	return c.Send(digestStatusText(settings.Enabled, wall, off), telebot.ModeHTML, b.buildDigestKeyboardRaw(settings.Enabled, wall, off), telebot.NoPreview)
}
