//go:build !android || server

package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/wailsapp/wails/v3/pkg/application"

	"doramaw/internal/logfile"
	"doramaw/internal/models"
)

// Встроенный плеер на десктопе: LibVLC рендерит видео в дочернее Win32-окно
// поверх WebView, а управление и оверлей рисует HTML. Внешний vlc.exe не
// запускается и отдельного окна плеера нет.

const (
	nativeTick      = 500 * time.Millisecond
	nativeSeekMaxMs = int64(24 * 60 * 60 * 1000)
	nativeVolumeMax = 100
	vlcStatePlaying = 3
	vlcStatePaused  = 4
	vlcStateEnded   = 6
)

// nativeItem — серия плейлиста, пришедшая из фронтенда.
type nativeItem struct {
	ID           int64  `json:"id"`
	Path         string `json:"path"`
	Title        string `json:"title"`
	TitleID      string `json:"titleId"`
	Season       int    `json:"season"`
	Episode      int    `json:"episode"`
	PositionMs   int64  `json:"positionMs"`
	SubtitlePath string `json:"subtitlePath"`

	durationMs int64 // длительность от плеера
	finished   bool  // серия досмотрена до конца
}

type nativePlaylist struct {
	Items      []nativeItem `json:"items"`
	StartIndex int          `json:"startIndex"`
}

// nativeRect — положение видео в физических пикселях окна.
type nativeRect struct {
	x, y, w, h float64
}

// nativeReturnItem — позиция серии для события player:return.
type nativeReturnItem struct {
	ID         int64  `json:"id"`
	TitleID    string `json:"titleId"`
	Season     int    `json:"season"`
	Episode    int    `json:"episode"`
	Path       string `json:"path"`
	PositionMs int64  `json:"positionMs"`
	DurationMs int64  `json:"durationMs"`
	Finished   bool   `json:"finished"`
}

type nativeReturn struct {
	Items        []nativeReturnItem `json:"items"`
	CurrentIndex int                `json:"currentIndex"`
}

// nativePlayer — одно открытие встроенного плеера: libvlc, окно видео,
// плейлист и сохранённые позиции серий.
type nativePlayer struct {
	lib *vlcLib

	instance uintptr
	player   uintptr
	media    uintptr
	hwnd     uintptr

	items []nativeItem
	index int

	rate          float64
	volume        int
	pendingSeekMs int64
	lastEnded     int // индекс, для которого конец серии уже обработан

	// VLC применяет громкость и скорость только после создания вывода,
	// поэтому значения доставляются тикером, когда плеер начал играть.
	volumeApplied bool
	rateApplied   bool
	ticks         int

	closed bool
	done   chan struct{}
}

// vlcLib — загруженная libvlc.dll: используемые функции.
type vlcLib struct {
	newInstance      func(argc int32, argv uintptr) uintptr
	release          func(instance uintptr)
	mediaNewPath     func(instance uintptr, path string) uintptr
	mediaAddOption   func(media uintptr, option string)
	mediaRelease     func(media uintptr)
	playerNew        func(media uintptr) uintptr
	playerRelease    func(player uintptr)
	playerSetHwnd    func(player, hwnd uintptr)
	play             func(player uintptr) int32
	setPause         func(player uintptr, pause int32)
	stop             func(player uintptr)
	setTime          func(player uintptr, ms int64)
	getTime          func(player uintptr) int64
	getLength        func(player uintptr) int64
	getState         func(player uintptr) int32
	isPlaying        func(player uintptr) int32
	setRate          func(player uintptr, rate float32) int32
	getRate          func(player uintptr) float32
	audioSetVolume   func(player uintptr, volume int32) int32
	audioGetVolume   func(player uintptr) int32
	getSpu           func(player uintptr) int32
	setSpu           func(player uintptr, spu int32) int32
	getAudioTrack    func(player uintptr) int32
	setAudioTrack    func(player uintptr, track int32) int32
	getSpuList       func(player uintptr) unsafe.Pointer
	getAudioList     func(player uintptr) unsafe.Pointer
	releaseTrackList func(desc unsafe.Pointer)
}

