//go:build !android

package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	loadWait       = 2500 * time.Millisecond
	antibotWait    = 2600 * time.Millisecond
	submitWait     = 4 * time.Second
	playerWait     = 6 * time.Second
	nudgeWait      = 1500 * time.Millisecond
	selectWait     = 1500 * time.Millisecond
	playInterval   = 2 * time.Second
	playDuration   = 30 * time.Second
	streamDuration = 45 * time.Second
	debugWait      = 10 * time.Second
)

// New создаёт браузерный резолвер. dataDir — папка данных приложения; профиль
// браузера лежит в <dataDir>/cache/browser. browserPath — геттер пути к браузеру
// из настроек; nil или пустое значение означает автопоиск.
func New(dataDir string, browserPath func() string) *Resolver {
	return &Resolver{
		dataDir:     dataDir,
		browserPath: browserPath,
		cache:       make(map[string]cacheEntry),
	}
}

// StreamURL открывает страницу сериала в headless-браузере, проходит проверку
// посетителя, выбирает серию в плеере и возвращает URL master.m3u8 не с сайта
// serialy-novinki.vip.
func (r *Resolver) StreamURL(ctx context.Context, pageURL string, season, episode int) (string, error) {
	if season <= 0 || episode <= 0 {
		return "", ErrNoEpisode
	}

	ctx, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()

	r.mu.Lock()
	defer r.mu.Unlock()

	key := cacheKey(pageURL, season, episode)
	if link, ok := r.cacheGet(key); ok {
		return link, nil
	}

	link, err := r.resolve(ctx, pageURL, season, episode)
	if err != nil {
		return "", err
	}
	r.cachePut(key, link)
	return link, nil
}

func (r *Resolver) resolve(ctx context.Context, pageURL string, season, episode int) (string, error) {
	browserPath, err := r.findBrowser()
	if err != nil {
		return "", err
	}

	cmd, wsURL, err := launchBrowser(ctx, browserPath, r.dataDir)
	if err != nil {
		return "", err
	}
	defer stopBrowser(cmd)

	client, err := newCDP(wsURL)
	if err != nil {
		return "", err
	}
	defer client.close()

	return r.drive(ctx, client, pageURL, season, episode)
}

func (r *Resolver) findBrowser() (string, error) {
	if r.browserPath != nil {
		if p := strings.TrimSpace(r.browserPath()); p != "" {
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
		}
	}

	if path := strings.TrimSpace(os.Getenv("DORAMAW_BROWSER")); path != "" {
		if _, err := os.Stat(path); err != nil {
			return "", fmt.Errorf("браузер: DORAMAW_BROWSER: %w", err)
		}
		return path, nil
	}

	if runtime.GOOS == "windows" {
		var candidates []string
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
			if dir := os.Getenv(env); dir != "" {
				candidates = append(candidates, filepath.Join(dir, "Microsoft", "Edge", "Application", "msedge.exe"))
			}
		}
		if dir := os.Getenv("ProgramFiles"); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "Google", "Chrome", "Application", "chrome.exe"))
		}
		if dir := os.Getenv("ProgramFiles(x86)"); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "Google", "Chrome", "Application", "chrome.exe"))
		}
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "Google", "Chrome", "Application", "chrome.exe"))
		}
		for _, path := range candidates {
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return path, nil
			}
		}
	}

	for _, name := range []string{"msedge", "chrome", "google-chrome", "chromium", "chromium-browser"} {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", errors.New("браузер: не найден Chrome или Edge")
}

