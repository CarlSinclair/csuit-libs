// Package speech turns recorded speech into WebVTT captions with Cloudflare
// Workers AI. Every app and tenant shares one Cloudflare account, so the minutes
// are counted together in Redis and the operator gets one alert on the day they
// pass the free allocation. Nothing is refused here. The model runs on
// Cloudflare; this host only extracts the audio.
package speech

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/redis"
)

const (
	SettingAccountID = "workers_ai_account_id"
	SettingToken     = "workers_ai_token"

	// FreeMinutes is what the free 10,000 neurons a day cover at the 46.63
	// neurons Cloudflare lists per minute of audio (checked 2026-12-23).
	FreeMinutes = 214

	model        = "@cf/openai/whisper-large-v3-turbo"
	chunkSeconds = 600
	maxResponse  = 32 << 20
)

// ErrRefused reports that Cloudflare answered 429: the account's daily
// allocation is used up (it resets at 00:00 UTC) or its rate limit was hit.
var ErrRefused = errors.New("speech: Cloudflare refused more work for now")

var (
	accountRe = regexp.MustCompile(`^[0-9a-f]{32}$`)
	langRe    = regexp.MustCompile(`^[a-z]{2}$`)
	httpc     = &http.Client{Timeout: 5 * time.Minute}
)

type Client struct {
	AccountID string
	Token     string
}

type segment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

func (c Client) Configured() bool { return c.AccountID != "" && c.Token != "" }

// Captions transcribes a local media file or playlist spoken in lang (two
// letters) and returns WebVTT. Audio without speech gives a file with no cues.
func (c Client) Captions(ctx context.Context, media, lang string) ([]byte, error) {
	if !accountRe.MatchString(c.AccountID) || c.Token == "" {
		return nil, errors.New("speech: the Workers AI account id or token is missing or malformed")
	}
	if !langRe.MatchString(lang) {
		return nil, fmt.Errorf("speech: bad language %q", lang)
	}
	dir, err := os.MkdirTemp("", "speech-")
	if err != nil {
		return nil, fmt.Errorf("speech: temporary directory: %w", err)
	}
	defer os.RemoveAll(dir)
	if _, err := run(ctx, "nice", "-n", "19", "ffmpeg", "-nostdin", "-y", "-loglevel", "error", "-threads", "1", "-i", media,
		"-map", "0:a:0", "-vn", "-ac", "1", "-ar", "16000", "-c:a", "libmp3lame", "-b:a", "32k",
		"-f", "segment", "-segment_time", strconv.Itoa(chunkSeconds), filepath.Join(dir, "part%04d.mp3")); err != nil {
		return nil, err
	}
	parts, err := filepath.Glob(filepath.Join(dir, "part*.mp3"))
	if err != nil || len(parts) == 0 {
		return nil, fmt.Errorf("speech: no audio was extracted from %s: %v", media, err)
	}
	sort.Strings(parts)
	lengths := make([]float64, len(parts))
	for i, p := range parts {
		if lengths[i], err = duration(ctx, p); err != nil {
			return nil, err
		}
	}
	var all []segment
	offset := 0.0
	for i, p := range parts {
		found, err := c.transcribe(ctx, p, lang)
		if err != nil {
			return nil, fmt.Errorf("speech: part %d of %d: %w", i+1, len(parts), err)
		}
		count(ctx, int(math.Ceil(lengths[i]/60)))
		for _, s := range found {
			s.Start, s.End = s.Start+offset, s.End+offset
			all = append(all, s)
		}
		offset += lengths[i]
	}
	return webVTT(all), nil
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	var out, bad bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &out, &bad
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("speech: %s failed: %w: %.300s", name, err, strings.TrimSpace(bad.String()))
	}
	return out.String(), nil
}

func duration(ctx context.Context, file string) (float64, error) {
	out, err := run(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", file)
	if err != nil {
		return 0, err
	}
	d, err := strconv.ParseFloat(strings.TrimSpace(out), 64)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("speech: unreadable audio length %q", strings.TrimSpace(out))
	}
	return d, nil
}

// count adds minutes to today's total and alerts the operator when they take it
// past the free allocation. The key has no app or tenant prefix on purpose. A
// total that cannot be kept is reported and does not stop the transcript.
func count(ctx context.Context, minutes int) {
	rc := redis.Client()
	if rc == nil {
		logger.Error("speech: redis is not connected, %d minutes sent to Workers AI are not counted", minutes)
		return
	}
	key := "csuit:workers_ai:minutes:" + time.Now().UTC().Format("20060102")
	used, err := rc.IncrBy(ctx, key, int64(minutes)).Result()
	if err != nil {
		logger.Error("speech: %d minutes sent to Workers AI could not be counted: %v", minutes, err)
		return
	}
	if err := rc.Expire(ctx, key, 48*time.Hour).Err(); err != nil {
		logger.Error("speech: set the expiry of %s: %v", key, err)
	}
	if passesFree(used, minutes) {
		logger.Error("speech: Workers AI passed the free daily allowance, %d minutes of audio today and about %d are free. Work continues: a paid Workers plan is billed for the rest, a free plan is refused until 00:00 UTC", used, FreeMinutes)
	}
}

// passesFree is true only for the call that crosses the line, so a day gives
// one alert however much follows.
func passesFree(used int64, added int) bool {
	return used > FreeMinutes && used-int64(added) <= FreeMinutes
}

func (c Client) transcribe(ctx context.Context, file, lang string) ([]segment, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{"audio": base64.StdEncoding.EncodeToString(raw), "language": lang, "vad_filter": true})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.cloudflare.com/client/v4/accounts/"+url.PathEscape(c.AccountID)+"/ai/run/"+model, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call Workers AI: %w", err)
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, fmt.Errorf("read the Workers AI answer: %w", err)
	}
	return parseAnswer(resp.StatusCode, answer)
}

func parseAnswer(status int, answer []byte) ([]segment, error) {
	if status == http.StatusTooManyRequests {
		return nil, fmt.Errorf("%w: Workers AI answered status %d: %.300s", ErrRefused, status, answer)
	}
	var out struct {
		Success bool `json:"success"`
		Result  struct {
			Text     string    `json:"text"`
			Segments []segment `json:"segments"`
		} `json:"result"`
	}
	if err := json.Unmarshal(answer, &out); err != nil || status != http.StatusOK || !out.Success {
		return nil, fmt.Errorf("Workers AI answered status %d: %.300s", status, answer)
	}
	if len(out.Result.Segments) == 0 && strings.TrimSpace(out.Result.Text) != "" {
		return nil, errors.New("Workers AI returned text without timings")
	}
	return out.Result.Segments, nil
}

func webVTT(all []segment) []byte {
	var b bytes.Buffer
	b.WriteString("WEBVTT\n\n")
	for _, s := range all {
		text := strings.ReplaceAll(strings.Join(strings.Fields(s.Text), " "), "-->", "->")
		if text != "" && s.End > s.Start {
			fmt.Fprintf(&b, "%s --> %s\n%s\n\n", stamp(s.Start), stamp(s.End), text)
		}
	}
	return b.Bytes()
}

func stamp(seconds float64) string {
	ms := int64(math.Round(seconds * 1000))
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
