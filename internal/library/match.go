package library

import (
	"sort"
	"strings"
	"unicode"

	"doramaw/internal/models"
)

// FuzzyThreshold — минимальное нечёткое совпадение имён (0..1), при котором
// тайтл каталога считается найденным для сериала библиотеки.
const FuzzyThreshold = 0.95

// Normalize приводит имя к сравнимому виду: нижний регистр, «ё» → «е»,
// только буквы и цифры, любая другая пунктуация — один пробел.
func Normalize(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		if r == 'ё' {
			r = 'е'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
			continue
		}
		if !space && b.Len() > 0 {
			b.WriteRune(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// Similarity возвращает нечёткое сходство двух строк в диапазоне 0..1:
// максимум из отношения Левенштейна по нормализованным строкам и того же
// отношения после сортировки слов (порядок слов совпадению не мешает).
func Similarity(a, b string) float64 {
	return scorePair(Normalize(a), Normalize(b))
}

func scorePair(na, nb string) float64 {
	if na == "" || nb == "" {
		return 0
	}
	if na == nb {
		return 1
	}
	best := levenshteinRatio(na, nb)
	if s := levenshteinRatio(tokenSorted(na), tokenSorted(nb)); s > best {
		best = s
	}
	return best
}

// BestTitle выбирает среди кандидатов тайтл, наиболее похожий на имена
// сериала библиотеки. Сравниваются и имя, и оригинальное имя тайтла;
// совпадение принимается при score >= FuzzyThreshold.
func BestTitle(names []string, candidates []models.Title) (models.Title, float64, bool) {
	normNames := make([]string, 0, len(names))
	for _, n := range names {
		if nn := Normalize(n); nn != "" {
			normNames = append(normNames, nn)
		}
	}
	if len(normNames) == 0 {
		return models.Title{}, 0, false
	}
	var best models.Title
	bestScore := 0.0
found:
	for _, t := range candidates {
		for _, tn := range []string{t.Name, t.OriginalName} {
			cand := Normalize(tn)
			if cand == "" {
				continue
			}
			for _, nn := range normNames {
				if s := scorePairLenient(nn, cand); s > bestScore {
					bestScore = s
					best = t
					if bestScore >= 1 {
						break found
					}
				}
			}
		}
	}
	if bestScore >= FuzzyThreshold {
		return best, bestScore, true
	}
	return models.Title{}, bestScore, false
}

// scorePairLenient — Similarity с отсечением по длине: при пороге T расхождение
// не больше maxLen*(1-T), поэтому кандидаты, которые заведомо не могут его
// достичь, отсеиваются без счёта расстояния.
func scorePairLenient(na, nb string) float64 {
	la, lb := runeCount(na), runeCount(nb)
	maxLen := la
	if lb > maxLen {
		maxLen = lb
	}
	tol := int(float64(maxLen)*(1-FuzzyThreshold) + 1e-9)
	if absInt(la-lb) > tol {
		return 0
	}
	return scorePair(na, nb)
}

func levenshteinRatio(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 || lb == 0 {
		return 0
	}
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			m := prev[j] + cost
			if v := cur[j-1] + 1; v < m {
				m = v
			}
			if v := prev[j-1] + cost; v < m {
				m = v
			}
			cur[j] = m
		}
		prev, cur = cur, prev
	}
	maxLen := la
	if lb > maxLen {
		maxLen = lb
	}
	return 1 - float64(prev[lb])/float64(maxLen)
}

func tokenSorted(s string) string {
	toks := strings.Fields(s)
	sort.Strings(toks)
	return strings.Join(toks, " ")
}

func runeCount(s string) int {
	n := 0
	for range s {
		n++
	}
	return n
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