func launchBrowser(ctx context.Context, browserPath, dataDir string) (*exec.Cmd, string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", fmt.Errorf("браузер: свободный порт: %w", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()

	profile := filepath.Join(dataDir, "cache", "browser")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		return nil, "", fmt.Errorf("браузер: профиль: %w", err)
	}

	args := []string{
		"--headless=new",
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"--user-data-dir=" + profile,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-gpu",
		"--mute-audio",
		"--autoplay-policy=no-user-gesture-required",
		"--disable-background-networking",
		"about:blank",
	}
	cmd := exec.CommandContext(ctx, browserPath, args...)
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return nil, "", fmt.Errorf("браузер: запуск: %w", err)
	}

	wsURL, err := debuggerURL(ctx, port)
	if err != nil {
		stopBrowser(cmd)
		return nil, "", err
	}
	return cmd, wsURL, nil
}

type debugTarget struct {
	Type              string `json:"type"`
	WebSocketDebugURL string `json:"webSocketDebuggerUrl"`
}

func debuggerURL(ctx context.Context, port int) (string, error) {
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/json/list", port)
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(debugWait)

	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return "", fmt.Errorf("браузер: CDP: %w", err)
		}
		resp, err := client.Do(req)
		if err == nil {
			var targets []debugTarget
			decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&targets)
			_ = resp.Body.Close()
			if decodeErr == nil {
				for _, target := range targets {
					if target.Type == "page" && target.WebSocketDebugURL != "" {
						return target.WebSocketDebugURL, nil
					}
				}
			}
		}
		if time.Now().After(deadline) {
			return "", errors.New("браузер: CDP не запустился")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func stopBrowser(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()
}

type attachedTarget struct {
	targetID string
	kind     string
	url      string
}

type sessionSet struct {
	mu      sync.Mutex
	targets map[string]attachedTarget
}

func newSessionSet() *sessionSet {
	return &sessionSet{targets: make(map[string]attachedTarget)}
}

func (s *sessionSet) add(id, targetID, kind, targetURL string) {
	s.mu.Lock()
	s.targets[id] = attachedTarget{targetID: targetID, kind: kind, url: targetURL}
	s.mu.Unlock()
}

// setURL обновляет адрес цели по Target.targetInfoChanged.
func (s *sessionSet) setURL(targetID, targetURL string) {
	if targetID == "" || targetURL == "" {
		return
	}
	s.mu.Lock()
	for id, target := range s.targets {
		if target.targetID == targetID {
			target.url = targetURL
			s.targets[id] = target
		}
	}
	s.mu.Unlock()
}

func (s *sessionSet) list() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.targets))
	for id := range s.targets {
		out = append(out, id)
	}
	return out
}

// player возвращает attached-сессию плеера (iframe зеркала) и её URL. Сначала
// ищутся известные зеркала, затем любой iframe с чужим хостом.
func (s *sessionSet) player(pageURL string) (string, string) {
	pageHost := hostOf(pageURL)

	s.mu.Lock()
	defer s.mu.Unlock()

	fallbackID, fallbackURL := "", ""
	for id, target := range s.targets {
		host := hostOf(target.url)
		if host == "" || host == pageHost {
			continue
		}
		if isPlayerHost(host) {
			return id, target.url
		}
		if target.kind == "iframe" && fallbackID == "" {
			fallbackID, fallbackURL = id, target.url
		}
	}
	return fallbackID, fallbackURL
}

// playerHosts — зеркала плеера Alloha, которые встречались в iframe.
var playerHosts = []string{"stravers.live", "stloadi.live", "alloha"}

func isPlayerHost(host string) bool {
	for _, mirror := range playerHosts {
		if host == mirror || strings.HasSuffix(host, "."+mirror) {
			return true
		}
	}
	return false
}

func hostOf(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Hostname())
}