// vlcTrackDescription — libvlc_track_description_t.
type vlcTrackDescription struct {
	ID   int32
	Name *byte
	Next *vlcTrackDescription
}

// loadVLCLibrary загружает libvlc.dll и привязывает нужные функции.
func loadVLCLibrary(path string) (*vlcLib, error) {
	handle, err := loadSharedLibrary(path)
	if err != nil {
		return nil, err
	}
	lib := &vlcLib{}
	register := func(name string, fn any) {
		// Отсутствующий символ не должен ронять приложение: функция остаётся
		// nil, а обязательные проверяются ниже.
		defer func() { _ = recover() }()
		purego.RegisterLibFunc(fn, handle, name)
	}
	register("libvlc_new", &lib.newInstance)
	register("libvlc_release", &lib.release)
	register("libvlc_media_new_path", &lib.mediaNewPath)
	register("libvlc_media_add_option", &lib.mediaAddOption)
	register("libvlc_media_release", &lib.mediaRelease)
	register("libvlc_media_player_new_from_media", &lib.playerNew)
	register("libvlc_media_player_release", &lib.playerRelease)
	register("libvlc_media_player_set_hwnd", &lib.playerSetHwnd)
	register("libvlc_media_player_play", &lib.play)
	register("libvlc_media_player_set_pause", &lib.setPause)
	register("libvlc_media_player_stop", &lib.stop)
	register("libvlc_media_player_set_time", &lib.setTime)
	register("libvlc_media_player_get_time", &lib.getTime)
	register("libvlc_media_player_get_length", &lib.getLength)
	register("libvlc_media_player_get_state", &lib.getState)
	register("libvlc_media_player_is_playing", &lib.isPlaying)
	register("libvlc_media_player_set_rate", &lib.setRate)
	register("libvlc_media_player_get_rate", &lib.getRate)
	register("libvlc_audio_set_volume", &lib.audioSetVolume)
	register("libvlc_audio_get_volume", &lib.audioGetVolume)
	register("libvlc_video_get_spu", &lib.getSpu)
	register("libvlc_video_set_spu", &lib.setSpu)
	register("libvlc_audio_get_track", &lib.getAudioTrack)
	register("libvlc_audio_set_track", &lib.setAudioTrack)
	register("libvlc_video_get_spu_description", &lib.getSpuList)
	register("libvlc_audio_get_track_description", &lib.getAudioList)
	register("libvlc_track_description_list_release", &lib.releaseTrackList)

	if lib.newInstance == nil || lib.release == nil || lib.mediaNewPath == nil ||
		lib.mediaRelease == nil || lib.playerNew == nil || lib.playerRelease == nil ||
		lib.play == nil || lib.stop == nil || lib.getState == nil ||
		lib.getTime == nil || lib.getLength == nil ||
		lib.setPause == nil || lib.setTime == nil || lib.isPlaying == nil ||
		lib.setRate == nil || lib.getRate == nil ||
		lib.audioSetVolume == nil || lib.audioGetVolume == nil ||
		lib.getSpu == nil || lib.setSpu == nil ||
		lib.getAudioTrack == nil || lib.setAudioTrack == nil ||
		lib.getSpuList == nil || lib.getAudioList == nil || lib.releaseTrackList == nil {
		return nil, errors.New("в libvlc нет нужных функций — нужен VLC 3.x")
	}
	return lib, nil
}

