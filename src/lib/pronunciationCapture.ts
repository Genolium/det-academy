/**
 * Browser glue for word-level pronunciation clarity analysis.
 *
 * Decodes the recorded answer with the Web Audio API, finds the intervals that
 * actually contain speech, trims the approximate recogniser timings to them and
 * measures every word. Returns `null` — never a fabricated result — when the
 * audio cannot be decoded or nothing could be measured.
 */

import {
  buildPronunciationReport,
  detectVoicedSegments,
  frameLevels,
  measureWindow,
  refineTimingsToSpeech,
  voicedThresholdFromLevels,
  type PronunciationReport,
  type PronunciationTimingSource,
  type WordAcousticFeatures,
  type WordTiming,
} from '@/lib/pronunciationAnalysis';

export interface CapturePronunciationOptions {
  durationSec: number;
  referenceText?: string;
  /** Prompt text offered for reference playback; never used for alignment. */
  playbackText?: string;
  timingSource?: PronunciationTimingSource;
}

type AudioContextConstructor = typeof AudioContext;

const DECODE_TIMEOUT_MS = 5000;

function resolveAudioContext(): AudioContextConstructor | null {
  if (typeof window === 'undefined') return null;
  const candidate =
    window.AudioContext ||
    (window as unknown as { webkitAudioContext?: AudioContextConstructor }).webkitAudioContext;
  return candidate ?? null;
}

export async function capturePronunciationReport(
  blob: Blob,
  words: WordTiming[],
  options: CapturePronunciationOptions
): Promise<PronunciationReport | null> {
  if (typeof window === 'undefined' || words.length === 0) return null;
  const AudioCtx = resolveAudioContext();
  if (!AudioCtx || blob.size === 0) return null;

  let context: AudioContext | null = null;
  try {
    context = new AudioCtx();
    const encoded = await blob.arrayBuffer();
    // Decoding runs before the upload; never let a pathological file block the
    // learner's answer. The report is optional.
    let decodeTimer: ReturnType<typeof setTimeout> | null = null;
    const buffer = await Promise.race([
      context.decodeAudioData(encoded.slice(0)),
      new Promise<never>((_, reject) => {
        decodeTimer = setTimeout(() => reject(new Error('decode timeout')), DECODE_TIMEOUT_MS);
      }),
    ]).finally(() => {
      if (decodeTimer !== null) clearTimeout(decodeTimer);
    });
    if (buffer.numberOfChannels === 0 || buffer.length === 0) return null;

    // Compute frame energy once and share across VAD and word measurement.
    const samples = buffer.getChannelData(0);
    const sampleRate = buffer.sampleRate;
    const levels = frameLevels(samples, sampleRate);
    const threshold = voicedThresholdFromLevels(levels);
    const segments = detectVoicedSegments(samples, sampleRate, {
      precomputedLevels: levels,
      thresholdDb: threshold,
    });
    const refined = refineTimingsToSpeech(words, segments);
    const features: Array<WordAcousticFeatures | null> = refined.map((word) =>
      measureWindow(samples, sampleRate, word.start, word.end, threshold)
    );

    const speechSeconds = segments.reduce(
      (total, segment) => total + (segment.end - segment.start),
      0
    );
    const durationSec =
      options.durationSec > 0
        ? Math.max(options.durationSec, buffer.duration)
        : buffer.duration;

    return buildPronunciationReport({
      words: refined,
      features,
      durationSec,
      timingSource: options.timingSource ?? 'asr-segment-arrivals',
      referenceText: options.referenceText,
      referencePlaybackText: options.playbackText,
      speechCoverage: durationSec > 0 ? Math.min(1, speechSeconds / durationSec) : 0,
    });
  } catch {
    return null;
  } finally {
    try {
      await context?.close();
    } catch {
      // Closing an already-closed context is harmless.
    }
  }
}