func (r *Resolver) drive(ctx context.Context, client *cdpClient, pageURL string, season, episode int) (string, error) {
	if err := client.call(ctx, "Page.enable", nil, "", nil); err != nil {
		return "", err
	}
	if err := client.call(ctx, "Network.enable", nil, "", nil); err != nil {
		return "", err
	}
	if err := client.call(ctx, "Runtime.enable", nil, "", nil); err != nil {
		return "", err
	}
	if err := client.call(ctx, "Target.setAutoAttach", map[string]any{
		"autoAttach":             true,
		"waitForDebuggerOnStart": false,
		"flatten":                true,
	}, "", nil); err != nil {
		return "", err
	}

	sessions := newSessionSet()
	resultCh := make(chan string, 1)
	videoCh := make(chan string, 1)
	loadCh := make(chan struct{})
	var loadOnce sync.Once
	// armed включается после выбора серии: до этого плеер уже мог запросить
	// поток первой серии, и такие запросы игнорируются.
	var armed atomic.Bool

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case event := <-client.events:
				switch event.Method {
				case "Page.loadEventFired":
					loadOnce.Do(func() { close(loadCh) })
				case "Target.attachedToTarget":
					var params struct {
						SessionID  string `json:"sessionId"`
						TargetInfo struct {
							TargetID string `json:"targetId"`
							Type     string `json:"type"`
							URL      string `json:"url"`
						} `json:"targetInfo"`
					}
					if json.Unmarshal(event.Params, &params) != nil || params.SessionID == "" {
						continue
					}
					sessions.add(params.SessionID, params.TargetInfo.TargetID, params.TargetInfo.Type, params.TargetInfo.URL)
					_ = client.call(ctx, "Network.enable", nil, params.SessionID, nil)
					_ = client.call(ctx, "Runtime.enable", nil, params.SessionID, nil)
				case "Target.targetInfoChanged":
					var params struct {
						TargetInfo struct {
							TargetID string `json:"targetId"`
							URL      string `json:"url"`
						} `json:"targetInfo"`
					}
					if json.Unmarshal(event.Params, &params) != nil {
						continue
					}
					sessions.setURL(params.TargetInfo.TargetID, params.TargetInfo.URL)
				case "Network.requestWillBeSent":
					if !armed.Load() {
						continue
					}
					var params struct {
						Request struct {
							URL string `json:"url"`
						} `json:"request"`
					}
					if json.Unmarshal(event.Params, &params) != nil {
						continue
					}
					switch streamKind(params.Request.URL) {
					case "hls":
						select {
						case resultCh <- params.Request.URL:
						default:
						}
					case "mp4":
						select {
						case videoCh <- params.Request.URL:
						default:
						}
					}
				}
			}
		}
	}()

	if err := client.call(ctx, "Page.navigate", map[string]any{"url": pageURL}, "", nil); err != nil {
		return "", err
	}
	select {
	case <-loadCh:
	case <-time.After(loadWait):
	case <-ctx.Done():
		return "", timeoutError(ctx)
	}

	if err := client.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    `(() => { const c=document.getElementById('hg-human'); if(!c) return 'none'; c.checked=true; c.dispatchEvent(new Event('change')); return 'checked'; })()`,
		"returnByValue": true,
	}, "", nil); err != nil {
		return "", err
	}
	if err := sleep(ctx, antibotWait); err != nil {
		return "", timeoutError(ctx)
	}

	if err := client.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    `(() => { const b=document.getElementById('hg-submit'); if(!b) return 'none'; b.disabled=false; b.click(); return 'clicked'; })()`,
		"returnByValue": true,
	}, "", nil); err != nil {
		return "", err
	}
	if err := sleep(ctx, submitWait); err != nil {
		return "", timeoutError(ctx)
	}

	if err := client.call(ctx, "Runtime.evaluate", map[string]any{
		"expression": `(() => {
  const tabs=[...document.querySelectorAll('.tabs-block__select span')];
  if(tabs[0]) tabs[0].click();
  const fs=[...document.querySelectorAll('iframe[data-src]')];
  fs.forEach(f=>{ if(!f.src) f.src=f.dataset.src; });
  return 'forced '+fs.length;
})()`,
		"returnByValue": true,
	}, "", nil); err != nil {
		return "", err
	}

	playTicker := time.NewTicker(playInterval)
	defer playTicker.Stop()
	playDeadline := time.Now().Add(playDuration)

	// Даём плееру в iframe зеркала загрузиться и всё это время подталкиваем play.
	playerDeadline := time.Now().Add(playerWait)
	playerSession := ""
	for time.Now().Before(playerDeadline) {
		if id, _ := sessions.player(pageURL); id != "" {
			playerSession = id
		}
		for _, sessionID := range sessions.list() {
			pressPlay(ctx, client, sessionID)
		}
		if err := sleep(ctx, 500*time.Millisecond); err != nil {
			return "", timeoutError(ctx)
		}
	}
	if playerSession == "" {
		// Плеер мог не выделиться отдельной attached-целью — пробуем саму страницу.
		playerSession, _ = sessions.player(pageURL)
	}

	// Нажимаем соседнюю серию, чтобы плеер перезагрузил поток: клик по уже
	// выбранной серии не вызывает нового запроса.
	nudge := episode - 1
	if nudge < 1 {
		nudge = episode + 1
	}
	_ = client.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    selectScript(season, nudge),
		"returnByValue": true,
	}, playerSession, nil)
	if err := sleep(ctx, nudgeWait); err != nil {
		return "", timeoutError(ctx)
	}

	// Серия выбрана — с этого момента запоминаем запросы потоков.
	armed.Store(true)
	if err := client.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    selectScript(season, episode),
		"returnByValue": true,
	}, playerSession, nil); err != nil {
		return "", err
	}
	if err := sleep(ctx, selectWait); err != nil {
		return "", timeoutError(ctx)
	}
	_ = client.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    playScript,
		"returnByValue": true,
	}, playerSession, nil)

	watchTimer := time.NewTimer(streamDuration)
	defer watchTimer.Stop()

	for {
		select {
		case link := <-resultCh:
			return link, nil
		case <-watchTimer.C:
			select {
			case link := <-resultCh:
				return link, nil
			default:
			}
			select {
			case link := <-videoCh:
				return link, nil
			default:
			}
			return "", errors.New("браузер не получил ссылку на поток (таймаут)")
		case <-playTicker.C:
			if time.Now().After(playDeadline) {
				continue
			}
			for _, sessionID := range sessions.list() {
				pressPlay(ctx, client, sessionID)
			}
		case <-ctx.Done():
			return "", timeoutError(ctx)
		}
	}
}

