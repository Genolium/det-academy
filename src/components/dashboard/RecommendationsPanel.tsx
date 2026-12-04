'use client';

import React, { useEffect, useState } from 'react';
import Link from 'next/link';
import {
  Sparkles,
  Brain,
  ArrowRight,
  Clock,
  RefreshCw,
  ShieldCheck,
  History,
  Layers,
  Info,
} from 'lucide-react';
import {
  api,
  RecommendationResponse,
  RecommendationLogItem,
} from '@/lib/api';
import { useSettingsStore } from '@/store/useSettingsStore';
import { useAuthStore } from '@/store/useAuthStore';

const SKILL_BADGE_STYLES: Record<string, string> = {
  reading: 'bg-sky-500/15 text-sky-300 border-sky-500/30',
  listening: 'bg-violet-500/15 text-violet-300 border-violet-500/30',
  writing: 'bg-amber-500/15 text-amber-300 border-amber-500/30',
  speaking: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30',
};

const SKILL_NAMES: Record<string, { ru: string; en: string }> = {
  reading: { ru: 'Чтение (Reading)', en: 'Reading' },
  listening: { ru: 'Аудирование (Listening)', en: 'Listening' },
  writing: { ru: 'Письмо (Writing)', en: 'Writing' },
  speaking: { ru: 'Говорение (Speaking)', en: 'Speaking' },
};

function modeLabel(mode: string, ru: boolean): { text: string; tone: string } {
  switch (mode) {
    case 'ml_embedded':
      return {
        text: ru ? 'ML-ранжирование (GBDT)' : 'ML Ranking (GBDT)',
        tone: 'bg-[#D2F544]/15 text-[#D2F544] border-[#D2F544]/35',
      };
    case 'ml_http':
      return {
        text: ru ? 'ML-сервис (HTTP GBDT)' : 'ML Service (HTTP GBDT)',
        tone: 'bg-[#D2F544]/15 text-[#D2F544] border-[#D2F544]/35',
      };
    case 'baseline_cold_start':
      return {
        text: ru ? 'Базовый режим (холодный старт)' : 'Baseline (Cold Start)',
        tone: 'bg-sky-500/15 text-sky-300 border-sky-500/30',
      };
    case 'baseline_ab':
      return {
        text: ru ? 'A/B контроль (Baseline)' : 'A/B Control (Baseline)',
        tone: 'bg-violet-500/15 text-violet-300 border-violet-500/30',
      };
    case 'baseline_requested':
      return {
        text: ru ? 'Базовый алгоритм (сравнение)' : 'Baseline (Comparison)',
        tone: 'bg-neutral-800 text-neutral-300 border-neutral-700',
      };
    default:
      return {
        text: ru ? 'Базовый алгоритм (резерв)' : 'Baseline (Fallback)',
        tone: 'bg-amber-500/15 text-amber-300 border-amber-500/30',
      };
  }
}

