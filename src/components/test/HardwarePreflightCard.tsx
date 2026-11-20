'use client';

import React, { useEffect, useState } from 'react';
import { Mic, Volume2, Wifi, ShieldAlert, CheckCircle2, AlertTriangle, Loader2 } from 'lucide-react';
import { useSettingsStore } from '@/store/useSettingsStore';

type CheckState = 'idle' | 'running' | 'ok' | 'error';

export const HardwarePreflightCard: React.FC = () => {
  const locale = useSettingsStore((state) => state.locale);
  const ru = locale === 'ru';

  const [checking, setChecking] = useState(false);
  const [micState, setMicState] = useState<CheckState>('idle');
  const [audioState, setAudioState] = useState<CheckState>('idle');
  const [netState, setNetState] = useState<CheckState>('idle');
  const [rttMs, setRttMs] = useState<number | null>(null);
  const [strictProctor, setStrictProctor] = useState(false);

  useEffect(() => {
    if (typeof window === 'undefined') return;
    try {
      setStrictProctor(localStorage.getItem('det_strict_proctoring') === 'true');
    } catch {}
  }, []);

  const toggleStrictProctor = () => {
    const next = !strictProctor;
    setStrictProctor(next);
    if (typeof window !== 'undefined') {
      try {
        localStorage.setItem('det_strict_proctoring', next ? 'true' : 'false');
      } catch {}
    }
  };

  const runPreflight = async () => {
    setChecking(true);
    setMicState('running');
    setAudioState('running');
    setNetState('running');

    // 1. Network RTT to backend health endpoint
    try {
      const started = performance.now();
      const apiBase = process.env.NEXT_PUBLIC_API_URL || '';
      const res = await fetch(`${apiBase}/api/v1/health`, { cache: 'no-store' });
      const elapsed = Math.round(performance.now() - started);
      setRttMs(elapsed);
      setNetState(res.ok ? 'ok' : 'error');
    } catch {
      setRttMs(null);
      setNetState('error');
    }

    // 2. Web Audio playback capability chime
    try {
      const AudioCtx = window.AudioContext || (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext;
      if (AudioCtx) {
        const ctx = new AudioCtx();
        const osc = ctx.createOscillator();
        const gain = ctx.createGain();
        osc.frequency.value = 523.25;
        gain.gain.value = 0.03;
        osc.connect(gain);
        gain.connect(ctx.destination);
        osc.start();
        osc.stop(ctx.currentTime + 0.14);
        setTimeout(() => {
          void ctx.close().catch(() => {});
        }, 220);
        setAudioState('ok');
      } else {
        setAudioState('error');
      }
    } catch {
      setAudioState('error');
    }

    // 3. Microphone availability & permission check (release immediately)
    try {
      if (navigator.mediaDevices?.getUserMedia) {
        const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
        for (const track of stream.getTracks()) {
          track.stop();
        }
        setMicState('ok');
      } else {
        setMicState('error');
      }
    } catch {
      setMicState('error');
    }

    setChecking(false);
    if (typeof window !== 'undefined') {
      try {
        localStorage.setItem('det_preflight_passed_at', String(Date.now()));
      } catch {}
    }
  };

  const renderBadge = (state: CheckState, okText: string, errText: string) => {
    if (state === 'idle') return <span className="text-neutral-300">{ru ? 'не проверялось' : 'not checked'}</span>;
    if (state === 'running') return <Loader2 className="w-3.5 h-3.5 animate-spin text-[#D2F544]" />;
    if (state === 'ok') {
      return (
        <span className="inline-flex items-center gap-1 text-emerald-400 font-bold">
          <CheckCircle2 className="w-3.5 h-3.5" /> {okText}
        </span>
      );
    }
    return (
      <span className="inline-flex items-center gap-1 text-amber-400 font-bold">
        <AlertTriangle className="w-3.5 h-3.5" /> {errText}
      </span>
    );
  };

  return (
    <div className="mb-8 rounded-3xl border border-neutral-200 bg-white/90 p-5 sm:p-6 shadow-sm space-y-4">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <h2 className="text-sm sm:text-base font-black text-[#0E1012]">
            {ru ? 'Предэкзаменационная проверка оборудования' : 'Pre-Exam Hardware & Network Preflight'}
          </h2>
          <p className="text-xs text-neutral-600 mt-0.5">
            {ru
              ? 'Проверьте микрофон, динамики и стабильность соединения перед началом таймера.'
              : 'Verify microphone, audio output, and network latency before timers start.'}
          </p>
        </div>
        <button
          type="button"
          onClick={() => void runPreflight()}
          disabled={checking}
          className="rounded-xl bg-[#0E1012] hover:bg-neutral-800 text-[#D2F544] px-4 py-2 text-xs font-black transition-colors disabled:opacity-50 cursor-pointer shrink-0"
        >
          {checking
            ? ru
              ? 'Проверка…'
              : 'Checking…'
            : ru
            ? 'Проверить микрофон и сеть'
            : 'Run hardware check'}
        </button>
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 text-xs">
        <div className="rounded-2xl bg-[#0E1012] text-white px-4 py-3 flex items-center justify-between">
          <span className="inline-flex items-center gap-2 text-neutral-300">
            <Mic className="w-4 h-4 text-[#D2F544]" />
            {ru ? 'Микрофон' : 'Microphone'}
          </span>
          {renderBadge(micState, ru ? 'Готов' : 'Ready', ru ? 'Нет доступа' : 'Blocked')}
        </div>
        <div className="rounded-2xl bg-[#0E1012] text-white px-4 py-3 flex items-center justify-between">
          <span className="inline-flex items-center gap-2 text-neutral-300">
            <Volume2 className="w-4 h-4 text-[#D2F544]" />
            {ru ? 'Динамики' : 'Audio Out'}
          </span>
          {renderBadge(audioState, ru ? 'ОК' : 'OK', ru ? 'Ошибка' : 'Error')}
        </div>
        <div className="rounded-2xl bg-[#0E1012] text-white px-4 py-3 flex items-center justify-between">
          <span className="inline-flex items-center gap-2 text-neutral-300">
            <Wifi className="w-4 h-4 text-[#D2F544]" />
            {ru ? 'Сеть' : 'Network'}
          </span>
          {renderBadge(
            netState,
            rttMs !== null ? `${rttMs} ms` : 'OK',
            ru ? 'Офлайн' : 'Offline'
          )}
        </div>
      </div>

      <label className="flex items-start gap-3 rounded-2xl border border-neutral-200 bg-neutral-50 px-4 py-3 cursor-pointer">
        <input
          type="checkbox"
          checked={strictProctor}
          onChange={toggleStrictProctor}
          className="mt-0.5 accent-[#0C2418]"
        />
        <div className="text-xs">
          <div className="font-bold text-[#0E1012] flex items-center gap-1.5">
            <ShieldAlert className="w-3.5 h-3.5 text-amber-600" />
            <span>
              {ru
                ? 'Симуляция строгого прокторинга DET'
                : 'Strict DET Proctoring Simulation'}
            </span>
          </div>
          <p className="text-neutral-500 mt-0.5">
            {ru
              ? 'Отслеживает переключение вкладок и потерю фокуса окна как на официальном экзамене.'
              : 'Tracks tab switches and window focus losses with live exam-style warnings.'}
          </p>
        </div>
      </label>
    </div>
  );
};
