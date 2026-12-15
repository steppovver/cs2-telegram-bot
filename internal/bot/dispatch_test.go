package bot

import (
	"testing"
	"time"

	"gopkg.in/telebot.v3"
)

func TestHandlersFinishBeforeStartReturns(t *testing.T) {
	tb, err := telebot.NewBot(telebot.Settings{Offline: true, Synchronous: true, Poller: longPoller{}})
	if err != nil {
		t.Fatal(err)
	}
	p := newTestWebhookPoller(t)
	server, calls := fakeTelegramAPI(t, 0)
	tb.URL = server.URL
	tb.Poller = p
	app := New(tb, nil, nil, nil, nil, nil)
	app.RegisterHandlers()
	entered := make(chan struct{})
	release := make(chan struct{})
	tb.Handle("/hold", func(c telebot.Context) error { close(entered); <-release; return nil })
	done := make(chan struct{})
	go func() { app.Start(); close(done) }()
	waitFor(t, "start", func() bool { return calls.Load() == 1 })
	tb.Updates <- telebot.Update{Message: &telebot.Message{Text: "/hold", Sender: &telebot.User{ID: 1}, Chat: &telebot.Chat{ID: 1}}}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("handler did not start")
	}
	app.Stop()
	select {
	case <-done:
		t.Fatal("shutdown skipped active handler")
	default:
	}
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown blocked")
	}
}
