package app

import (
	"context"
	"errors"
	"time"

	"doramaw/internal/logfile"
	"doramaw/internal/models"
	"doramaw/internal/store"
)

// subscriptionPoll is how often the watcher checks known releases.
const subscriptionPoll = 30 * time.Minute

// errCheckRunning is returned when a poll is already in progress.
var errCheckRunning = errors.New("проверка подписок уже идёт")

// startSubscriptions launches the background watcher.
func (a *App) startSubscriptions(ctx context.Context) {
	a.subOnce.Do(func() {
		a.subCtx, a.subCancel = context.WithCancel(ctx)
		a.subWg.Add(1)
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
	defer a.subWg.Done()
	// First pass a minute after start so the UI opens quickly.
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			// A manual check holding the lock simply replaces this pass.
			if err := a.checkSubscriptions(); err != nil && !errors.Is(err, errCheckRunning) {
				logfile.Errorf("subscriptions: %v", err)
			}
			timer.Reset(subscriptionPoll)
		}
	}
}

// pollContext returns the watcher context, so App.Close can cut a running
// check short; before the watcher starts the check runs on its own.
func (a *App) pollContext() context.Context {
	if a.subCtx != nil {
		return a.subCtx
	}
	return context.Background()
}

// checkSubscriptions polls every enabled subscription and queues new episodes.
// Only one check runs at a time: a second call returns errCheckRunning.
func (a *App) checkSubscriptions() error {
	if !a.subMu.TryLock() {
		return errCheckRunning
	}
	defer a.subMu.Unlock()
	return a.pollSubscriptions(a.pollContext())
}

func (a *App) pollSubscriptions(pctx context.Context) error {
	subs, err := a.Store.Subscriptions()
	if err != nil {
		return err
	}
	for _, sub := range subs {
		if !sub.Enabled {
			continue
		}
		ctx, cancel := context.WithTimeout(pctx, 5*time.Minute)
		err := a.pollSubscription(ctx, sub)
		cancel()
		// The outcome is already stored by pollSubscription (with the new
		// lastEpisode); writing it again here would roll lastEpisode back.
		if err != nil {
			logfile.Errorf("subscriptions %s: %v", sub.TitleName, err)
		}
	}
	return nil
}

func (a *App) pollSubscription(ctx context.Context, sub models.Subscription) error {
	eps, err := a.episodeRefs(ctx, sub.TitleID, sub.Season)
	if err != nil {
		_ = a.Store.SetSubscriptionCheck(sub.TitleID, store.NowStamp(), sub.LastEpisode, err.Error())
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
			if errors.Is(err, errAlreadyQueued) {
				highest = ep.Number
				continue
			}
			_ = a.Store.SetSubscriptionCheck(sub.TitleID, store.NowStamp(), highest, err.Error())
			return err
		}
		queued++
		highest = ep.Number
	}
	if err := a.Store.SetSubscriptionCheck(sub.TitleID, store.NowStamp(), highest, ""); err != nil {
		return err
	}
	if queued > 0 {
		a.emit("subscription:queued", map[string]any{"titleId": sub.TitleID, "count": queued})
	}
	return nil
}
