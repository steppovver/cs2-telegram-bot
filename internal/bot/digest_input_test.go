package bot

import (
	"testing"
	"time"
)

func TestInputIsExclusiveAndExpires(t *testing.T) {
	b := New(nil, nil, nil, nil, nil, nil)
	b.setInput(1, inputHour)
	b.setInput(1, inputOffset)
	if b.pendingInput(1) != inputOffset || b.pendingInput(2) != inputNone {
		t.Fatal("неверный режим ввода")
	}
	b.expireInputs(time.Now().Add(time.Hour))
	if len(b.inputs) != 0 {
		t.Fatal("остался просроченный ввод")
	}
}
