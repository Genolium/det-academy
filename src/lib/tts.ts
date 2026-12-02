/**
 * Server-side speech synthesis.
 *
 * When NEXT_PUBLIC_TTS_PROVIDER=server the app asks the backend for an audio
 * file. The backend synthesises it once and keeps it forever, so repeated
 * plays are instant and free. Any failure falls back to the browser voice.
 */
const SERVER_TTS = process.env.NEXT_PUBLIC_TTS_PROVIDER === 'server';

let currentAudio: HTMLAudioElement | null = null;
let currentUrl: string | null = null;
let currentFetchAbort: AbortController | null = null;
let abortCurrentPlayback: (() => void) | null = null;
let playbackGeneration = 0;

export type ServerTTSOutcome = 'played' | 'aborted' | 'failed';

export function isServerTTSEnabled(): boolean {
  if (typeof window === 'undefined') return false;
  return SERVER_TTS;
}

function releaseCurrent(): void {
  if (currentFetchAbort) {
    currentFetchAbort.abort();
    currentFetchAbort = null;
  }
  const abortFn = abortCurrentPlayback;
  abortCurrentPlayback = null;
  if (abortFn) abortFn();
  if (currentAudio) {
    currentAudio.pause();
    currentAudio.src = '';
    currentAudio = null;
  }
  if (currentUrl) {
    URL.revokeObjectURL(currentUrl);
    currentUrl = null;
  }
}

/** Stops any speech started through the server voice. */
export function stopServerTTS(): void {
  playbackGeneration += 1;
  releaseCurrent();
}

/**
 * Plays synthesised speech and resolves when playback finishes.
 * Distinguishes cancellation ('aborted') from playback errors ('failed') so callers
 * do not spawn overlapping browser speech synthesis after being cancelled.
 */
export async function playServerTTS(text: string, rate: number = 0.92): Promise<ServerTTSOutcome> {
  if (typeof window === 'undefined' || !SERVER_TTS || !text.trim()) return 'failed';

  const generation = ++playbackGeneration;
  releaseCurrent();

  const controller = new AbortController();
  currentFetchAbort = controller;
  const fetchTimeout = window.setTimeout(() => controller.abort(), 8_000);

  try {
    const response = await fetch(`/api/v1/tts?text=${encodeURIComponent(text)}`, {
      cache: 'force-cache',
      signal: controller.signal,
    });
    window.clearTimeout(fetchTimeout);
    if (currentFetchAbort === controller) currentFetchAbort = null;
    if (generation !== playbackGeneration) return 'aborted';
    if (!response.ok) return 'failed';
    const blob = await response.blob();
    if (generation !== playbackGeneration) return 'aborted';
    if (blob.size === 0) return 'failed';

    const url = URL.createObjectURL(blob);
    const audio = new Audio(url);
    const tempo = Math.min(1.2, Math.max(0.6, rate));
    audio.playbackRate = tempo;
    audio.defaultPlaybackRate = tempo;
    audio.preservesPitch = true;

    currentAudio = audio;
    currentUrl = url;

    return await new Promise<ServerTTSOutcome>((resolve) => {
      let settled = false;
      const finish = (outcome: ServerTTSOutcome) => {
        if (settled) return;
        settled = true;
        abortCurrentPlayback = null;
        audio.removeEventListener('ended', onEnded);
        audio.removeEventListener('error', onError);
        if (currentAudio === audio) {
          currentAudio.pause();
          currentAudio.src = '';
          currentAudio = null;
          if (currentUrl) {
            URL.revokeObjectURL(currentUrl);
            currentUrl = null;
          }
        }
        resolve(outcome);
      };
      const onEnded = () => finish('played');
      const onError = () => finish(generation !== playbackGeneration ? 'aborted' : 'failed');
      abortCurrentPlayback = () => finish('aborted');
      audio.addEventListener('ended', onEnded);
      audio.addEventListener('error', onError);

      if (generation !== playbackGeneration) {
        finish('aborted');
        return;
      }
      void audio.play().catch(() => finish(generation !== playbackGeneration ? 'aborted' : 'failed'));
    });
  } catch {
    window.clearTimeout(fetchTimeout);
    if (currentFetchAbort === controller) currentFetchAbort = null;
    return generation !== playbackGeneration ? 'aborted' : 'failed';
  }
}
