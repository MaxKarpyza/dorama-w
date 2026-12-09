//go:build windows && !android && !server

package instance

import (
	"errors"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// Экземпляр запирается именованным мутексом до открытия базы: второй процесс
// не успевает тронуть БД, кэш и журнал, а только просит запущенный показать окно.
// Wails' собственный single-instance остаётся вторым слоем (он же доставляет
// уведомление), но его проверка происходит уже после app.New.

var (
	mu     sync.Mutex
	handle windows.Handle
)

// Acquire забирает блокировку. false — приложение уже запущено в этой сессии.
func Acquire(id string) bool {
	name := "doramaw-" + id + "-instance"
	h, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(name))
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return false
	}
	if err != nil {
		// Не блокируем запуск из-за прав/неизвестной ошибки ОС.
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return true
	}
	mu.Lock()
	handle = h
	mu.Unlock()
	return true
}

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
)

// allowForeground передаёт запущенному экземпляру право выйти на передний план:
// его SetForegroundWindow иначе отклонит Windows.
func allowForeground() {
	const asfwAny = 0xFFFFFFFF
	_, _, _ = procAllowSetForegroundWindow.Call(asfwAny)
}

// Activate поднимает окно запущенного экземпляра: восстанавливает из минимума,
// выводит на передний план, затем дублирует запрос уведомлением Wails (его
// OnSecondInstanceLaunch вызовет Restore/Focus изнутри первого процесса).
func Activate(id string) {
	allowForeground()

	mainClass := w32.MustStringToUTF16Ptr("WailsWebviewWindow")
	mainTitle := w32.MustStringToUTF16Ptr("DoramaW")
	class := w32.MustStringToUTF16Ptr("wails-app-" + id + "-sic")
	title := w32.MustStringToUTF16Ptr("wails-app-" + id + "-siw")

	deadline := time.Now().Add(2 * time.Second)
	shown, notified := false, false
	for {
		if !shown {
			if hwnd := w32.FindWindowW(mainClass, mainTitle); hwnd != 0 {
				w32.ShowWindow(hwnd, w32.SW_RESTORE)
				w32.SetForegroundWindow(hwnd)
				shown = true
			}
		}
		if !notified {
			if hwnd := w32.FindWindowW(class, title); hwnd != 0 {
				w32.SendMessageToWindow(hwnd, `{"args":[],"workingDir":""}`)
				notified = true
			}
		}
		if (shown && notified) || time.Now().After(deadline) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
