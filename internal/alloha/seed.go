// Package alloha получает прямые ссылки на поток из JS-плеера Alloha
// (stravers.live и зеркала) без браузера: подпись Borth, /bnsi, WebSocket.
package alloha

import (
	"regexp"
)

var seedRe = regexp.MustCompile(`name="viewporti" content="([^"]+)"`)

// Seed вытаскивает из HTML плеера значение meta viewporti.
func Seed(page string) string {
	if m := seedRe.FindStringSubmatch(page); len(m) > 1 {
		return m[1]
	}
	return ""
}

// DecodeSeed повторяет decodeBorthSeed плеера: перестановки по глубине и
// ширине числа, затем простое перемешивание. На выходе — base64(ключ), где
// ключ это "nonce|timestamp|signature".
func DecodeSeed(seed string) string {
	return unscramble(reorderBitWidth(reorderBitDepth(seed)))
}

func reorderBitDepth(s string) string {
	n := len(s)
	if n <= 0 {
		return s
	}
	u := 0
	for (1 << u) < n {
		u++
	}
	bucket := func(i int) int {
		if i == 0 {
			return 0
		}
		d := 0
		for v := i; v > 0; v >>= 1 {
			d++
		}
		return d
	}
	counts := make([]int, u+1)
	for i := 0; i < n; i++ {
		counts[bucket(i)]++
	}
	buckets := make([]string, u+1)
	pos := 0
	for i := u; i >= 0; i-- {
		buckets[i] = s[pos : pos+counts[i]]
		pos += counts[i]
	}
	ptr := make([]int, u+1)
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		b := bucket(i)
		out[i] = buckets[b][ptr[b]]
		ptr[b]++
	}
	return string(out)
}

func reorderBitWidth(s string) string {
	n := len(s)
	if n <= 0 {
		return s
	}
	u := 0
	for (1 << u) < n {
		u++
	}
	bucket := func(i int) int {
		if i == 0 {
			return u
		}
		g := 0
		for v := i; v&1 == 0; v >>= 1 {
			g++
		}
		return g
	}
	counts := make([]int, u+1)
	for i := 0; i < n; i++ {
		counts[bucket(i)]++
	}
	buckets := make([]string, u+1)
	pos := 0
	for i := 0; i <= u; i++ {
		buckets[i] = s[pos : pos+counts[i]]
		pos += counts[i]
	}
	ptr := make([]int, u+1)
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		b := bucket(i)
		out[i] = buckets[b][ptr[b]]
		ptr[b]++
	}
	return string(out)
}

func unscramble(s string) string {
	n := len(s)
	if n <= 1 {
		return s
	}
	m := nextPrime(n + 1)
	visited := make([]bool, n)
	idx := make([]int, n)
	filled, cur := 0, 0
	for filled < n {
		cur = (cur + 2) % m
		if cur < n && !visited[cur] {
			idx[filled] = cur
			filled++
			visited[cur] = true
		}
	}
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[idx[i]] = s[i]
	}
	return string(out)
}

func nextPrime(v int) int {
	for !isPrime(v) {
		v++
	}
	return v
}

func isPrime(v int) bool {
	if v < 2 {
		return false
	}
	if v%2 == 0 {
		return v == 2
	}
	for i := 3; i*i <= v; i += 2 {
		if v%i == 0 {
			return false
		}
	}
	return true
}
