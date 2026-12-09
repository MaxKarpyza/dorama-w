package serialy

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// cvhVideoBase — база для построения ссылки на видео плеера CDNVideoHub.
const cvhVideoBase = "https://plapi.cdnvideohub.com/api/v1/player/sv/video/"

// MediaItem — дорожка из плейлиста плеера CDNVideoHub.
type MediaItem struct {
	Season    int    // season
	Episode   int    // episode
	Voice     string // voiceStudio, если пусто — name
	VoiceType string // как в ответе
	VKID      string
	URL       string // https://plapi.cdnvideohub.com/api/v1/player/sv/video/{vkId}
}

// Хвост вида « (сериал 2021 – …)» или « (фильм ...)» в названии.
// В Go \b работает только с ASCII-словами, поэтому без него.
var cvhTitleSuffixRe = regexp.MustCompile(`\s*\((?:сериал|фильм)[^)]*\)\s*$`)

type cvhPlaylist struct {
	TitleName string    `json:"titleName"`
	Items     []cvhItem `json:"items"`
}

type cvhItem struct {
	VkID        string `json:"vkId"`
	VoiceStudio string `json:"voiceStudio"`
	Name        string `json:"name"`
	VoiceType   string `json:"voiceType"`
	Season      int    `json:"season"`
	Episode     int    `json:"episode"`
}

// ParseCDNVideoHub разбирает JSON-ответ плейлиста плеера CDNVideoHub.
func ParseCDNVideoHub(data []byte) (titleName string, items []MediaItem, err error) {
	var pl cvhPlaylist
	if err := json.Unmarshal(data, &pl); err != nil {
		return "", nil, fmt.Errorf("cdnvideohub: %w", err)
	}
	titleName = strings.TrimSpace(cvhTitleSuffixRe.ReplaceAllString(strings.TrimSpace(pl.TitleName), ""))
	for _, it := range pl.Items {
		if it.VkID == "" {
			continue
		}
		voice := strings.TrimSpace(it.VoiceStudio)
		if voice == "" {
			voice = strings.TrimSpace(it.Name)
		}
		items = append(items, MediaItem{
			Season:    it.Season,
			Episode:   it.Episode,
			Voice:     voice,
			VoiceType: it.VoiceType,
			VKID:      it.VkID,
			URL:       cvhVideoBase + url.PathEscape(it.VkID),
		})
	}
	return titleName, items, nil
}

// IsSubtitlesVoice сообщает, что дорожка — субтитры (voiceType или имя
// содержит «субтитр», регистр не важен).
func IsSubtitlesVoice(voiceType, name string) bool {
	return strings.Contains(strings.ToLower(voiceType+name), "субтитр")
}