// createInstance создаёт экземпляр libvlc. --audio-time-stretch сохраняет
// высоту звука при смене скорости.
func (l *vlcLib) createInstance() uintptr {
	args := []string{"--audio-time-stretch", "--no-video-title-show"}
	argv := make([]uintptr, len(args))
	keep := make([]*byte, 0, len(args))
	for i, a := range args {
		p, err := syscall.BytePtrFromString(a)
		if err != nil {
			return 0
		}
		keep = append(keep, p)
		argv[i] = uintptr(unsafe.Pointer(p))
	}
	instance := l.newInstance(int32(len(args)), uintptr(unsafe.Pointer(&argv[0])))
	runtime.KeepAlive(keep)
	return instance
}

var (
	vlcEnvMu  sync.Mutex
	vlcEnvDir string
)

// prepareVLCPath добавляет каталог VLC в PATH: libvlccore.dll и плагины
// ищутся рядом с libvlc.dll. Повторный вызов того же каталога ничего не делает.
func prepareVLCPath(dir string) {
	vlcEnvMu.Lock()
	defer vlcEnvMu.Unlock()
	if vlcEnvDir == dir {
		return
	}
	path := os.Getenv("PATH")
	if path == "" {
		path = dir
	} else {
		path = dir + string(os.PathListSeparator) + path
	}
	_ = os.Setenv("PATH", path)
	_ = os.Setenv("VLC_PLUGIN_PATH", filepath.Join(dir, "plugins"))
	vlcEnvDir = dir
}

// findVLCDir ищет каталог с libvlc.dll: переменная DORAMAW_VLC, папка vlc
// рядом с exe, установленный VLC и PATH.
func findVLCDir() (string, error) {
	var candidates []string
	if dir := os.Getenv("DORAMAW_VLC"); dir != "" {
		candidates = append(candidates, dir)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "vlc"))
	}
	if dir := os.Getenv("ProgramFiles"); dir != "" {
		candidates = append(candidates, filepath.Join(dir, "VideoLAN", "VLC"))
	}
	if dir := os.Getenv("ProgramFiles(x86)"); dir != "" {
		candidates = append(candidates, filepath.Join(dir, "VideoLAN", "VLC"))
	}
	for _, c := range candidates {
		if dir, ok := vlcDirFrom(c); ok {
			return dir, nil
		}
	}
	if exe, err := exec.LookPath("vlc"); err == nil {
		if dir, ok := vlcDirFrom(exe); ok {
			return dir, nil
		}
	}
	return "", errors.New("libvlc.dll не найден: положите VLC в bin/vlc или задайте DORAMAW_VLC")
}

// vlcDirFrom принимает каталог VLC, vlc.exe или libvlc.dll.
func vlcDirFrom(path string) (string, bool) {
	path = strings.Trim(strings.TrimSpace(path), `"`)
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		path = filepath.Dir(path)
	}
	if _, err := os.Stat(filepath.Join(path, "libvlc.dll")); err != nil {
		return "", false
	}
	return path, true
}

// parsePlaylist разбирает плейлист и проверяет файлы до открытия окна.
func parsePlaylist(playlistJSON string) (nativePlaylist, error) {
	var list nativePlaylist
	if err := json.Unmarshal([]byte(playlistJSON), &list); err != nil {
		return nativePlaylist{}, fmt.Errorf("плейлист: %w", err)
	}
	if len(list.Items) == 0 {
		return nativePlaylist{}, errors.New("пустой плейлист")
	}
	if list.StartIndex < 0 || list.StartIndex >= len(list.Items) {
		return nativePlaylist{}, errors.New("неверный стартовый индекс плейлиста")
	}
	for i := range list.Items {
		item := &list.Items[i]
		info, err := os.Stat(item.Path)
		if err != nil || info.IsDir() {
			return nativePlaylist{}, fmt.Errorf("файл не найден: %s", item.Path)
		}
		if item.PositionMs < 0 {
			item.PositionMs = 0
		}
		// Субтитры — необязательная часть: битый путь просто не подключаем.
		if item.SubtitlePath != "" {
			if info, err := os.Stat(item.SubtitlePath); err != nil || info.IsDir() {
				item.SubtitlePath = ""
			}
		}
	}
	return list, nil
}

