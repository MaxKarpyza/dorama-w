//go:build android

package browser

import (
	"context"
	"errors"
)

// New создаёт резолвер. На Android браузерный резолв недоступен, поэтому путь к
// браузеру не используется.
func New(dataDir string, browserPath func() string) *Resolver {
	return &Resolver{dataDir: dataDir}
}

// StreamURL на Android всегда возвращает ошибку.
func (r *Resolver) StreamURL(ctx context.Context, pageURL string, season, episode int) (string, error) {
	return "", errors.New("браузерный резолв недоступен на Android")
}
