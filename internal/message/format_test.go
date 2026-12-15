package message

import (
	"html"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestChunks(t *testing.T) {
	quote := "<blockquote>Турнир\nСерия\nСсылка</blockquote>"
	prefix := strings.Repeat("x", tgChunkLimit-25) + "\n"
	parts := Chunks(prefix + quote)
	if len(parts) != 2 || parts[0] != prefix || parts[1] != quote {
		t.Fatal("цитата разорвана")
	}
	plain := strings.Repeat("🔥я&<", 1200)
	parts = Chunks("<b>" + html.EscapeString(plain) + "</b>")
	var got strings.Builder
	for _, p := range parts {
		if len(p) == 0 || len(p) > tgChunkLimit || !utf8.ValidString(p) {
			t.Fatalf("некорректный фрагмент длины %d", len(p))
		}
		got.WriteString(html.UnescapeString(p))
	}
	if got.String() != plain {
		t.Fatal("длинная строка искажена")
	}
}
