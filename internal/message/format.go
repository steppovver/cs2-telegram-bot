package message

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
)

// tgChunkLimit — запас под лимит Telegram в 4096 символов на сообщение.
const tgChunkLimit = 3500

func formatTGTime(t time.Time, tgFormat, fallbackLayout string, utcOffset int) string {
	local := t.UTC().Add(time.Duration(utcOffset) * time.Hour)
	fallback := fmt.Sprintf("%s UTC%+d", local.Format(fallbackLayout), utcOffset)
	return tgTimeTag(t, tgFormat, fallback)
}

func formatUpcomingMatchTime(start, now time.Time, utcOffset int) string {
	offset := time.Duration(utcOffset) * time.Hour
	localStart := start.UTC().Add(offset)
	year, month, day := localStart.Date()
	nowYear, nowMonth, nowDay := now.UTC().Add(offset).Date()

	tgFormat, layout := "dt", "02.01.2006 15:04"
	switch {
	case year == nowYear && month == nowMonth && day == nowDay:
		tgFormat, layout = "t", "15:04"
	case year == nowYear && month == nowMonth:
		layout = "2, 15:04"
	case year == nowYear:
		layout = "02.01 15:04"
	}
	return tgTimeTag(start, tgFormat, localStart.Format(layout))
}

func tgTimeTag(t time.Time, format, fallback string) string {
	return fmt.Sprintf(`<tg-time unix="%d" format="%s">%s</tg-time>`, t.Unix(), format, fallback)
}

// Chunks режет HTML, созданный рендером. Ссылки и выделение занимают
// одну строку, а многострочный blockquote держим в одном сообщении.
func Chunks(text string) []string {
	if len(text) <= tgChunkLimit {
		return []string{text}
	}
	var chunks []string
	var cur strings.Builder
	flush := func() {
		if strings.TrimSpace(cur.String()) != "" {
			chunks = append(chunks, cur.String())
		}
		cur.Reset()
	}
	for text != "" {
		end := strings.IndexByte(text, '\n')
		if strings.HasPrefix(text, "<blockquote>") {
			if closeAt := strings.Index(text, "</blockquote>"); closeAt >= 0 {
				end = closeAt + len("</blockquote>") - 1
			}
		}
		if end < 0 {
			end = len(text) - 1
		}
		part := text[:end+1]
		text = text[end+1:]
		if cur.Len()+len(part) > tgChunkLimit {
			flush()
		}
		if len(part) <= tgChunkLimit {
			cur.WriteString(part)
			continue
		}
		// Для одной слишком длинной строки или цитаты сохраняем видимый
		// текст без форматирования. Не разрезаем UTF-8 и HTML-сущности.
		plain := html.UnescapeString(tagPattern.ReplaceAllString(part, ""))
		for _, r := range plain {
			escaped := html.EscapeString(string(r))
			if cur.Len()+len(escaped) > tgChunkLimit {
				flush()
			}
			cur.WriteString(escaped)
		}
	}
	flush()
	return chunks
}

var tagPattern = regexp.MustCompile(`<[^>]+>`)
