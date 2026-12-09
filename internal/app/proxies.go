package app

import (
	"context"
	"errors"
	"net/url"
	"sync"
	"time"

	"doramaw/internal/adrama"
	"doramaw/internal/resolve"
)

// resolveSource resolves one source, falling back to the server-provided HTTP
// proxies when the video host blocks the user's region. The direct attempt and
// the proxies race, so the first working route wins instead of waiting for
// every blocked one in turn. The winner is remembered per host.
func (a *App) resolveSource(ctx context.Context, req resolve.Request) ([]resolve.Media, string, error) {
	host := hostOf(req.URL)
	a.proxyMu.Lock()
	chosen, probed := a.proxyByHost[host]
	failedAt, failed := a.proxyFailedAt[host]
	a.proxyMu.Unlock()
	if probed {
		req.Proxy = chosen
		media, err := a.Resolver.Resolve(ctx, req)
		return media, chosen, err
	}
	if failed && time.Since(failedAt) < 2*time.Minute {
		return nil, "", errors.New("источник недоступен (нет рабочего прокси)")
	}

	type attempt struct {
		media []resolve.Media
		proxy string
		err   error
	}
	raceCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// VK rate-limits per IP: a fan-out of six simultaneous requests per
	// episode trips its anti-bot page. Try the direct route alone first.
	directTried := false
	var directErr error
	if resolve.IsVK(req.URL) {
		directTried = true
		dctx, dcancel := context.WithTimeout(ctx, 35*time.Second)
		media, err := a.Resolver.Resolve(dctx, req)
		if err == nil && len(media) > 0 && a.verifyMedia(dctx, bestMedia(media, 0)) == nil {
			dcancel()
			a.rememberProxy(host, "")
			return media, "", nil
		}
		directErr = err
		dcancel()
		if resolve.IsUnavailable(directErr) {
			return nil, "", directErr
		}
	}

	proxies := make([]string, 0, len(a.videoProxies(ctx))+1)
	a.proxyMu.Lock()
	if a.preferredProxy != "" {
		proxies = append(proxies, a.preferredProxy)
	}
	a.proxyMu.Unlock()
	for _, p := range a.videoProxies(ctx) {
		proxy := p.URL()
		if proxy == "" || contains(proxies, proxy) {
			continue
		}
		proxies = append(proxies, proxy)
	}

	ch := make(chan attempt, len(proxies)+1)
	run := func(proxy string) {
		actx, acancel := context.WithTimeout(raceCtx, 35*time.Second)
		defer acancel()
		r := req
		r.Proxy = proxy
		media, err := a.Resolver.Resolve(actx, r)
		// The link must actually respond through the same route: CDNs like
		// voidboost bind tokens to the requester IP, so a resolve that went
		// out through another exit yields dead links.
		if err == nil && len(media) > 0 {
			if verr := a.verifyMedia(actx, bestMedia(media, 0)); verr == nil {
				select {
				case ch <- attempt{media: media, proxy: proxy, err: nil}:
				case <-raceCtx.Done():
				}
				return
			}
		}
		select {
		case ch <- attempt{media: media, proxy: proxy, err: err}:
		case <-raceCtx.Done():
		}
	}

	workers := len(proxies)
	if !directTried {
		go run("")
		workers++
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 5)
	for _, proxy := range proxies {
		wg.Add(1)
		go func(proxy string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-raceCtx.Done():
				return
			}
			defer func() { <-sem }()
			run(proxy)
		}(proxy)
	}

	var lastErr error
	for i := 0; i < workers; i++ {
		select {
		case <-ctx.Done():
			return nil, "", ctx.Err()
		case at := <-ch:
			if at.err == nil && len(at.media) > 0 {
				cancel()
				a.rememberProxy(host, at.proxy)
				return at.media, at.proxy, nil
			}
			if at.err != nil {
				lastErr = at.err
			}
		}
	}
	wg.Wait()
	if lastErr == nil {
		lastErr = directErr
	}
	if lastErr == nil {
		lastErr = resolve.ErrNoSources
	}
	a.proxyMu.Lock()
	a.proxyFailedAt[host] = time.Now()
	a.proxyMu.Unlock()
	return nil, "", lastErr
}

func (a *App) rememberProxy(host, proxy string) {
	a.proxyMu.Lock()
	a.proxyByHost[host] = proxy
	if proxy != "" {
		a.preferredProxy = proxy
	}
	delete(a.proxyFailedAt, host)
	a.proxyMu.Unlock()
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func (a *App) videoProxies(ctx context.Context) []adrama.VideoProxy {
	a.proxyMu.Lock()
	if a.proxies != nil && time.Since(a.proxiesAt) < 30*time.Minute {
		list := a.proxies
		a.proxyMu.Unlock()
		return list
	}
	a.proxyMu.Unlock()

	// An unreachable proxy server would otherwise cost a request per resolve.
	a.proxyMu.Lock()
	errAt := a.proxiesErrAt
	a.proxyMu.Unlock()
	if !errAt.IsZero() && time.Since(errAt) < 2*time.Minute {
		return nil
	}

	list, err := a.Catalog.Client().VideoProxies(ctx)
	if err != nil {
		a.proxyMu.Lock()
		a.proxiesErrAt = time.Now()
		a.proxyMu.Unlock()
		return nil
	}
	a.proxyMu.Lock()
	a.proxies, a.proxiesAt = list, time.Now()
	a.proxiesErrAt = time.Time{}
	a.proxyMu.Unlock()
	return list
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Host
}
