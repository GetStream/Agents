package floorcheck

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/GetStream/Vision-Agents/performance_benchmark/internal/rtc/audio"
)

// DefaultVoices maps logical voice aliases used in scenario YAML to ElevenLabs voice IDs.
var DefaultVoices = map[string]string{
	"caller_male":   "JBFqnCBsd6RMkjVDRZzb", // George
	"caller_female": "EXAVITQu4vr4xnSDxMaL", // Sarah
	"bg_female":     "EXAVITQu4vr4xnSDxMaL", // Sarah (second person in room)
	"bg_male":       "TX3LPaxmHKxFdv7VOQHJ", // Liam (second person in room)
}

// ClipCache resolves spoken text or WAV file references into deterministic 16 kHz mono PCM.
// Synthesized clips are content-addressed by sha256(provider + model + voice + text) on disk so
// every subsequent run replays bit-identical audio without hitting TTS APIs again.
type ClipCache struct {
	Dir        string
	APIKey     string
	OpenAIKey  string
	ModelID    string
	HTTPClient *http.Client
}

// NewClipCache returns a ClipCache backed by dir. If elevenLabsAPIKey is empty (or rejected
// with 401/403), OpenAI TTS is used automatically when OPENAI_API_KEY is set.
func NewClipCache(dir, elevenLabsAPIKey string) *ClipCache {
	return &ClipCache{
		Dir:        dir,
		APIKey:     elevenLabsAPIKey,
		OpenAIKey:  os.Getenv("OPENAI_API_KEY"),
		ModelID:    "eleven_v3",
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
	}
}

// CacheKey returns the deterministic filename key for an ElevenLabs voice + text pair.
func (c *ClipCache) CacheKey(voice, text string) string {
	return c.providerCacheKey("elevenlabs", c.ModelID, resolveVoiceID(voice), text)
}

func (c *ClipCache) providerCacheKey(provider, model, voiceID, text string) string {
	if model == "" {
		model = "eleven_v3"
	}
	if provider == "elevenlabs" {
		sum := sha256.Sum256([]byte(model + "\x00" + voiceID + "\x00" + text))
		return hex.EncodeToString(sum[:12]) + ".wav"
	}
	sum := sha256.Sum256([]byte(provider + "\x00" + model + "\x00" + voiceID + "\x00" + text))
	return provider + "_" + hex.EncodeToString(sum[:12]) + ".wav"
}

// Load returns 16 kHz mono PCM samples for either a pre-recorded clipFile or synthesized text.
func (c *ClipCache) Load(ctx context.Context, clipFile, voice, text string) ([]int16, error) {
	if clipFile != "" {
		pcm, err := audio.ReadWAV(clipFile)
		if err != nil {
			return nil, fmt.Errorf("read clip %s: %w", clipFile, err)
		}
		if pcm.Rate != audio.Rate {
			pcm = audio.Resample(pcm, audio.Rate)
		}
		return pcm.Samples, nil
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return nil, err
	}
	elevenPath := filepath.Join(c.Dir, c.CacheKey(voice, text))
	openAIVoice := resolveOpenAIVoice(voice)
	openAIPath := filepath.Join(c.Dir, c.providerCacheKey("openai", "gpt-4o-mini-tts", openAIVoice, text))

	readCached := func(path string) ([]int16, bool) {
		pcm, err := audio.ReadWAV(path)
		if err != nil {
			return nil, false
		}
		if pcm.Rate != audio.Rate {
			pcm = audio.Resample(pcm, audio.Rate)
		}
		return trimSilence(pcm.Samples), true
	}

	if c.APIKey != "" || c.OpenAIKey == "" {
		if samples, ok := readCached(elevenPath); ok {
			return samples, nil
		}
	}
	if c.APIKey == "" {
		if samples, ok := readCached(openAIPath); ok {
			return samples, nil
		}
	}
	if c.APIKey == "" && c.OpenAIKey == "" {
		return nil, fmt.Errorf("clip not in cache (%s) and neither ELEVENLABS_API_KEY nor OPENAI_API_KEY is set for %q", elevenPath, text)
	}
	var samples []int16
	var err error
	targetPath := elevenPath
	if c.APIKey != "" {
		samples, err = c.synthesizeElevenLabs(ctx, resolveVoiceID(voice), text)
		if err != nil && c.OpenAIKey != "" {
			if cached, ok := readCached(openAIPath); ok {
				return cached, nil
			}
			samples, err = c.synthesizeOpenAI(ctx, openAIVoice, text)
			targetPath = openAIPath
		}
	} else {
		samples, err = c.synthesizeOpenAI(ctx, openAIVoice, text)
		targetPath = openAIPath
	}
	if err != nil {
		return nil, err
	}
	if err := audio.WriteWAV(targetPath, audio.PCM{Rate: audio.Rate, Samples: samples}); err != nil {
		return nil, fmt.Errorf("write cached clip %s: %w", targetPath, err)
	}
	return trimSilence(samples), nil
}