export const RecommendationsPanel: React.FC<{ variant?: 'dark' | 'light' }> = ({
  variant = 'dark',
}) => {
  const { locale } = useSettingsStore();
  const { isAuthenticated } = useAuthStore();
  const ru = locale === 'ru';

  const [requestedMode, setRequestedMode] = useState<'auto' | 'baseline'>('auto');
  const [data, setData] = useState<RecommendationResponse | null>(null);
  const [history, setHistory] = useState<RecommendationLogItem[]>([]);
  const [showHistory, setShowHistory] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const loadRecommendations = async (mode: 'auto' | 'baseline') => {
    setLoading(true);
    setError(null);
    try {
      const res = await api.getRecommendations(10, mode);
      setData(res);
    } catch {
      setError(
        ru
          ? 'Не удалось загрузить персональные рекомендации упражнений.'
          : 'Could not load personalized exercise recommendations.'
      );
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (!isAuthenticated) return;
    void loadRecommendations(requestedMode);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isAuthenticated, requestedMode]);

  const handleToggleHistory = async () => {
    const next = !showHistory;
    setShowHistory(next);
    if (next && history.length === 0) {
      try {
        const res = await api.getRecommendationHistory(8);
        setHistory(res.items || []);
      } catch {}
    }
  };

  const isLight = variant === 'light';
  const cardCls = isLight
    ? 'bg-white border border-neutral-200 rounded-3xl p-6 sm:p-7 space-y-5 shadow-sm'
    : 'bg-[#0E1012] border border-neutral-800 rounded-3xl p-6 sm:p-7 space-y-5 shadow-xl';
  const titleCls = isLight ? 'text-[#0E1012]' : 'text-white';
  const subCls = isLight ? 'text-neutral-600' : 'text-neutral-400';
  const itemCls = isLight
    ? 'bg-neutral-50 border-neutral-200 hover:border-neutral-300'
    : 'bg-neutral-900/75 border-neutral-800 hover:border-neutral-700';

  const badge = data ? modeLabel(data.mode, ru) : null;

  return (
    <section id="ml-recommendations" className={cardCls}>
      <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-4">
        <div className="flex items-start gap-3">
          <div className="w-10 h-10 rounded-2xl bg-[#D2F544]/15 border border-[#D2F544]/30 flex items-center justify-center text-[#D2F544] shrink-0">
            <Brain className="w-5 h-5" />
          </div>
          <div>
            <div className="flex items-center gap-2 flex-wrap">
              <h2 className={`text-base sm:text-lg font-bold ${titleCls}`}>
                {ru ? 'Топ-10 персональных упражнений' : 'Top-10 Personalized Exercises'}
              </h2>
              {badge && (
                <span className={`px-2.5 py-0.5 rounded-full text-[10px] font-black border ${badge.tone}`}>
                  {badge.text}
                </span>
              )}
              {data?.algorithmVersion && (
                <span className="px-2 py-0.5 rounded-full text-[10px] font-mono bg-neutral-900 text-neutral-400 border border-neutral-800">
                  {data.algorithmVersion}
                </span>
              )}
            </div>
            <p className={`text-xs mt-0.5 ${subCls}`}>
              {ru
                ? 'Ранжирование до 10 заданий по 12 учебным признакам (IRT, интервальные ошибки, отставание от цели, бюджет времени).'
                : 'Up to 10 exercises ranked using 12 learning features (IRT, spaced errors, target gap, daily time budget).'}
            </p>
          </div>
        </div>

        <div className="flex items-center gap-2 flex-wrap">
          <div className="flex bg-neutral-900 border border-neutral-800 rounded-xl p-1 text-[11px] font-bold">
            <button
              type="button"
              onClick={() => setRequestedMode('auto')}
              className={`px-3 py-1 rounded-lg transition-all cursor-pointer ${
                requestedMode === 'auto'
                  ? 'bg-[#D2F544] text-[#0C2418]'
                  : 'text-neutral-400 hover:text-white'
              }`}
            >
              {ru ? 'Авто (ML)' : 'Auto (ML)'}
            </button>
            <button
              type="button"
              onClick={() => setRequestedMode('baseline')}
              className={`px-3 py-1 rounded-lg transition-all cursor-pointer ${
                requestedMode === 'baseline'
                  ? 'bg-neutral-800 text-white'
                  : 'text-neutral-400 hover:text-white'
              }`}
            >
              {ru ? 'Базовый' : 'Baseline'}
            </button>
          </div>
          <button
            type="button"
            onClick={() => void handleToggleHistory()}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-neutral-900 hover:bg-neutral-800 border border-neutral-800 text-[11px] font-bold text-neutral-300 cursor-pointer transition-all"
          >
            <History className="w-3.5 h-3.5" />
            <span>{ru ? 'Лог выдач' : 'History'}</span>
          </button>
          <button
            type="button"
            onClick={() => void loadRecommendations(requestedMode)}
            disabled={loading}
            className="p-2 rounded-xl bg-neutral-900 hover:bg-neutral-800 border border-neutral-800 text-neutral-400 hover:text-white cursor-pointer transition-colors disabled:opacity-40"
            title={ru ? 'Обновить рекомендации' : 'Refresh recommendations'}
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {/* Cold start notice */}
      {data?.isColdStart && (
        <div className="flex items-start gap-2.5 p-3.5 rounded-2xl bg-sky-500/10 border border-sky-500/25 text-xs text-sky-200">
          <Info className="w-4 h-4 text-sky-400 shrink-0 mt-0.5" />
          <div>
            <span className="font-bold">
              {ru ? 'Активен базовый алгоритм (холодный старт): ' : 'Baseline active (cold start): '}
            </span>
            {ru
              ? `накоплено ${data.historyCount} из ${data.coldStartThreshold} учебных событий. После ${data.coldStartThreshold} событий автоматически включится ML-модель GBDT.`
              : `${data.historyCount} of ${data.coldStartThreshold} learning events recorded. ML GBDT ranking activates automatically at ${data.coldStartThreshold} events.`}
          </div>
        </div>
      )}

      {error && (
        <div className="p-4 rounded-2xl bg-rose-500/10 border border-rose-500/30 text-xs text-rose-300">
          {error}
        </div>
      )}

      {loading && !data ? (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
          {[1, 2, 3, 4].map((i) => (
            <div key={i} className="h-28 rounded-2xl bg-neutral-900/60 border border-neutral-800 animate-pulse" />
          ))}
        </div>
      ) : data && data.items.length > 0 ? (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
          {data.items.map((item) => {
            const skillStyle = SKILL_BADGE_STYLES[item.skill] || SKILL_BADGE_STYLES.reading;
            const skillText = SKILL_NAMES[item.skill]?.[ru ? 'ru' : 'en'] || item.skill;
            return (
              <div
                key={`${item.rank}-${item.questionId}`}
                className={`p-4 rounded-2xl border transition-all flex flex-col justify-between gap-3 ${itemCls}`}
              >
                <div className="space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 min-w-0">
                      <span className="w-6 h-6 rounded-lg bg-[#D2F544] text-[#0C2418] text-xs font-black flex items-center justify-center shrink-0">
                        {item.rank}
                      </span>
                      <span className={`text-sm font-bold truncate ${titleCls}`}>
                        {item.title}
                      </span>
                    </div>
                    <span className={`px-2 py-0.5 rounded-full text-[10px] font-bold border shrink-0 ${skillStyle}`}>
                      {skillText}
                    </span>
                  </div>

                  <p className={`text-xs leading-relaxed ${subCls}`}>{item.reason}</p>

                  {item.topSignals && item.topSignals.length > 0 && (
                    <div className="flex flex-wrap gap-1.5">
                      {item.topSignals.map((sig) => (
                        <span
                          key={sig}
                          className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-neutral-950/70 border border-neutral-800 text-[10px] font-medium text-neutral-300"
                        >
                          <Sparkles className="w-2.5 h-2.5 text-[#D2F544]" />
                          {sig}
                        </span>
                      ))}
                    </div>
                  )}
                </div>

                <div className="flex items-center justify-between pt-2 border-t border-neutral-800/70 text-[11px]">
                  <div className="flex items-center gap-3 text-neutral-400">
                    <span className="inline-flex items-center gap-1">
                      <Clock className="w-3 h-3" />
                      {item.estimatedMinutes} {ru ? 'мин' : 'min'}
                    </span>
                    <span className="inline-flex items-center gap-1 font-mono">
                      <Layers className="w-3 h-3" />
                      {item.difficultyBand || 'B2'}
                    </span>
                    <span className="inline-flex items-center gap-1 font-mono text-[#D2F544]">
                      <ShieldCheck className="w-3 h-3" />
                      {Math.round(item.score * 100)}%
                    </span>
                  </div>

                  <Link
                    href={item.actionUrl}
                    onClick={() => {
                      if (data?.recommendationLogId) {
                        void api.recordRecommendationClick({
                          recommendationLogId: data.recommendationLogId,
                          questionId: item.questionId,
                          rank: item.rank,
                        }).catch(() => {});
                      }
                    }}
                    className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-[#D2F544] hover:bg-[#c4f22c] text-[#0C2418] font-black text-[11px] transition-all"
                  >
                    <span>{ru ? 'Начать' : 'Start'}</span>
                    <ArrowRight className="w-3 h-3" />
                  </Link>
                </div>
              </div>
            );
          })}
        </div>
      ) : (
        <div className="p-6 rounded-2xl bg-neutral-900/40 border border-neutral-800 text-center text-xs text-neutral-400">
          {ru
            ? 'Пока нет активных заданий для ранжирования.'
            : 'No active exercises available to rank yet.'}
        </div>
      )}

      {showHistory && (
        <div className="pt-3 border-t border-neutral-800 space-y-2">
          <h3 className={`text-xs font-bold uppercase tracking-wider ${subCls}`}>
            {ru ? 'Журнал выданных рекомендаций' : 'Logged Recommendation History'}
          </h3>
          {history.length === 0 ? (
            <p className="text-xs text-neutral-500">
              {ru ? 'История выдач пока пуста.' : 'No logged recommendations yet.'}
            </p>
          ) : (
            <div className="space-y-1.5 max-h-44 overflow-y-auto pr-1">
              {history.map((entry) => (
                <div
                  key={entry.id}
                  className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 rounded-xl bg-neutral-900/60 border border-neutral-800 text-[11px]"
                >
                  <div className="flex items-center gap-2">
                    <span className="font-mono text-neutral-300">{entry.algorithmVersion}</span>
                    <span className="px-2 py-0.5 rounded-md bg-neutral-800 text-neutral-400 text-[10px]">
                      {entry.mode}
                    </span>
                    <span className="text-neutral-500">
                      {entry.recommendedItems?.length ?? 0} {ru ? 'упр.' : 'items'}
                    </span>
                  </div>
                  <span className="text-neutral-500 font-mono">
                    {new Date(entry.createdAt).toLocaleString(ru ? 'ru-RU' : 'en-US')}
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </section>
  );
};
