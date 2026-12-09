package download

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"doramaw/internal/media"
	"doramaw/internal/models"
)

type produced struct {
	VideoPath    string
	AudioPath    string
	SubtitlePath string
	FMP4         bool
	Progressive  bool
	DurationMs   int64
}

// TargetPath returns the final file path for a release episode before any
// collision renaming. It mirrors the directory layout used by finalize.
func TargetPath(downloadDir, titleName string, season, episode int) string {
	if downloadDir == "" {
		downloadDir = "."
	}
	dir := downloadDir
	if name := sanitizeName(titleName); name != "" {
		dir = filepath.Join(downloadDir, name)
	}
	return filepath.Join(seasonDir(dir, season), EpisodeFileName(titleName, season, episode))
}

// seasonDir returns the per-season subfolder of a title folder.
func seasonDir(titleDir string, season int) string {
	if season <= 0 {
		return titleDir
	}
	return filepath.Join(titleDir, fmt.Sprintf("Сезон %d", season))
}

// finalize remuxes the downloaded parts into a single MP4 in the downloads folder.
func (m *Manager) finalize(ctx context.Context, job *models.Job, p *produced, workDir string) (string, error) {
	settings := m.settings()
	base := jobBaseName(job)
	outDir := settings.DownloadDir
	if outDir == "" {
		outDir = "."
	}
	if job.TitleName != "" {
		outDir = filepath.Join(outDir, sanitizeName(job.TitleName))
	}
	outDir = seasonDir(outDir, job.Season)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}

	outMuxed := filepath.Join(workDir, "muxed.mp4")
	needFFmpeg := p.AudioPath != "" || p.VideoPath == "" || (!p.FMP4 && !p.Progressive)
	if needFFmpeg {
		if err := m.mux(ctx, p, outMuxed); err != nil {
			return "", err
		}
		p.VideoPath = outMuxed
	}

	finalPath := filepath.Join(outDir, base+".mp4")
	switch job.Conflict {
	case "overwrite":
		// Replace the existing video and drop its stale subtitles. The new file
		// is moved next to the old one first, so a failed move keeps the old copy.
		staged := finalPath + ".part"
		if err := moveFile(p.VideoPath, staged); err != nil {
			return "", err
		}
		_ = os.Remove(strings.TrimSuffix(finalPath, filepath.Ext(finalPath)) + ".vtt")
		if err := os.Remove(finalPath); err != nil && !os.IsNotExist(err) {
			_ = os.Remove(staged)
			return "", err
		}
		if err := os.Rename(staged, finalPath); err != nil {
			return "", fmt.Errorf("не удалось заменить файл (новая копия: %s): %w", staged, err)
		}
		p.VideoPath = finalPath
	case "translation":
		if t := sanitizeName(job.Translation); t != "" {
			finalPath = uniquePath(filepath.Join(outDir, base+" ["+t+"].mp4"))
		} else {
			finalPath = uniquePath(finalPath)
		}
	default:
		finalPath = uniquePath(finalPath)
	}
	if err := moveFile(p.VideoPath, finalPath); err != nil {
		return "", err
	}
	if p.SubtitlePath != "" {
		subDst := strings.TrimSuffix(finalPath, filepath.Ext(finalPath)) + ".vtt"
		_ = moveFile(p.SubtitlePath, subDst)
	}
	return finalPath, nil
}

func (m *Manager) mux(ctx context.Context, p *produced, dst string) error {
	bin := m.ffmpegPath()
	if !media.Exists(bin) {
		if p.FMP4 && p.AudioPath == "" {
			return moveFile(p.VideoPath, dst)
		}
		return fmt.Errorf("для склейки нужен ffmpeg (%s): укажите путь в настройках", bin)
	}
	args := []string{"-hide_banner", "-nostdin", "-y", "-i", p.VideoPath}
	if p.AudioPath != "" {
		args = append(args, "-i", p.AudioPath)
	}
	args = append(args, "-map", "0:v:0")
	if p.AudioPath != "" {
		args = append(args, "-map", "1:a:0")
	} else {
		// Keep the audio track that is already muxed into the source file.
		args = append(args, "-map", "0:a:0?")
	}
	args = append(args, "-c", "copy", "-movflags", "+faststart")

	try := func(withADTS bool) error {
		full := append([]string{}, args...)
		if withADTS && p.FMP4 == false {
			full = append(full, "-bsf:a", "aac_adtstoasc")
		}
		full = append(full, dst)
		cmd := exec.CommandContext(ctx, bin, full...)
		applyHidden(cmd)
		if env := media.CmdEnv(); len(env) > 0 {
			cmd.Env = append(os.Environ(), env...)
		}
		var stderr limitedBuffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%w: %s", err, stderr.String())
		}
		return nil
	}
	err := try(true)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return err
	}
	return try(false)
}

func jobBaseName(job *models.Job) string {
	title := job.TitleName
	if title == "" {
		title = titleFromLabel(job.Label)
	}
	if title == "" {
		title = urlBaseName(job.URL)
	}
	return EpisodeBaseName(title, job.Season, job.Episode)
}

func urlBaseName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "video"
	}
	base := path.Base(u.Path)
	if i := strings.IndexByte(base, '?'); i >= 0 {
		base = base[:i]
	}
	base = strings.TrimSuffix(base, path.Ext(base))
	if base == "" || base == "." || base == "/" {
		return "video"
	}
	if decoded, err := url.PathUnescape(base); err == nil {
		base = decoded
	}
	return sanitizeName(base)
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	_ = os.Remove(src)
	return nil
}
