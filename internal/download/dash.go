package download

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"doramaw/internal/models"
)

type mpdDoc struct {
	XMLName  xml.Name    `xml:"MPD"`
	Type     string      `xml:"type,attr"`
	Duration string      `xml:"mediaPresentationDuration,attr"`
	Periods  []mpdPeriod `xml:"Period"`
}

type mpdPeriod struct {
	BaseURL  string       `xml:"BaseURL"`
	Duration string       `xml:"duration,attr"`
	Template *mpdTemplate `xml:"SegmentTemplate"`
	Sets     []mpdSet     `xml:"AdaptationSet"`
}

type mpdSet struct {
	ContentType string          `xml:"contentType,attr"`
	MimeType    string          `xml:"mimeType,attr"`
	Lang        string          `xml:"lang,attr"`
	BaseURL     string          `xml:"BaseURL"`
	Template    *mpdTemplate    `xml:"SegmentTemplate"`
	Protection  []mpdProtection `xml:"ContentProtection"`
	Reps        []mpdRep        `xml:"Representation"`
}

type mpdProtection struct {
	SchemeIDURI string `xml:"schemeIdUri,attr"`
	Value       string `xml:"value,attr"`
}

type mpdRep struct {
	ID          string       `xml:"id,attr"`
	Bandwidth   int          `xml:"bandwidth,attr"`
	Width       int          `xml:"width,attr"`
	Height      int          `xml:"height,attr"`
	Codecs      string       `xml:"codecs,attr"`
	MimeType    string       `xml:"mimeType,attr"`
	BaseURL     string       `xml:"BaseURL"`
	Template    *mpdTemplate `xml:"SegmentTemplate"`
	SegmentBase *struct{}    `xml:"SegmentBase"`
}

type mpdTemplate struct {
	Media          string       `xml:"media,attr"`
	Initialization string       `xml:"initialization,attr"`
	StartNumber    int          `xml:"startNumber,attr"`
	Timescale      int          `xml:"timescale,attr"`
	Duration       int          `xml:"duration,attr"`
	Timeline       *mpdTimeline `xml:"SegmentTimeline"`
}

type mpdTimeline struct {
	S []mpdS `xml:"S"`
}

type mpdS struct {
	T int64 `xml:"t,attr"`
	D int64 `xml:"d,attr"`
	R int   `xml:"r,attr"`
}

type dashSegment struct {
	URL string
}

type dashRep struct {
	ID         string
	Bandwidth  int
	Width      int
	Height     int
	Codecs     string
	Lang       string
	InitURL    string
	Segments   []dashSegment
	SingleFile string
}

type dashDoc struct {
	URL        string
	DurationMs int64
	DRM        bool
	Video      []dashRep
	Audio      []dashRep
}

var isoDurationRe = regexp.MustCompile(`^P(?:(\d+)D)?T(?:(\d+)H)?(?:(\d+)M)?(?:([\d.]+)S)?$`)

func parseISODuration(s string) int64 {
	m := isoDurationRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	days, _ := strconv.ParseInt(m[1], 10, 64)
	hours, _ := strconv.ParseInt(m[2], 10, 64)
	mins, _ := strconv.ParseInt(m[3], 10, 64)
	secs, _ := strconv.ParseFloat(m[4], 64)
	total := float64(days*86400+hours*3600+mins*60) + secs
	return int64(total * 1000)
}

func parseMPD(body, mpdURL string) (*dashDoc, error) {
	var raw mpdDoc
	if err := xml.Unmarshal([]byte(body), &raw); err != nil {
		return nil, fmt.Errorf("MPD: %w", err)
	}
	if len(raw.Periods) == 0 {
		return nil, errors.New("MPD: нет периодов")
	}
	doc := &dashDoc{URL: mpdURL, DurationMs: parseISODuration(raw.Duration)}
	if strings.EqualFold(raw.Type, "dynamic") {
		return nil, errors.New("live DASH не поддерживается")
	}
	period := raw.Periods[0]
	periodBase := resolveRefURL(mpdURL, period.BaseURL)
	periodDurMs := doc.DurationMs
	if periodDurMs == 0 {
		periodDurMs = parseISODuration(period.Duration)
	}
	for _, set := range period.Sets {
		kind := strings.ToLower(set.ContentType)
		if kind == "" {
			switch {
			case strings.HasPrefix(set.MimeType, "video/"):
				kind = "video"
			case strings.HasPrefix(set.MimeType, "audio/"):
				kind = "audio"
			}
		}
		if len(set.Protection) > 0 {
			doc.DRM = true
		}
		setBase := resolveRefURL(periodBase, set.BaseURL)
		for _, rep := range set.Reps {
			if rep.Template == nil {
				rep.Template = set.Template
			}
			if rep.Template == nil {
				rep.Template = period.Template
			}
			repBase := resolveRefURL(setBase, rep.BaseURL)
			parsed := dashRep{ID: rep.ID, Bandwidth: rep.Bandwidth, Width: rep.Width,
				Height: rep.Height, Codecs: rep.Codecs, Lang: set.Lang}
			if rep.Template != nil && rep.Template.Media != "" {
				parsed.InitURL = expandTemplate(resolveRefURL(repBase, rep.Template.Initialization), rep, 0, 0)
				segs, err := buildDASHSegments(rep.Template, rep, repBase, periodDurMs)
				if err != nil {
					return nil, err
				}
				parsed.Segments = segs
			}
			if len(parsed.Segments) == 0 {
				// SegmentBase / single file: the ffmpeg fallback handles it.
				parsed.SingleFile = repBase
			}
			switch kind {
			case "video":
				doc.Video = append(doc.Video, parsed)
			case "audio":
				doc.Audio = append(doc.Audio, parsed)
			}
		}
	}
	if len(doc.Video) == 0 {
		return nil, errors.New("MPD: нет видеодорожек")
	}
	return doc, nil
}

