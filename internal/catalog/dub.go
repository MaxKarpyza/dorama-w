package catalog

import (
	"context"
	"strings"
	"sync"
	"time"

	"doramaw/internal/logfile"
)

// dubTTL — срок кэша числа серий с озвучкой. Список дорожек меняется медленно
// (новые студии добавляются за дни), поэтому счётчика карточки каталога
// достаточно на сутки.
const dubTTL = 24 * time.Hour

// dubWorkers ограничивает параллельные запросы счётчиков: сервер каталога
// чужой, нагружать его пачками карточек не стоит.
const dubWorkers = 3

// DubbedEpisodes возвращает для каждого тайтла число серий, у которых в
// списке дорожек есть озвучка («voice» в translation_type). Это один запрос
// на тайтл: releases/{id}/episodes отдаёт все серии сразу. Ответ кэшируется в
// SQLite на dubTTL. Тайтлы чужого провайдера пропускаются, ошибшийся тайтл в
// ответ не попадает — у такой карточки просто не будет бейджа.
//
// onResult (необязательный) вызывается сразу, как только посчитан очередной
// тайтл: бейджи на карточках появляются по мере готовности, а не после
// последнего ответа сервера.
func (s *Service) DubbedEpisodes(ctx context.Context, ids []string, onResult func(id string, n int)) (map[string]int, error) {
	p := s.active()
	out := make(map[string]int, len(ids))
	var mu sync.Mutex
	var wg sync.WaitGroup
	var failed int
	sem := make(chan struct{}, dubWorkers)
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		provider, raw := splitID(id)
		if provider != "" && provider != p.ID() {
			continue
		}
		wg.Add(1)
		go func(id, raw string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			n, err := s.dubCount(ctx, p, raw)
			if err != nil {
				mu.Lock()
				failed++
				mu.Unlock()
				return
			}
			mu.Lock()
			out[id] = n
			mu.Unlock()
			if onResult != nil {
				onResult(id, n)
			}
		}(id, raw)
	}
	wg.Wait()
	if failed > 0 {
		logfile.Warnf("catalog: число серий с озвучкой не получено для %d тайтлов", failed)
	}
	return out, nil
}

// dubCount возвращает число серий с voice-дорожкой одного тайтла: из кэша или
// из API. Кэшируется только число, а не весь ответ серии.
func (s *Service) dubCount(ctx context.Context, p Provider, raw string) (int, error) {
	n, _, err := cached(s.store, s.cacheKey(p.ID(), "dub", raw), dubTTL, func() (int, error) {
		season, err := p.Season(ctx, raw, 0)
		if err != nil {
			return 0, err
		}
		count := 0
		for _, ep := range season.Episodes {
			for _, t := range ep.Types {
				if t == "voice" {
					count++
					break
				}
			}
		}
		return count, nil
	})
	return n, err
}