const playScript = `(() => { const v=document.querySelector('video'); if(v){v.muted=true; v.play&&v.play(); return 'play';} document.querySelector('.allplay__video-wrapper')?.click(); return 'click'; })()`

func pressPlay(ctx context.Context, client *cdpClient, sessionID string) {
	_ = client.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    playScript,
		"returnByValue": true,
	}, sessionID, nil)
}

func selectScript(season, episode int) string {
	return fmt.Sprintf(`(() => {
  const S=%d, E=%d;
  const s = document.querySelector('[data-select="seasonType1"]');
  if (s) {
    const o = s.querySelector('[data-id="' + S + '"]');
    if (o) { s.click(); o.click(); }
  }
  const e = document.querySelector('[data-select="episodeType1"]');
  if (e) {
    const o = e.querySelector('[data-id="' + E + '"]');
    if (o) { e.click(); o.click(); }
  }
  return 'selected';
})()`, season, episode)
}

func streamKind(rawURL string) string {
	lower := strings.ToLower(rawURL)
	if !strings.Contains(lower, ".m3u8") && !strings.Contains(lower, ".mp4") {
		return ""
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return ""
	}
	if host == "serialy-novinki.vip" || strings.HasSuffix(host, ".serialy-novinki.vip") {
		return ""
	}
	if strings.Contains(lower, ".m3u8") {
		return "hls"
	}
	return "mp4"
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func timeoutError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("браузер не получил ссылку на поток (таймаут)")
	}
	return ctx.Err()
}
