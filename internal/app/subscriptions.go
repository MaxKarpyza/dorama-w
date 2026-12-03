package app

import (
	"context"
	"sync"
	"time"

	"doramaw/internal/logfile"
	"doramaw/internal/models"
)

// subscriptionPoll is how often the watcher checks known releases.
const subscriptionPoll = 30 * time.Minute

// startSubscriptions launches the background watcher.
func (a *App) startSubscriptions(ctx context.Context) {
	a.subOnce.Do(func() {
		a.subCtx, a.subCancel = context.WithCancel(ctx)
		go a.subscriptionLoop(a.subCtx)
	})
}

func (a *App) stopSubscriptions() {
	if a.subCancel != nil {
		a.subCancel()
	}
	a.subWg.Wait()
}

func (a *App) subscriptionLoop(ctx context.Context) {
	a.subWg.Add(1)
	defer a.subWg.Done()
	// First pass a minute after start so the UI opens quickly.
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if err := a.checkSubscriptions(false); err != nil {
				logfile.Errorf("subscriptions: %v", err)
			}
			timer.Reset(subscriptionPoll)
		}
	}
}

// checkSubscriptions polls every enabled subscription and queues new episodes.
func (a *App) checkSubscriptions(force bool) error {
	if force {
		a.subMu.Lock()
		defer a.subMu.Unlock()
	} else if !a.subMu.TryLock() {
		return nil
	} else {
		defer a.subMu.Unlock()
	}
	subs, err := a.Store.Subscriptions()
	if err != nil {
		return err
	}
	for _, sub := range subs {
		if !sub.Enabled {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		err := a.pollSubscription(ctx, sub)
		cancel()
		if err != nil {
			_ = a.Store.SetSubscriptionCheck(sub.TitleID, storeStamp(), sub.LastEpisode, err.Error())
			logfile.Errorf("subscriptions %s: %v", sub.TitleName, err)
		}
	}
	return nil
}

func (a *App) pollSubscription(ctx context.Context, sub models.Subscription) error {
	eps, err := a.episodeRefs(ctx, sub.TitleID, sub.Season)
	if err != nil {
		return err
	}
	last := sub.LastEpisode
	if last < sub.FromEpisode {
		last = sub.FromEpisode - 1
	}
	queued := 0
	highest := last
	for _, ep := range eps {
		if ep.Number <= last || ep.Number < sub.FromEpisode {
			continue
		}
		_, err := a.queueEpisode(ctx, queueRequest{
			TitleID: sub.TitleID, EpisodeID: atoiSafe(ep.ID), Season: sub.Season,
			Episode: ep.Number, TranslationID: sub.TranslationID, SourceID: sub.SourceID,
			MaxQuality: sub.MaxQuality,
		})
		if err != nil {
			if err.Error() == "уже в очереди" {
				highest = ep.Number
				continue
			}
			_ = a.Store.SetSubscriptionCheck(sub.TitleID, storeStamp(), highest, err.Error())
			return err
		}
		queued++
		highest = ep.Number
	}
	if err := a.Store.SetSubscriptionCheck(sub.TitleID, storeStamp(), highest, ""); err != nil {
		return err
	}
	if queued > 0 {
		a.emit("subscription:queued", map[string]any{"titleId": sub.TitleID, "count": queued})
	}
	return nil
}

var _ = sync.Mutex{}