// parentHWND возвращает HWND главного окна приложения.
func (p *PlayerService) parentHWND() uintptr {
	if p.app.MainWindow == nil {
		return 0
	}
	return uintptr(p.app.MainWindow.NativeWindow())
}

// scaledRect переводит CSS-пиксели в физические по DPI главного окна.
func scaledRect(parent uintptr, r nativeRect) nativeRect {
	scale := nativeWindowScale(parent)
	if scale <= 0 {
		scale = 1
	}
	return nativeRect{x: r.x * scale, y: r.y * scale, w: r.w * scale, h: r.h * scale}
}

func (p *PlayerService) openNative(playlistJSON string) error {
	list, err := parsePlaylist(playlistJSON)
	if err != nil {
		return err
	}
	p.nativeMu.Lock()
	defer p.nativeMu.Unlock()
	// Повторное открытие: старый плеер закрывается молча.
	if p.native != nil {
		p.shutdownLocked(p.native, false)
	}
	n, err := p.startLocked(list)
	if err != nil {
		return err
	}
	p.native = n
	p.nativeBusy = true
	p.startTicker(n)
	return nil
}

// startLocked поднимает libvlc, дочернее окно и первую серию.
func (p *PlayerService) startLocked(list nativePlaylist) (*nativePlayer, error) {
	parent := p.parentHWND()
	if parent == 0 {
		return nil, errors.New("окно приложения ещё не готово")
	}
	dir, err := findVLCDir()
	if err != nil {
		return nil, err
	}
	prepareVLCPath(dir)
	lib, err := loadVLCLibrary(filepath.Join(dir, "libvlc.dll"))
	if err != nil {
		return nil, fmt.Errorf("libvlc: %w", err)
	}

	n := &nativePlayer{
		lib:       lib,
		items:     list.Items,
		index:     list.StartIndex,
		rate:      1,
		volume:    nativeVolumeMax,
		lastEnded: -1,
		done:      make(chan struct{}),
	}

	// Окно создаётся в UI-потоке Wails, иначе оно принадлежит чужому потоку.
	rect := scaledRect(parent, nativeRect{w: 16, h: 9})
	var hwnd uintptr
	var winErr error
	application.InvokeSync(func() {
		hwnd, winErr = createChildWindow(parent, rect)
	})
	if winErr != nil || hwnd == 0 {
		p.shutdownLocked(n, false)
		if winErr == nil {
			winErr = errors.New("не удалось создать окно видео")
		}
		return nil, winErr
	}
	n.hwnd = hwnd

	n.instance = lib.createInstance()
	if n.instance == 0 {
		p.shutdownLocked(n, false)
		return nil, errors.New("libvlc: не удалось создать экземпляр")
	}
	if err := p.playIndexLocked(n, n.index, n.items[n.index].PositionMs); err != nil {
		p.shutdownLocked(n, false)
		return nil, err
	}
	return n, nil
}

// playIndexLocked открывает серию по индексу с позиции startMs.
func (p *PlayerService) playIndexLocked(n *nativePlayer, index int, startMs int64) error {
	if index < 0 || index >= len(n.items) {
		return errors.New("серия не найдена")
	}
	if n.player != 0 {
		p.savePositionLocked(n, n.index)
		p.persistLocked(n, n.index)
		n.lib.stop(n.player)
		n.lib.playerRelease(n.player)
		n.player = 0
	}
	if n.media != 0 {
		n.lib.mediaRelease(n.media)
		n.media = 0
	}

	item := &n.items[index]
	media := n.lib.mediaNewPath(n.instance, item.Path)
	if media == 0 {
		return fmt.Errorf("libvlc не открыл файл: %s", item.Path)
	}
	if item.SubtitlePath != "" {
		n.lib.mediaAddOption(media, ":sub-file="+item.SubtitlePath)
	}
	player := n.lib.playerNew(media)
	if player == 0 {
		n.lib.mediaRelease(media)
		return fmt.Errorf("libvlc не создал плеер: %s", item.Path)
	}

	n.lib.playerSetHwnd(player, n.hwnd)
	n.lib.play(player)
	n.player = player
	n.media = media
	n.index = index
	n.lastEnded = -1
	if startMs > nativeSeekMaxMs {
		startMs = nativeSeekMaxMs
	}
	if startMs < 0 {
		startMs = 0
	}
	n.pendingSeekMs = startMs
	n.volumeApplied = false
	n.rateApplied = false
	return nil
}

