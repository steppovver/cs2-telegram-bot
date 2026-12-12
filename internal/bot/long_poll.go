package bot

import (
	"encoding/json"
	"fmt"
	"time"

	"gopkg.in/telebot.v3"
)

// LongPoller из telebot 3.3.8 блокируется на полном канале при Stop
// и повторяет запрос без паузы даже после немедленной ошибки сети.
type longPoller struct{}

func (longPoller) Poll(b *telebot.Bot, dest chan telebot.Update, stop chan struct{}) {
	offset := 1
	delay := time.Second
	for {
		select {
		case <-stop:
			return
		default:
		}
		data, err := b.Raw("getUpdates", map[string]int{"offset": offset, "timeout": 10})
		var response struct{ Result []telebot.Update }
		if err == nil {
			err = json.Unmarshal(data, &response)
		}
		if err == nil && response.Result == nil {
			err = fmt.Errorf("отсутствует список обновлений")
		}
		if err != nil {
			select {
			case <-stop:
				return
			default:
			}
			b.OnError(fmt.Errorf("getUpdates: %w", err), nil)
			select {
			case <-stop:
				return
			case <-time.After(delay):
			}
			delay = min(2*delay, 30*time.Second)
			continue
		}
		delay = time.Second
		for _, update := range response.Result {
			select {
			case <-stop:
				return
			case dest <- update:
				offset = update.ID + 1
			}
		}
	}
}