// trimSilence strips leading and trailing dead silence from synthesized TTS clips while
// keeping a 40 ms natural margin on each side so scenario pause_after_ms values reflect
// true acoustic pauses rather than unpredictable vendor trailing padding.
func trimSilence(samples []int16) []int16 {
	const (
		thresh = 0.008
		margin = 2 * FrameSamples // 40 ms at 16 kHz
	)
	if len(samples) <= 2*margin {
		return samples
	}
	firstLoud := -1
	lastLoud := -1
	for off := 0; off < len(samples); off += FrameSamples {
		end := min(off+FrameSamples, len(samples))
		if FrameRMS(samples[off:end]) > thresh {
			if firstLoud < 0 {
				firstLoud = off
			}
			lastLoud = end
		}
	}
	if firstLoud < 0 {
		return samples
	}
	start := max(firstLoud-margin, 0)
	stop := min(lastLoud+margin, len(samples))
	return samples[start:stop]
}

func (c *ClipCache) synthesizeOpenAI(ctx context.Context, voice, text string) ([]int16, error) {
	body, err := json.Marshal(map[string]string{
		"model":           "gpt-4o-mini-tts",
		"voice":           voice,
		"input":           text,
		"response_format": "pcm",
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.openai.com/v1/audio/speech", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.OpenAIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("openai synthesize %q: %w", text, ctx.Err())
		}
		return nil, fmt.Errorf("openai synthesize %q: http request failed", text)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("openai synthesize %q: HTTP status %d", text, resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("openai synthesize %q: failed to read audio response", text)
	}
	// OpenAI pcm format is 24 kHz signed 16-bit little-endian mono.
	pcm24 := audio.FromPCM16LE(raw, 24000)
	return audio.Resample(pcm24, audio.Rate).Samples, nil
}

func resolveOpenAIVoice(voice string) string {
	switch voice {
	case "caller_female":
		return "coral"
	case "bg_female":
		return "sage"
	case "bg_male":
		return "onyx"
	default:
		return "ash"
	}
}

func (c *ClipCache) synthesizeElevenLabs(ctx context.Context, voiceID, text string) ([]int16, error) {
	model := c.ModelID
	if model == "" {
		model = "eleven_v3"
	}
	body, err := json.Marshal(map[string]string{
		"text":     text,
		"model_id": model,
	})
	if err != nil {
		return nil, err
	}
	url := fmt.Sprintf("https://api.elevenlabs.io/v1/text-to-speech/%s?output_format=pcm_16000", voiceID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("xi-api-key", c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("elevenlabs synthesize %q: %w", text, ctx.Err())
		}
		return nil, fmt.Errorf("elevenlabs synthesize %q: http request failed", text)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("elevenlabs synthesize %q: HTTP status %d", text, resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("elevenlabs synthesize %q: failed to read audio response", text)
	}
	return audio.FromPCM16LE(raw, audio.Rate).Samples, nil
}

func resolveVoiceID(voice string) string {
	if voice == "" {
		return DefaultVoices["caller_male"]
	}
	if id, ok := DefaultVoices[voice]; ok {
		return id
	}
	return voice
}
