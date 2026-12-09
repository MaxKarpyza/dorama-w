//go:build windows && !android && !server

package instance

import (
	"fmt"
	"testing"
	"time"
)

func TestAcquireIsExclusive(t *testing.T) {
	id := fmt.Sprintf("test-%d", time.Now().UnixNano())
	if !Acquire(id) {
		t.Fatal("первый Acquire должен забрать блокировку")
	}
	if Acquire(id) {
		t.Fatal("второй Acquire должен вернуть false")
	}
}
