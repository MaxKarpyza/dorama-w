package adrama

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Ссылки из внешних данных — страниц плееров и ответов каталога — приложение
// запрашивает только на машинах вне собственной сети пользователя. Проверка
// идёт дважды: по адресу до запроса (HostAllowed) и по фактическому IP при
// соединении (GuardDial), чтобы публичное имя не привело на 127.0.0.1.

// ErrLocalHost reports an address that belongs to the machine or its network.
var ErrLocalHost = errors.New("adrama: адрес относится к локальной сети")

// HostAllowed reports whether raw is a plain http(s) URL whose host is not a
// local address, by literal IP or by the localhost names.
func HostAllowed(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ipAllowed(ip)
	}
	// A colon here is an IPv6 literal that failed to parse (a zone id and
	// friends); the dial-time check still applies to ordinary names.
	if strings.Contains(host, ":") {
		return false
	}
	// Short and decimal forms of an address ("127.1", "2130706433") are not a
	// domain name: some resolvers read them as 127.0.0.1.
	return strings.Trim(host, "0123456789.xX") != ""
}

func ipAllowed(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast())
}

// GuardDial wraps a dialer with the local-network check against the IPs the
// host actually resolves to. The connection is made to a checked IP, so the
// answer cannot change between the check and the connect (DNS rebinding).
func GuardDial(dial func(ctx context.Context, network, addr string) (net.Conn, error)) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if ip := net.ParseIP(host); ip != nil {
			if !ipAllowed(ip) {
				return nil, fmt.Errorf("%w: %s", ErrLocalHost, host)
			}
			return dial(ctx, network, addr)
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("adrama: %s не разрешается в IP-адрес", host)
		}
		for _, ip := range ips {
			if !ipAllowed(ip.IP) {
				return nil, fmt.Errorf("%w: %s", ErrLocalHost, ip.IP)
			}
		}
		var lastErr error
		for _, ip := range ips {
			c, err := dial(ctx, network, net.JoinHostPort(ip.IP.String(), port))
			if err == nil {
				return c, nil
			}
			lastErr = err
		}
		return nil, lastErr
	}
}
