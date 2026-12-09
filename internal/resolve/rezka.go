package resolve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// rezka.ag (and its mirrors) put the AJAX API behind an Anubis proof-of-work
// challenge and only answer POSTs. This file solves the challenge and extracts
// HLS links from the answer.

var (
	anubisChallengeRe = regexp.MustCompile(`(?s)<script id="anubis_challenge"[^>]*>(.*?)</script>`)
	rezkaHLSRe        = regexp.MustCompile(`(\d{3,4})p\]\s*(https?://[^,\[\s]+)`)
	rezkaMP4Re        = regexp.MustCompile(`\[(\d{3,4})p\](https?://[^,\[\s]+)`)
)

// IsRezka reports whether the source page belongs to a Rezka mirror.
func IsRezka(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "rezka.ag" || host == "rezka.fi" || host == "rezka.si" ||
		strings.HasPrefix(host, "rezka.")
}

type anubisChallenge struct {
	Challenge struct {
		ID         string `json:"id"`
		RandomData string `json:"randomData"`
	} `json:"challenge"`
	Rules struct {
		Difficulty int `json:"difficulty"`
	} `json:"rules"`
}

func (r *Resolver) resolveRezka(ctx context.Context, apiURL, proxy string) ([]Media, error) {
	u, err := url.Parse(apiURL)
	if err != nil {
		return nil, err
	}
	if err := r.checkTarget(apiURL); err != nil {
		return nil, err
	}
	origin := kodikOrigin(u)
	ua := r.ua
	if ua == "" {
		ua = defaultUA
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Transport: r.transportFor(proxy), Jar: jar, Timeout: 30 * time.Second}

	do := func(req *http.Request) ([]byte, int, error) {
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Accept", "application/json, text/html, */*")
		resp, err := client.Do(req)
		if err != nil {
			return nil, 0, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		return body, resp.StatusCode, err
	}

	pageReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	pageReq.Header.Set("Referer", origin+"/")
	body, status, err := do(pageReq)
	if err != nil {
		return nil, err
	}
	if status == http.StatusOK && looksLikeJSON(body) {
		return rezkaParse(body, origin, ua, proxy)
	}
	if err := r.solveAnubis(ctx, client, origin, pageReq.URL, body, ua); err != nil {
		return nil, err
	}

	for attempt := 0; attempt < 3; attempt++ {
		form := u.Query()
		form.Set("t", strconv.FormatInt(time.Now().UnixMilli(), 10))
		postReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, origin+u.Path,
			strings.NewReader(form.Encode()))
		postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		postReq.Header.Set("X-Requested-With", "XMLHttpRequest")
		postReq.Header.Set("Origin", origin)
		postReq.Header.Set("Referer", origin+"/")

		body, status, err = do(postReq)
		if err != nil {
			return nil, err
		}
		if status == http.StatusMethodNotAllowed || len(body) == 0 {
			return nil, ErrNoSources
		}
		if looksLikeJSON(body) {
			return rezkaParse(body, origin, ua, proxy)
		}
		// The clearance expired; solve again and retry.
		if err := r.solveAnubis(ctx, client, origin, pageReq.URL, body, ua); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("resolver: rezka не пропустила запрос")
}

func looksLikeJSON(b []byte) bool {
	trimmed := strings.TrimSpace(string(b))
	return strings.HasPrefix(trimmed, "{") && strings.Contains(trimmed, "\"success\"")
}

// solveAnubis answers the proof-of-work challenge and stores the clearance
// cookie in the jar.
func (r *Resolver) solveAnubis(ctx context.Context, client *http.Client, origin string,
	target *url.URL, page []byte, ua string) error {
	m := anubisChallengeRe.FindSubmatch(page)
	if m == nil {
		return errors.New("resolver: rezka не отдала проверку")
	}
	var ch anubisChallenge
	if err := json.Unmarshal(m[1], &ch); err != nil {
		return err
	}
	if ch.Challenge.ID == "" {
		return errors.New("resolver: rezka пустая проверка")
	}

	// Сложность присылает сама страница: выше 6 шестнадцатеричных нулей
	// (16^6 попыток в среднем) проверка не решается, чтобы не занять CPU.
	if ch.Rules.Difficulty > maxAnubisDifficulty {
		return fmt.Errorf("resolver: rezka сложность проверки %d слишком высока", ch.Rules.Difficulty)
	}
	prefix := strings.Repeat("0", max(ch.Rules.Difficulty, 1))
	nonce, hash, err := solvePoW(ctx, ch.Challenge.RandomData, prefix)
	if err != nil {
		return err
	}

	q := url.Values{}
	q.Set("id", ch.Challenge.ID)
	q.Set("response", hash)
	q.Set("nonce", strconv.Itoa(nonce))
	q.Set("redir", target.String())
	q.Set("elapsedTime", "950")

	passURL := origin + "/.within.website/x/cmd/anubis/api/pass-challenge?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, passURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", ua)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusFound {
		return fmt.Errorf("resolver: rezka проверка HTTP %d", resp.StatusCode)
	}
	return nil
}

const (
	maxAnubisDifficulty = 6
	// powNonceCap ограничивает перебор: вчетверо больше среднего для
	// максимальной сложности (16^6), так что даже неудачный поиск конечен.
	powNonceCap = 1 << 26
)

// solvePoW finds a nonce whose sha256 starts with prefix. The search stops on
// ctx cancellation and at powNonceCap.
func solvePoW(ctx context.Context, data, prefix string) (int, string, error) {
	for nonce := 0; nonce < powNonceCap; nonce++ {
		if nonce&4095 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, "", err
			}
		}
		sum := sha256.Sum256([]byte(data + strconv.Itoa(nonce)))
		h := hex.EncodeToString(sum[:])
		if strings.HasPrefix(h, prefix) {
			return nonce, h, nil
		}
	}
	return 0, "", errors.New("resolver: rezka проверка не решена")
}

func rezkaParse(body []byte, origin, ua, proxy string) ([]Media, error) {
	var data struct {
		Success bool   `json:"success"`
		URL     any    `json:"url"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}
	if !data.Success {
		msg := strings.TrimSpace(data.Message)
		if msg == "" {
			msg = "источник недоступен"
		}
		return nil, fmt.Errorf("resolver: rezka: %s", msg)
	}
	raw, _ := data.URL.(string)
	headers := map[string]string{"Referer": origin + "/", "User-Agent": ua}
	out := make([]Media, 0, 4)
	for _, re := range []*regexp.Regexp{rezkaHLSRe, rezkaMP4Re} {
		for _, m := range re.FindAllStringSubmatch(raw, -1) {
			quality, _ := strconv.Atoi(m[1])
			link := strings.TrimSuffix(m[2], "][")
			out = append(out, Media{URL: link, Quality: quality, Kind: kindOf(link), Headers: headers, Proxy: proxy})
		}
		if len(out) > 0 {
			break
		}
	}
	if len(out) == 0 {
		return nil, ErrNoSources
	}
	return out, nil
}
