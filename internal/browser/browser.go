// Package browser получает HLS-ссылку из JS-плеера serialy-novinki.vip через
// headless Chrome/Edge и CDP. Это фолбэк для источников Alloha/Obrut, у которых
// статический API отдаёт ошибку из-за подписи Borth.
package browser

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	cacheTTL  = 15 * time.Minute
	cacheMax  = 100
	opTimeout = 60 * time.Second
)

// Resolver находит ссылку на поток в браузере и кэширует результаты в памяти.
type Resolver struct {
	dataDir     string
	browserPath func() string // путь из настроек; nil или пусто — автопоиск

	mu    sync.Mutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	url     string
	expires time.Time
}

// cacheKey связывает страницу с конкретной серией: у одной страницы плеер
// отдаёт разные потоки для разных серий.
func cacheKey(pageURL string, season, episode int) string {
	return fmt.Sprintf("%s|%d|%d", pageURL, season, episode)
}

// ErrNoEpisode возвращается, когда серия не указана.
var ErrNoEpisode = errors.New("не указана серия")

func (r *Resolver) cacheGet(key string) (string, bool) {
	entry, ok := r.cache[key]
	if !ok {
		return "", false
	}
	if time.Now().After(entry.expires) {
		delete(r.cache, key)
		return "", false
	}
	return entry.url, true
}

func (r *Resolver) cachePut(key, streamURL string) {
	now := time.Now()
	for key, entry := range r.cache {
		if now.After(entry.expires) {
			delete(r.cache, key)
		}
	}
	for len(r.cache) >= cacheMax {
		for key := range r.cache {
			delete(r.cache, key)
			break
		}
	}
	r.cache[key] = cacheEntry{url: streamURL, expires: now.Add(cacheTTL)}
}