func buildDASHSegments(t *mpdTemplate, rep mpdRep, base string, periodDurMs int64) ([]dashSegment, error) {
	timescale := t.Timescale
	if timescale <= 0 {
		timescale = 1
	}
	startNumber := t.StartNumber
	if startNumber <= 0 {
		startNumber = 1
	}
	var segs []dashSegment
	add := func(number int, time int64) {
		url := expandTemplate(resolveRefURL(base, t.Media), rep, number, time)
		segs = append(segs, dashSegment{URL: url})
	}
	if t.Timeline != nil && len(t.Timeline.S) > 0 {
		var time int64
		number := startNumber
		for _, s := range t.Timeline.S {
			if s.T != 0 {
				time = s.T
			}
			repeat := s.R
			if repeat < 0 {
				repeat = 0
				if periodDurMs > 0 && s.D > 0 {
					end := periodDurMs * int64(timescale) / 1000
					if end > time {
						repeat = int((end-time)/s.D) - 1
					}
				}
			}
			for i := 0; i <= repeat; i++ {
				add(number, time)
				time += s.D
				number++
			}
		}
		return segs, nil
	}
	if t.Duration > 0 && periodDurMs > 0 {
		totalUnits := periodDurMs * int64(timescale) / 1000
		count := int(totalUnits / int64(t.Duration))
		if count < 1 {
			count = 1
		}
		for i := 0; i < count; i++ {
			add(startNumber+i, int64(i*t.Duration))
		}
		return segs, nil
	}
	return nil, nil
}

var templateVarRe = regexp.MustCompile(`\$(RepresentationID|Bandwidth|Number|Time)(?:%0(\d+)d)?\$`)

func expandTemplate(tpl string, rep mpdRep, number int, time int64) string {
	if tpl == "" {
		return ""
	}
	return templateVarRe.ReplaceAllStringFunc(tpl, func(m string) string {
		sub := templateVarRe.FindStringSubmatch(m)
		name := sub[1]
		pad := sub[2]
		var value string
		switch name {
		case "RepresentationID":
			value = rep.ID
		case "Bandwidth":
			value = strconv.Itoa(rep.Bandwidth)
		case "Number":
			value = strconv.Itoa(number)
		case "Time":
			value = strconv.FormatInt(time, 10)
		}
		if pad != "" {
			if n, err := strconv.Atoi(pad); err == nil && len(value) < n {
				value = strings.Repeat("0", n-len(value)) + value
			}
		}
		return value
	})
}

func resolveRefURL(base, ref string) string {
	if ref == "" {
		return base
	}
	ref = strings.ReplaceAll(ref, "\\", "/")
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref
	}
	if strings.HasPrefix(ref, "/") {
		if i := strings.Index(base, "://"); i > 0 {
			rest := base[i+3:]
			if j := strings.IndexByte(rest, '/'); j >= 0 {
				return base[:i+3] + rest[:j] + ref
			}
			return base + ref
		}
	}
	if i := strings.LastIndexByte(base, '/'); i >= 0 {
		return base[:i+1] + ref
	}
	return ref
}

func (d *dashDoc) pickVideo(id string, maxHeight int) (dashRep, error) {
	if id != "" {
		for _, r := range d.Video {
			if r.ID == id {
				return r, nil
			}
		}
	}
	best := dashRep{}
	found := false
	for _, r := range d.Video {
		if maxHeight > 0 && r.Height > maxHeight {
			continue
		}
		if !found || r.Bandwidth > best.Bandwidth {
			best = r
			found = true
		}
	}
	if found {
		return best, nil
	}
	for _, r := range d.Video {
		if best.ID == "" || (r.Height > 0 && r.Height < best.Height) {
			best = r
		}
	}
	if best.ID == "" {
		return best, errors.New("нет подходящей видеодорожки")
	}
	return best, nil
}

func (d *dashDoc) pickAudio(id string) (dashRep, bool) {
	if id != "" {
		for _, r := range d.Audio {
			if r.ID == id {
				return r, true
			}
		}
	}
	// Two passes: a Russian track wins over any bitrate, otherwise the widest
	// band does. The result must not depend on the order in the MPD.
	for _, r := range d.Audio {
		if r.Lang == "ru" {
			return r, true
		}
	}
	best := dashRep{}
	found := false
	for _, r := range d.Audio {
		if !found || r.Bandwidth > best.Bandwidth {
			best = r
			found = true
		}
	}
	return best, found
}

