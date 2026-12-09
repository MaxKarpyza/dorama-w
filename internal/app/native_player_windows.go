//go:build windows && (!android || server)

package app

import (
	"errors"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// Платформенная часть встроенного плеера: загрузка libvlc.dll и дочернее
// окно видео. Все операции с окном выполняются только в UI-потоке Wails.

// loadSharedLibrary загружает libvlc.dll. Зависимые libvlccore.dll и плагины
// ищутся в каталоге самой библиотеки.
func loadSharedLibrary(path string) (uintptr, error) {
	handle, err := windows.LoadLibraryEx(path, 0,
		windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS)
	if err != nil {
		// Старые системы без поддержки флагов поиска: каталог уже в PATH.
		handle, err = windows.LoadLibraryEx(path, 0, 0)
	}
	if err != nil {
		return 0, err
	}
	return uintptr(handle), nil
}

// createChildWindow создаёт окно вывода видео поверх WebView. Прозрачность
// для мыши нужна, чтобы клики по видео доходили до HTML-управления.
func createChildWindow(parent uintptr, r nativeRect) (uintptr, error) {
	if parent == 0 {
		return 0, errors.New("нет родительского окна")
	}
	hwnd := w32.CreateWindowEx(
		w32.WS_EX_TRANSPARENT|w32.WS_EX_NOACTIVATE,
		w32.MustStringToUTF16Ptr("STATIC"),
		nil,
		w32.WS_CHILD|w32.WS_VISIBLE|w32.SS_BLACKRECT,
		int(r.x), int(r.y), maxInt(int(r.w), 1), maxInt(int(r.h), 1),
		w32.HWND(parent), 0, 0, nil)
	if hwnd == 0 {
		return 0, errors.New("не удалось создать окно видео")
	}
	moveChildWindow(uintptr(hwnd), r)
	return uintptr(hwnd), nil
}

// moveChildWindow ставит окно видео на передний план и задаёт размер.
func moveChildWindow(hwnd uintptr, r nativeRect) {
	if hwnd == 0 {
		return
	}
	w32.SetWindowPos(w32.HWND(hwnd), w32.HWND_TOP,
		int(r.x), int(r.y), maxInt(int(r.w), 1), maxInt(int(r.h), 1),
		w32.SWP_NOACTIVATE|w32.SWP_SHOWWINDOW)
}

func destroyChildWindow(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	w32.DestroyWindow(w32.HWND(hwnd))
}

func hideChildWindow(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	w32.ShowWindow(w32.HWND(hwnd), w32.SW_HIDE)
}

// nativeWindowScale — масштаб DPI окна (1.0 при 96 dpi).
func nativeWindowScale(hwnd uintptr) float64 {
	if hwnd == 0 || !w32.HasGetDpiForWindowFunc() {
		return 1
	}
	dpi := w32.GetDpiForWindow(w32.HWND(hwnd))
	if dpi == 0 {
		return 1
	}
	return float64(dpi) / 96
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