// startTicker опрашивает плеер: доигрывает отложенную перемотку и переключает
// серию по окончании. Проверки состояния идут под nativeMu, как и команды.
func (p *PlayerService) startTicker(n *nativePlayer) {
	go func() {
		ticker := time.NewTicker(nativeTick)
		defer ticker.Stop()
		for {
			select {
			case <-n.done:
				return
			case <-ticker.C:
			}
			p.nativeMu.Lock()
			if p.native == n {
				p.tickLocked(n)
			}
			p.nativeMu.Unlock()
		}
	}()
}

func (p *PlayerService) tickLocked(n *nativePlayer) {
	if n.closed || n.player == 0 {
		return
	}
	p.applyPendingSeekLocked(n)
	state := n.lib.getState(n.player)
	if state == vlcStatePlaying || state == vlcStatePaused {
		if !n.volumeApplied {
			n.lib.audioSetVolume(n.player, int32(n.volume))
			n.volumeApplied = true
		}
		if !n.rateApplied {
			n.lib.setRate(n.player, float32(n.rate))
			n.rateApplied = true
		}
	}
	// Раз в 5 секунд сохраняем позицию: при аварийном выходе теряется не больше.
	n.ticks++
	if state == vlcStatePlaying && n.ticks%10 == 0 {
		p.savePositionLocked(n, n.index)
		p.persistLocked(n, n.index)
	}
	if state != vlcStateEnded || n.index == n.lastEnded {
		return
	}
	// Конец серии: фиксируем позицию и переходим к следующей.
	item := &n.items[n.index]
	if length := n.lib.getLength(n.player); length > 0 {
		item.durationMs = length
		item.PositionMs = length
	}
	item.finished = true
	p.persistLocked(n, n.index)
	n.lastEnded = n.index
	if n.index+1 < len(n.items) {
		if err := p.playIndexLocked(n, n.index+1, n.items[n.index+1].PositionMs); err != nil {
			logfile.Errorf("player: следующая серия: %v", err)
		}
	}
}

// applyPendingSeekLocked перематывает на сохранённую позицию, как только
// плеер реально начал играть: до этого set_time VLC игнорирует.
func (p *PlayerService) applyPendingSeekLocked(n *nativePlayer) {
	if n.player == 0 || n.pendingSeekMs <= 0 {
		return
	}
	switch n.lib.getState(n.player) {
	case vlcStatePlaying, vlcStatePaused:
	default:
		return
	}
	n.lib.setTime(n.player, n.pendingSeekMs)
	n.pendingSeekMs = 0
}

func (p *PlayerService) nativeState() (models.NativePlayerState, error) {
	p.nativeMu.Lock()
	defer p.nativeMu.Unlock()
	state := models.NativePlayerState{
		Subtitles: []models.NativeTrack{},
		Audios:    []models.NativeTrack{},
	}
	n := p.native
	if n == nil || n.player == 0 {
		return state, nil
	}
	p.applyPendingSeekLocked(n)

	item := n.items[n.index]
	state.Open = true
	state.Index = n.index
	state.Title = nativeItemTitle(item)
	state.PositionMs = maxInt64(0, n.lib.getTime(n.player))
	length := n.lib.getLength(n.player)
	if length <= 0 {
		length = item.durationMs
	}
	state.DurationMs = maxInt64(0, length)
	s := n.lib.getState(n.player)
	state.Paused = s == vlcStatePaused
	state.Ended = s == vlcStateEnded
	state.Rate = n.rate
	state.Volume = n.volume
	state.Subtitles, state.Audios = p.tracksLocked(n)
	state.Subtitle = trackName(state.Subtitles, int(n.lib.getSpu(n.player)))
	state.Audio = trackName(state.Audios, int(n.lib.getAudioTrack(n.player)))
	return state, nil
}

