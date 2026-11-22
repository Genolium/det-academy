'use client';

import React, { useCallback, useEffect, useState } from 'react';
import Link from 'next/link';
import {
  api,
  CalibrationQueueItem,
  CalibrationReportResponse,
  CalibrationSkillMetrics,
} from '@/lib/api';
import { useAuthStore } from '@/store/useAuthStore';

type CalibrationTab = 'speaking' | 'writing' | 'report';

const RUBRIC_BANDS = [
  { score: 0, label: '0 — Empty' },
  { score: 1, label: '1 — A1/A2' },
  { score: 2, label: '2 — B1' },
  { score: 3, label: '3 — B2' },
  { score: 4, label: '4 — C1' },
  { score: 5, label: '5 — C2' },
] as const;

function MetricsPanel({ title, metrics }: { title: string; metrics: CalibrationSkillMetrics }) {
  return (
    <div className="rounded-2xl border border-neutral-800 bg-[#0E1012] p-5 space-y-4">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-black uppercase tracking-wider text-white">{title}</h3>
        {metrics.driftAlert ? (
          <span className="rounded-full bg-amber-500/20 border border-amber-500/40 px-2.5 py-0.5 text-[11px] font-bold text-amber-300">
            Drift alert
          </span>
        ) : (
          <span className="rounded-full bg-emerald-500/15 border border-emerald-500/30 px-2.5 py-0.5 text-[11px] font-bold text-emerald-300">
            Aligned
          </span>
        )}
      </div>

      <div className="grid grid-cols-2 sm:grid-cols-3 gap-3 text-xs">
        <div className="rounded-xl bg-neutral-900/70 p-3">
          <div className="text-neutral-400">Размечено</div>
          <div className="mt-1 text-lg font-black text-white">
            {metrics.reviewedCount}
            <span className="ml-1 text-[11px] font-normal text-neutral-500">
              (adj: {metrics.adjudicatedCount})
            </span>
          </div>
        </div>
        <div className="rounded-xl bg-neutral-900/70 p-3">
          <div className="text-neutral-400">Human–Model QWK</div>
          <div className="mt-1 text-lg font-black text-[#D2F544]">{metrics.humanModelQwk.toFixed(3)}</div>
        </div>
        <div className="rounded-xl bg-neutral-900/70 p-3">
          <div className="text-neutral-400">Human–Human QWK</div>
          <div className="mt-1 text-lg font-black text-white">{metrics.humanHumanQwk.toFixed(3)}</div>
        </div>
        <div className="rounded-xl bg-neutral-900/70 p-3">
          <div className="text-neutral-400">Pearson r</div>
          <div className="mt-1 text-base font-bold text-white">{metrics.pearsonR.toFixed(3)}</div>
        </div>
        <div className="rounded-xl bg-neutral-900/70 p-3">
          <div className="text-neutral-400">MAE (0–5)</div>
          <div className="mt-1 text-base font-bold text-white">{metrics.mae.toFixed(3)}</div>
        </div>
        <div className="rounded-xl bg-neutral-900/70 p-3">
          <div className="text-neutral-400">Mean Bias</div>
          <div className="mt-1 text-base font-bold text-white">
            {metrics.meanBias > 0 ? `+${metrics.meanBias.toFixed(3)}` : metrics.meanBias.toFixed(3)}
          </div>
        </div>
      </div>

      {metrics.driftSlices.length > 0 && (
        <div className="overflow-x-auto border-t border-neutral-800 pt-3">
          <table className="w-full text-left text-xs text-neutral-300">
            <thead>
              <tr className="text-neutral-500">
                <th className="pb-2 pr-3 font-semibold">Evaluator</th>
                <th className="pb-2 pr-3 font-semibold">Provider</th>
                <th className="pb-2 pr-3 font-semibold">N</th>
                <th className="pb-2 pr-3 font-semibold">QWK</th>
                <th className="pb-2 pr-3 font-semibold">MAE</th>
                <th className="pb-2 font-semibold">Bias</th>
              </tr>
            </thead>
            <tbody>
              {metrics.driftSlices.map((slice) => (
                <tr key={`${slice.evaluatorVersion}-${slice.provider}`} className="border-t border-neutral-900">
                  <td className="py-1.5 pr-3 font-mono text-[11px]">{slice.evaluatorVersion}</td>
                  <td className="py-1.5 pr-3">{slice.provider}</td>
                  <td className="py-1.5 pr-3">{slice.count}</td>
                  <td className="py-1.5 pr-3 font-bold text-[#D2F544]">{slice.humanModelQwk.toFixed(3)}</td>
                  <td className="py-1.5 pr-3">{slice.mae.toFixed(2)}</td>
                  <td className="py-1.5">{slice.meanBias > 0 ? `+${slice.meanBias.toFixed(2)}` : slice.meanBias.toFixed(2)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

export default function AdminCalibrationPage() {
  const { user, isAuthenticated, authChecked } = useAuthStore();
  const [tab, setTab] = useState<CalibrationTab>('speaking');
  const [items, setItems] = useState<CalibrationQueueItem[]>([]);
  const [report, setReport] = useState<CalibrationReportResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [submittingId, setSubmittingId] = useState<string | null>(null);
  const [draftScores, setDraftScores] = useState<Record<string, number>>({});
  const [draftNotes, setDraftNotes] = useState<Record<string, string>>({});
  const [draftAdjudications, setDraftAdjudications] = useState<Record<string, boolean>>({});
  const [blindMode, setBlindMode] = useState(true);

  const isAdmin = isAuthenticated && (user?.role === 'admin' || user?.role === 'superadmin');

  const loadTabData = useCallback(async () => {
    if (!isAdmin) return;
    setLoading(true);
    setError(null);
    try {
      if (tab === 'report') {
        const rep = await api.getAdminCalibrationReport();
        setReport(rep);
      } else {
        const res = await api.getAdminCalibrationQueue(tab, 50);
        setItems(res.items || []);
        const nextScores: Record<string, number> = {};
        for (const item of res.items || []) {
          if (typeof item.myScore === 'number') {
            nextScores[item.evaluationId] = item.myScore;
          }
        }
        setDraftScores((prev) => ({ ...nextScores, ...prev }));
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Ошибка загрузки калибровки');
    } finally {
      setLoading(false);
    }
  }, [isAdmin, tab]);

  useEffect(() => {
    void loadTabData();
  }, [loadTabData]);

  const handleSaveReview = async (evaluationId: string) => {
    const score = draftScores[evaluationId];
    if (typeof score !== 'number') {
      setError('Выберите балл по шкале 0–5 перед сохранением.');
      return;
    }
    setSubmittingId(evaluationId);
    setError(null);
    try {
      await api.submitAdminCalibrationReview({
        evaluationId,
        rubricScore: score,
        notes: draftNotes[evaluationId] || '',
        isAdjudication: Boolean(draftAdjudications[evaluationId]),
      });
      await loadTabData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Не удалось сохранить оценку');
    } finally {
      setSubmittingId(null);
    }
  };

  if (!authChecked) {
    return (
      <div className="min-h-[60vh] flex items-center justify-center" role="status" aria-live="polite">
        <div className="w-8 h-8 border-2 border-neutral-600 border-t-[#D2F544] rounded-full animate-spin" />
      </div>
    );
  }

  if (!isAdmin) {
    return (
      <div className="min-h-[60vh] flex items-center justify-center px-4">
        <div className="rounded-3xl border border-neutral-800 bg-[#0E1012] p-10 text-center text-white">
          <h1 className="text-xl font-black">Доступ только для администратора</h1>
          <Link href="/admin" className="mt-4 inline-block text-xs text-[#D2F544] underline">
            Перейти в панель управления
          </Link>
        </div>
      </div>
    );
  }

  return (
    <div className="min-h-screen bg-[#070809] text-white py-10 px-4 sm:px-6">
      <div className="max-w-6xl mx-auto space-y-6">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 border-b border-neutral-800 pb-6">
          <div>
            <p className="text-[11px] font-black uppercase tracking-[0.2em] text-[#D2F544]">
              Expert Calibration Portal
            </p>
            <h1 className="text-3xl font-black tracking-tight mt-1">
              Калибровка Speaking & Writing
            </h1>
            <p className="mt-1.5 text-xs text-neutral-400 max-w-2xl">
              Независимая экспертная разметка обезличенных ответов с активным согласием на калибровку,
              расчёт QWK и мониторинг дрейфа моделей.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {tab !== 'report' && (
              <button
                type="button"
                onClick={() => setBlindMode((prev) => !prev)}
                className="rounded-xl border border-neutral-700 bg-neutral-900 px-3 py-2 text-xs font-bold text-neutral-200 hover:bg-neutral-800 cursor-pointer"
              >
                {blindMode ? 'Слепой режим: ВКЛ' : 'Оценка модели: ПОКАЗАНА'}
              </button>
            )}
            <Link
              href="/admin"
              className="rounded-xl border border-neutral-700 bg-neutral-900 px-3.5 py-2 text-xs font-bold text-white hover:bg-neutral-800"
            >
              ← Назад в CRM
            </Link>
          </div>
        </div>

        {/* Segmented Control */}
        <div className="inline-flex rounded-xl bg-neutral-900 border border-neutral-800 p-1">
          {(
            [
              ['speaking', 'Speaking разметка'],
              ['writing', 'Writing разметка'],
              ['report', 'QWK и дрейф моделей'],
            ] as const
          ).map(([key, label]) => (
            <button
              key={key}
              type="button"
              onClick={() => setTab(key)}
              aria-pressed={tab === key}
              className={`rounded-lg px-4 py-2 text-xs font-bold transition-colors cursor-pointer ${
                tab === key
                  ? 'bg-[#D2F544] text-[#0C2418]'
                  : 'text-neutral-400 hover:text-white'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        {error && (
          <div className="rounded-2xl border border-red-800 bg-red-950/60 px-4 py-3 text-xs text-red-200">
            {error}
          </div>
        )}

        {loading ? (
          <div className="rounded-2xl border border-neutral-800 bg-[#0E1012] p-10 text-center text-xs text-neutral-400">
            Загрузка данных калибровки…
          </div>
        ) : tab === 'report' ? (
          report ? (
            <div className="space-y-4">
              <p className="text-xs text-neutral-400">{report.consentPolicyNote}</p>
              <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
                <MetricsPanel title="Speaking (Audio & Transcript)" metrics={report.speaking} />
                <MetricsPanel title="Writing (Essays & Photo)" metrics={report.writing} />
              </div>
              <MetricsPanel title="Overall Productive Calibration" metrics={report.overall} />
            </div>
          ) : null
        ) : items.length === 0 ? (
          <div className="rounded-2xl border border-neutral-800 bg-[#0E1012] p-10 text-center text-xs text-neutral-400">
            Нет завершённых ответов с активным согласием пользователей для вкладки «{tab}».
          </div>
        ) : (
          <div className="space-y-4">
            {items.map((item) => {
              const selectedScore = draftScores[item.evaluationId];
              return (
                <div
                  key={item.evaluationId}
                  className="rounded-2xl border border-neutral-800 bg-[#0E1012] p-5 space-y-4"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                    <div className="flex items-center gap-2">
                      <span className="rounded-full bg-neutral-800 px-2.5 py-0.5 font-mono text-[11px] text-[#D2F544]">
                        {item.questionType}
                      </span>
                      <span className="text-neutral-400">
                        Оценок экспертов: <strong className="text-white">{item.reviewCount}</strong>
                      </span>
                      {typeof item.adjudicatedScore === 'number' && (
                        <span className="rounded-full bg-emerald-500/20 px-2.5 py-0.5 text-[11px] font-bold text-emerald-300">
                          Adjudicated: {item.adjudicatedScore}/5
                        </span>
                      )}
                    </div>
                    {!blindMode && (
                      <div className="text-neutral-400">
                        Модель ({item.provider || 'rule'} {item.evaluatorVersion}):{' '}
                        <strong className="text-white">
                          {item.modelRubricScore}/5 ({Math.round(item.modelScore)})
                        </strong>
                      </div>
                    )}
                  </div>

                  {item.promptText && (
                    <div className="rounded-xl bg-neutral-900/70 border border-neutral-800/80 p-3 text-xs text-neutral-300">
                      <span className="font-bold text-neutral-400 mr-2">Задание:</span>
                      {item.promptText}
                    </div>
                  )}

                  {item.audioUrl && (
                    <audio controls preload="none" className="w-full max-w-md">
                      <source src={item.audioUrl} />
                    </audio>
                  )}

                  <div className="rounded-xl bg-black/40 border border-neutral-800 p-3.5 text-sm leading-relaxed text-neutral-100 whitespace-pre-wrap">
                    {item.responseText || 'Транскрипт или текст ответа отсутствует.'}
                  </div>

                  <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-3 pt-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      {RUBRIC_BANDS.map((band) => {
                        const active = selectedScore === band.score;
                        return (
                          <button
                            key={band.score}
                            type="button"
                            onClick={() =>
                              setDraftScores((prev) => ({ ...prev, [item.evaluationId]: band.score }))
                            }
                            aria-pressed={active}
                            className={`rounded-lg px-2.5 py-1.5 text-xs font-bold transition-colors cursor-pointer ${
                              active
                                ? 'bg-[#D2F544] text-[#0C2418]'
                                : 'bg-neutral-900 border border-neutral-800 text-neutral-300 hover:border-neutral-600'
                            }`}
                          >
                            {band.label}
                          </button>
                        );
                      })}
                    </div>

                    <div className="flex flex-wrap items-center gap-2.5">
                      <input
                        type="text"
                        placeholder="Комментарий эксперта (необязательно)"
                        value={draftNotes[item.evaluationId] || ''}
                        onChange={(e) =>
                          setDraftNotes((prev) => ({ ...prev, [item.evaluationId]: e.target.value }))
                        }
                        className="rounded-xl bg-neutral-900 border border-neutral-800 px-3 py-1.5 text-xs text-white placeholder-neutral-500 focus:outline-none focus:border-[#D2F544]"
                      />
                      <label className="flex items-center gap-1.5 text-xs text-neutral-300 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={Boolean(draftAdjudications[item.evaluationId])}
                          onChange={(e) =>
                            setDraftAdjudications((prev) => ({
                              ...prev,
                              [item.evaluationId]: e.target.checked,
                            }))
                          }
                          className="accent-[#D2F544]"
                        />
                        <span>Финальная адъюдикация</span>
                      </label>
                      <button
                        type="button"
                        disabled={submittingId === item.evaluationId}
                        onClick={() => void handleSaveReview(item.evaluationId)}
                        className="rounded-xl bg-[#D2F544] px-4 py-1.5 text-xs font-black text-[#0C2418] hover:bg-[#c2e534] disabled:opacity-50 cursor-pointer"
                      >
                        {submittingId === item.evaluationId ? 'Сохранение…' : 'Сохранить'}
                      </button>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
