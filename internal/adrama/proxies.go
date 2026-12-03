package adrama

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"strconv"
	"time"
)

// VideoProxy is one of the server-provided HTTP proxies used to reach
// geo-restricted video hosts.
type VideoProxy struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
	Enabled  bool   `json:"enabled"`
}

// URL returns the proxy address with credentials, or "" when the proxy is
// incomplete.
func (p VideoProxy) URL() string {
	if p.Host == "" || p.Port <= 0 {
		return ""
	}
	u := url.URL{Scheme: "http", Host: net.JoinHostPort(p.Host, strconv.Itoa(p.Port))}
	if p.Username != "" {
		u.User = url.UserPassword(p.Username, p.Password)
	}
	return u.String()
}

// VideoProxies returns the enabled proxies from the app config. The list is
// cached because it changes rarely.
func (c *Client) VideoProxies(ctx context.Context) ([]VideoProxy, error) {
	c.proxyMu.Lock()
	if c.proxies != nil && time.Since(c.proxiesAt) < 30*time.Minute {
		list := c.proxies
		c.proxyMu.Unlock()
		return list, nil
	}
	c.proxyMu.Unlock()

	raw, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	var cfg struct {
		VideoProxies []VideoProxy `json:"videoProxies"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	list := make([]VideoProxy, 0, len(cfg.VideoProxies))
	for _, p := range cfg.VideoProxies {
		if p.Enabled && p.URL() != "" {
			list = append(list, p)
		}
	}
	c.proxyMu.Lock()
	c.proxies, c.proxiesAt = list, time.Now()
	c.proxyMu.Unlock()
	return list, nil
}