// tracksLocked читает описания дорожек; служебные записи (id < 0) отбрасываются.
func (p *PlayerService) tracksLocked(n *nativePlayer) ([]models.NativeTrack, []models.NativeTrack) {
	subtitles := readTracks(n, n.lib.getSpuList)
	audios := readTracks(n, n.lib.getAudioList)
	return subtitles, audios
}

func readTracks(n *nativePlayer, get func(player uintptr) unsafe.Pointer) []models.NativeTrack {
	tracks := make([]models.NativeTrack, 0)
	if get == nil || n.player == 0 || n.lib == nil || n.lib.releaseTrackList == nil {
		return tracks
	}
	desc := get(n.player)
	if desc == nil {
		return tracks
	}
	defer n.lib.releaseTrackList(desc)
	for d := (*vlcTrackDescription)(desc); d != nil; d = d.Next {
		if d.ID < 0 {
			continue
		}
		tracks = append(tracks, models.NativeTrack{ID: int(d.ID), Name: trackNameFromPtr(d.Name)})
	}
	return tracks
}

func (p *PlayerService) nativeCommand(action string, value float64) error {
	p.nativeMu.Lock()
	defer p.nativeMu.Unlock()
	n := p.native
	if n == nil || n.player == 0 {
		return errors.New("плеер не открыт")
	}
	switch action {
	case "toggle":
		if n.lib.isPlaying(n.player) != 0 {
			n.lib.setPause(n.player, 1)
		} else if n.lib.getState(n.player) == vlcStatePaused {
			n.lib.setPause(n.player, 0)
		} else {
			n.lib.play(n.player)
		}
	case "play":
		if n.lib.getState(n.player) == vlcStatePaused {
			n.lib.setPause(n.player, 0)
		} else if n.lib.isPlaying(n.player) == 0 {
			n.lib.play(n.player)
		}
	case "pause":
		n.lib.setPause(n.player, 1)
	case "seek":
		ms := int64(value * 1000)
		if ms < 0 {
			ms = 0
		}
		if ms > nativeSeekMaxMs {
			ms = nativeSeekMaxMs
		}
		n.pendingSeekMs = 0
		n.lib.setTime(n.player, ms)
	case "next":
		if n.index+1 < len(n.items) {
			return p.playIndexLocked(n, n.index+1, n.items[n.index+1].PositionMs)
		}
	case "prev":
		if n.index > 0 {
			return p.playIndexLocked(n, n.index-1, n.items[n.index-1].PositionMs)
		}
	case "rate":
		if value > 0 && value <= 4 {
			n.rate = value
			n.rateApplied = p.audioReadyLocked(n)
			n.lib.setRate(n.player, float32(value))
		}
	case "volume":
		volume := int(value)
		if volume < 0 {
			volume = 0
		}
		if volume > nativeVolumeMax {
			volume = nativeVolumeMax
		}
		n.volume = volume
		n.volumeApplied = p.audioReadyLocked(n)
		n.lib.audioSetVolume(n.player, int32(volume))
	case "subtitle_next":
		p.cycleSubtitleLocked(n)
	case "subtitle_off":
		n.lib.setSpu(n.player, -1)
	case "audio_next":
		p.cycleAudioLocked(n)
	default:
		return fmt.Errorf("неизвестная команда плеера: %s", action)
	}
	return nil
}

