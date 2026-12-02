package ai

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// SpeechPause is one silence interval detected in the recorded answer.
type SpeechPause struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// SpeechMetrics are objective delivery measurements taken from the audio file.
// They describe how the answer was spoken, not what was said.
type SpeechMetrics struct {
	DurationSec            float64       `json:"durationSec"`
	SpeechRate             float64       `json:"speechRate"` // words per minute
	PauseRatio             float64       `json:"pauseRatio"`
	PauseCount             int           `json:"pauseCount"`
	FillerCount            int           `json:"fillerCount"`
	PronunciationStability float64       `json:"pronunciationStability"`
	Pauses                 []SpeechPause `json:"pauses"`
}

var (
	silenceStartRe = regexp.MustCompile(`silence_start: (-?\d+(?:\.\d+)?)`)
	silenceEndRe   = regexp.MustCompile(`silence_end: (\d+(?:\.\d+)?)`)
	rmsRe          = regexp.MustCompile(`RMS_level=(-?\d+(?:\.\d+)?)`)
	ptsTimeRe      = regexp.MustCompile(`pts_time:(\d+(?:\.\d+)?)`)
	fillerRe       = regexp.MustCompile(`\b(um|uh|erm|er|hmm|you know|i mean)\b`)
)

const (
	silenceThresholdDB = -35
	silenceMinDuration = 0.30
)

// AnalyzeSpeech measures pacing, pauses and delivery stability in a single
// ffmpeg pass. When ffprobe returns N/A on streaming WebM files, duration falls
// back to the decoded pts_time stream metadata from ffmpeg.
func AnalyzeSpeech(ctx context.Context, audioPath, transcript string) (*SpeechMetrics, error) {
	trimmedPath := strings.TrimSpace(audioPath)
	if trimmedPath == "" || strings.HasPrefix(trimmedPath, "-") || strings.Contains(trimmedPath, "://") {
		return nil, errors.New("audio analysis: invalid path")
	}
	absAudioPath, err := filepath.Abs(trimmedPath)
	if err != nil {
		return nil, fmt.Errorf("audio analysis: resolve path: %w", err)
	}
	info, err := os.Stat(absAudioPath)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("audio analysis: regular file required")
	}
	audioPath = absAudioPath
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, errors.New("audio analysis: ffmpeg is not installed")
	}

	var duration float64
	var probeErr error
	if ffprobe, err := exec.LookPath("ffprobe"); err == nil {
		duration, probeErr = probeDuration(ctx, ffprobe, audioPath)
	}

	output, ffErr := runSpeechFilterPass(ctx, ffmpeg, audioPath)
	if duration <= 0 {
		duration = parseDurationFromFilterOutput(output)
	}
	if duration <= 0 {
		if probeErr != nil {
			return nil, probeErr
		}
		if ffErr != nil {
			return nil, fmt.Errorf("audio analysis: ffmpeg failed: %w", ffErr)
		}
		return nil, errors.New("audio analysis: empty recording")
	}

	pauses := parsePauses(output, duration)
	pauseSeconds := 0.0
	for _, pause := range pauses {
		pauseSeconds += pause.End - pause.Start
	}

	words := len(strings.Fields(strings.TrimSpace(transcript)))
	metrics := &SpeechMetrics{
		DurationSec:            round2(duration),
		SpeechRate:             round1(float64(words) / duration * 60),
		PauseRatio:             round2(math.Min(1, pauseSeconds/duration)),
		PauseCount:             len(pauses),
		FillerCount:            len(fillerRe.FindAllStringIndex(strings.ToLower(transcript), -1)),
		PronunciationStability: round2(parseStability(output)),
		Pauses:                 pauses,
	}
	return metrics, nil
}

func probeDuration(ctx context.Context, ffprobe, audioPath string) (float64, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	output, err := exec.CommandContext(probeCtx, ffprobe,
		"-v", "error", "-protocol_whitelist", "file,pipe", "-show_entries", "format=duration", "-of", "csv=p=0", audioPath,
	).Output()
	if err != nil {
		return 0, fmt.Errorf("audio analysis: probe failed: %w", err)
	}
	raw := strings.TrimSpace(string(output))
	if raw == "" || strings.EqualFold(raw, "N/A") {
		return 0, errors.New("audio analysis: duration unavailable from ffprobe")
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0, errors.New("audio analysis: invalid duration")
	}
	return value, nil
}

func runSpeechFilterPass(ctx context.Context, ffmpeg, audioPath string) (string, error) {
	filter := fmt.Sprintf(
		"silencedetect=noise=%ddB:d=%.2f,astats=metadata=1:reset=1,ametadata=print:key=lavfi.astats.Overall.RMS_level",
		silenceThresholdDB, silenceMinDuration,
	)
	ffCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ffCtx, ffmpeg,
		"-hide_banner", "-nostats", "-protocol_whitelist", "file,pipe", "-t", "240", "-i", audioPath, "-af", filter, "-f", "null", "-",
	).CombinedOutput()
	return string(output), err
}

func parseDurationFromFilterOutput(text string) float64 {
	maxDur := 0.0
	for _, match := range ptsTimeRe.FindAllStringSubmatch(text, -1) {
		if v, err := strconv.ParseFloat(match[1], 64); err == nil && v > maxDur {
			maxDur = v
		}
	}
	for _, match := range silenceEndRe.FindAllStringSubmatch(text, -1) {
		if v, err := strconv.ParseFloat(match[1], 64); err == nil && v > maxDur {
			maxDur = v
		}
	}
	return maxDur
}

func parsePauses(text string, duration float64) []SpeechPause {
	starts := silenceStartRe.FindAllStringSubmatch(text, -1)
	ends := silenceEndRe.FindAllStringSubmatch(text, -1)
	pauses := make([]SpeechPause, 0, len(starts))
	for index, match := range starts {
		start, err := strconv.ParseFloat(match[1], 64)
		if err != nil {
			continue
		}
		if start < 0 {
			start = 0
		}
		end := duration
		if index < len(ends) {
			if parsed, err := strconv.ParseFloat(ends[index][1], 64); err == nil {
				end = parsed
			}
		}
		if end > duration {
			end = duration
		}
		if end-start < silenceMinDuration {
			continue
		}
		pauses = append(pauses, SpeechPause{Start: round2(start), End: round2(end)})
	}
	return pauses
}

// parseStability measures how even the voiced parts of the recording are.
// It is a delivery signal (energy consistency), not a phoneme-level
// pronunciation score: those require a reference pronunciation model.
func parseStability(text string) float64 {
	values := make([]float64, 0, 64)
	for _, match := range rmsRe.FindAllStringSubmatch(text, -1) {
		value, err := strconv.ParseFloat(match[1], 64)
		if err != nil || value < -70 || value > 0 {
			continue
		}
		values = append(values, value)
	}
	if len(values) < 2 {
		return 0
	}

	mean := 0.0
	for _, value := range values {
		mean += value
	}
	mean /= float64(len(values))
	variance := 0.0
	for _, value := range values {
		variance += (value - mean) * (value - mean)
	}
	stddev := math.Sqrt(variance / float64(len(values)))

	// 0 dB deviation is perfectly even; 8 dB of variation is audible instability.
	stability := 1 - stddev/8
	return math.Max(0, math.Min(1, stability))
}

func round2(value float64) float64 { return math.Round(value*100) / 100 }
func round1(value float64) float64 { return math.Round(value*10) / 10 }