func (d *dashDoc) variants() []models.Variant {
	out := make([]models.Variant, 0, len(d.Video))
	audio, hasAudio := d.pickAudio("")
	for _, r := range d.Video {
		if len(r.Segments) == 0 {
			continue
		}
		label := "Видео"
		if r.Height > 0 {
			label = fmt.Sprintf("%dp", r.Height)
		}
		if r.Bandwidth > 0 {
			label = fmt.Sprintf("%s · %s", label, bitrateLabel(r.Bandwidth))
		}
		id := "v=" + r.ID
		if hasAudio {
			id += ";a=" + audio.ID
		}
		out = append(out, models.Variant{ID: id, Kind: "dash", URL: d.URL, Label: label,
			Codecs: r.Codecs, Height: r.Height, Width: r.Width, Bandwidth: r.Bandwidth})
	}
	return out
}

func parseDASHSelection(id string) (video, audio string) {
	for _, part := range strings.Split(id, ";") {
		if strings.HasPrefix(part, "v=") {
			video = strings.TrimPrefix(part, "v=")
		}
		if strings.HasPrefix(part, "a=") {
			audio = strings.TrimPrefix(part, "a=")
		}
	}
	return
}

func (m *Manager) runDASH(ctx context.Context, job *models.Job, c *counters, workDir string) (*produced, error) {
	doer := m.doerFor(job.RequestHeaders(), job.Proxy)
	body, err := doer.fetchString(ctx, job.URL, nil, 32<<20)
	if err != nil {
		return nil, fmt.Errorf("MPD: %w", err)
	}
	doc, err := parseMPD(body, job.URL)
	if err != nil {
		return nil, err
	}
	if doc.DRM {
		return nil, errors.New("поток защищён DRM и не может быть скачан")
	}
	vID, aID := parseDASHSelection(job.Variant.ID)
	videoRep, err := doc.pickVideo(vID, m.settings().MaxHeight)
	if err != nil {
		return nil, err
	}
	if len(videoRep.Segments) == 0 {
		return m.runFFmpeg(ctx, job, c, workDir, job.URL)
	}
	audioRep, hasAudio := doc.pickAudio(aID)
	if hasAudio && len(audioRep.Segments) == 0 {
		hasAudio = false
	}

	// The total is set once for both tracks, so progress does not drop when
	// the audio pass starts.
	segTotal := len(videoRep.Segments)
	if hasAudio {
		segTotal += len(audioRep.Segments)
	}
	c.segTotal.Store(int32(segTotal))
	videoPath := filepath.Join(workDir, "video.part")
	if err := m.downloadDASHRep(ctx, job, videoRep, filepath.Join(workDir, "v"), videoPath, c); err != nil {
		return nil, err
	}
	res := &produced{VideoPath: videoPath, FMP4: true}
	if hasAudio {
		audioPath := filepath.Join(workDir, "audio.part")
		if err := m.downloadDASHRep(ctx, job, audioRep, filepath.Join(workDir, "a"), audioPath, c); err != nil {
			return nil, err
		}
		res.AudioPath = audioPath
	}
	return res, nil
}

func (m *Manager) downloadDASHRep(ctx context.Context, job *models.Job, rep dashRep, dir, dst string, c *counters) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	initPath := ""
	if rep.InitURL != "" {
		initPath = filepath.Join(dir, "000000-init")
		if err := withRetry(ctx, 3, func() error {
			_, err := m.fetchSegment(ctx, job.RequestHeaders(), job.Proxy, rep.InitURL, -1, -1, nil, initPath)
			return err
		}); err != nil {
			return fmt.Errorf("init: %w", err)
		}
	}
	workers := m.settings().SegmentsPerJob
	if workers < 1 {
		workers = 4
	}
	if workers > 16 {
		workers = 16
	}
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	results := make([]string, len(rep.Segments))
	jobsCh := make(chan int)
	worker := func() {
		defer wg.Done()
		for i := range jobsCh {
			p := filepath.Join(dir, fmt.Sprintf("%06d", i))
			n, err := m.fetchSegment(workCtx, job.RequestHeaders(), job.Proxy, rep.Segments[i].URL, -1, -1, nil, p)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("сегмент %d: %w", i, err)
				}
				mu.Unlock()
				cancel()
				return
			}
			results[i] = p
			c.bytesDone.Add(n)
			c.segDone.Add(1)
		}
	}
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go worker()
	}
	for i := range rep.Segments {
		select {
		case <-workCtx.Done():
		case jobsCh <- i:
			continue
		}
		break
	}
	close(jobsCh)
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	files := make([]string, 0, len(results)+1)
	if initPath != "" {
		files = append(files, initPath)
	}
	for _, p := range results {
		if p != "" {
			files = append(files, p)
		}
	}
	return concatFiles(dst, files)
}