// audioReadyLocked сообщает, создан ли уже вывод: до старта воспроизведения
// VLC игнорирует громкость и скорость, и тикер применит их повторно.
func (p *PlayerService) audioReadyLocked(n *nativePlayer) bool {
	state := n.lib.getState(n.player)
	return state == vlcStatePlaying || state == vlcStatePaused
}

// cycleSubtitleLocked переключает субтитры по кругу: дорожки, затем «выкл».
func (p *PlayerService) cycleSubtitleLocked(n *nativePlayer) {
	ids := []int32{-1}
	if n.lib.getSpuList != nil && n.lib.releaseTrackList != nil {
		if desc := n.lib.getSpuList(n.player); desc != nil {
			for d := (*vlcTrackDescription)(desc); d != nil; d = d.Next {
				if d.ID >= 0 {
					ids = append(ids, d.ID)
				}
			}
			n.lib.releaseTrackList(desc)
		}
	}
	if len(ids) <= 1 {
		return
	}
	n.lib.setSpu(n.player, nextTrackID(ids, n.lib.getSpu(n.player)))
}

// cycleAudioLocked переключает аудиодорожки по кругу.
func (p *PlayerService) cycleAudioLocked(n *nativePlayer) {
	ids := make([]int32, 0)
	if n.lib.getAudioList != nil && n.lib.releaseTrackList != nil {
		if desc := n.lib.getAudioList(n.player); desc != nil {
			for d := (*vlcTrackDescription)(desc); d != nil; d = d.Next {
				if d.ID >= 0 {
					ids = append(ids, d.ID)
				}
			}
			n.lib.releaseTrackList(desc)
		}
	}
	if len(ids) == 0 {
		return
	}
	n.lib.setAudioTrack(n.player, nextTrackID(ids, n.lib.getAudioTrack(n.player)))
}

// nextTrackID берёт следующую дорожку по кругу.
func nextTrackID(ids []int32, current int32) int32 {
	for i, id := range ids {
		if id == current {
			return ids[(i+1)%len(ids)]
		}
	}
	return ids[0]
}

func (p *PlayerService) setNativeRect(x, y, w, h float64) error {
	p.nativeMu.Lock()
	defer p.nativeMu.Unlock()
	n := p.native
	if n == nil || n.hwnd == 0 {
		return errors.New("плеер не открыт")
	}
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	rect := scaledRect(p.parentHWND(), nativeRect{x: x, y: y, w: w, h: h})
	hwnd := n.hwnd
	application.InvokeSync(func() {
		// Нулевой размер — фронтенд скрыл видео (например, свернул оверлей).
		if rect.w < 1 || rect.h < 1 {
			hideChildWindow(hwnd)
			return
		}
		moveChildWindow(hwnd, rect)
	})
	return nil
}

func (p *PlayerService) setNativeFullscreen(on bool) error {
	if p.app.MainWindow == nil {
		return errors.New("окно приложения ещё не готово")
	}
	if on {
		p.app.MainWindow.Fullscreen()
	} else {
		p.app.MainWindow.UnFullscreen()
	}
	return nil
}

func (p *PlayerService) closeNative() error {
	p.nativeMu.Lock()
	defer p.nativeMu.Unlock()
	n := p.native
	if n == nil {
		return nil
	}
	p.shutdownLocked(n, true)
	return nil
}

// shutdownLocked останавливает плеер, уничтожает окно видео и освобождает
// libvlc. При emit=true отдаёт фронтенду позиции серий и library:changed.
func (p *PlayerService) shutdownLocked(n *nativePlayer, emit bool) {
	if n.closed {
		return
	}
	n.closed = true
	if n.done != nil {
		close(n.done)
	}
	if n.player != 0 {
		p.savePositionLocked(n, n.index)
		n.lib.stop(n.player)
		n.lib.playerRelease(n.player)
		n.player = 0
	}
	if n.media != 0 {
		n.lib.mediaRelease(n.media)
		n.media = 0
	}
	if n.instance != 0 {
		n.lib.release(n.instance)
		n.instance = 0
	}
	if n.hwnd != 0 {
		hwnd := n.hwnd
		n.hwnd = 0
		application.InvokeSync(func() {
			destroyChildWindow(hwnd)
		})
	}
	p.persistAllLocked(n)
	if p.native == n {
		p.native = nil
	}
	p.nativeBusy = false
	if emit {
		p.emitReturn(n)
	}
}

// savePositionLocked запоминает время текущей серии.
func (p *PlayerService) savePositionLocked(n *nativePlayer, index int) {
	if n.player == 0 || index < 0 || index >= len(n.items) {
		return
	}
	item := &n.items[index]
	if time := n.lib.getTime(n.player); time > 0 {
		item.PositionMs = time
	}
	if length := n.lib.getLength(n.player); length > 0 {
		item.durationMs = length
	}
}

// persistLocked сохраняет позицию одной серии в базу.
func (p *PlayerService) persistLocked(n *nativePlayer, index int) {
	if index < 0 || index >= len(n.items) {
		return
	}
	item := n.items[index]
	if item.TitleID == "" || item.PositionMs <= 0 {
		return
	}
	if err := p.app.Store.SetPosition(item.TitleID, item.Season, item.Episode, item.PositionMs, item.durationMs); err != nil {
		logfile.Errorf("player: позиция %s S%dE%d: %v", item.TitleID, item.Season, item.Episode, err)
	}
}

// persistAllLocked сохраняет позиции всех просмотренных серий плейлиста.
func (p *PlayerService) persistAllLocked(n *nativePlayer) {
	for i := range n.items {
		p.persistLocked(n, i)
	}
}

// emitReturn отдаёт фронтенду позиции (как Android) и просит обновить библиотеку.
func (p *PlayerService) emitReturn(n *nativePlayer) {
	items := make([]nativeReturnItem, 0, len(n.items))
	changed := make([]string, 0, len(n.items))
	seen := map[string]bool{}
	for _, item := range n.items {
		items = append(items, nativeReturnItem{
			ID:         item.ID,
			TitleID:    item.TitleID,
			Season:     item.Season,
			Episode:    item.Episode,
			Path:       item.Path,
			PositionMs: item.PositionMs,
			DurationMs: item.durationMs,
			Finished:   item.finished,
		})
		if item.TitleID != "" && !seen[item.TitleID] {
			seen[item.TitleID] = true
			changed = append(changed, item.TitleID)
		}
	}
	p.app.emit("player:return", nativeReturn{Items: items, CurrentIndex: n.index})
	for _, id := range changed {
		p.app.emit("library:changed", models.LibraryChanged{TitleID: id})
	}
}

// nativeItemTitle — подпись серии в оверлее.
func nativeItemTitle(item nativeItem) string {
	title := item.Title
	if title == "" {
		title = filepath.Base(item.Path)
	}
	if item.Season > 0 || item.Episode > 0 {
		title = fmt.Sprintf("%s · S%dE%d", title, item.Season, item.Episode)
	}
	return title
}

// trackName ищет имя дорожки по id в готовом списке.
func trackName(tracks []models.NativeTrack, id int) string {
	for _, t := range tracks {
		if t.ID == id {
			return t.Name
		}
	}
	return ""
}

// trackNameFromPtr читает UTF-8 имя дорожки из C-строки.
func trackNameFromPtr(p *byte) string {
	if p == nil {
		return ""
	}
	var b []byte
	for ptr := unsafe.Pointer(p); ; ptr = unsafe.Add(ptr, 1) {
		ch := *(*byte)(ptr)
		if ch == 0 {
			break
		}
		b = append(b, ch)
	}
	return string(b)
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
