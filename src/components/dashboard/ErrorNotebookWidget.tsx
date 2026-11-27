'use client';

import React, { useEffect, useRef, useState } from 'react';
import { useErrorNotebookStore, ErrorItem } from '@/store/useErrorNotebookStore';
import { useSettingsStore } from '@/store/useSettingsStore';
import {
  AlertCircle,
  CheckCircle2,
  Trash2,
  RotateCcw,
  BookOpen,
  Sparkles,
  Check,
  X,
} from 'lucide-react';
import Link from 'next/link';

export const ErrorNotebookWidget: React.FC = () => {
  const { errors, recallError, removeError, clearAll } = useErrorNotebookStore();
  const { locale } = useSettingsStore();
  const ru = locale === 'ru';
  const [filter, setFilter] = useState<'all' | 'due' | 'unmastered' | 'mastered'>('unmastered');
  const [activeDrillId, setActiveDrillId] = useState<string | null>(null);
  const [drillAnswer, setDrillAnswer] = useState<string>('');
  const [drillFeedback, setDrillFeedback] = useState<{
    id: string;
    success: boolean;
    message: string;
  } | null>(null);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [confirmClearAll, setConfirmClearAll] = useState(false);
  const drillCloseTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (drillCloseTimerRef.current) clearTimeout(drillCloseTimerRef.current);
    };
  }, []);

  const isDueForReview = (item: ErrorItem) => {
    if (item.mastered) return false;
    if (!item.nextReviewAt) return true;
    return new Date(item.nextReviewAt).getTime() <= Date.now();
  };

  const filteredErrors = errors.filter((item) => {
    if (filter === 'due') return isDueForReview(item);
    if (filter === 'unmastered') return !item.mastered;
    if (filter === 'mastered') return item.mastered;
    return true;
  });

  const dueCount = errors.filter(isDueForReview).length;
  const activeCount = errors.filter((e) => !e.mastered).length;
  const masteredCount = errors.filter((e) => e.mastered).length;

  const handleStartDrill = (err: ErrorItem) => {
    if (drillCloseTimerRef.current) {
      clearTimeout(drillCloseTimerRef.current);
      drillCloseTimerRef.current = null;
    }
    setActiveDrillId(err.id);
    setDrillAnswer('');
    setDrillFeedback(null);
  };

  const handleCancelDrill = () => {
    if (drillCloseTimerRef.current) {
      clearTimeout(drillCloseTimerRef.current);
      drillCloseTimerRef.current = null;
    }
    setActiveDrillId(null);
    setDrillAnswer('');
    setDrillFeedback(null);
  };

  const handleCheckDrill = async (err: ErrorItem) => {
    if (!drillAnswer.trim() || isSubmitting) return;

    setIsSubmitting(true);
    try {
      const res = await recallError(err.id, drillAnswer);
      setDrillFeedback({
        id: err.id,
        success: res.success,
        message: res.message,
      });

      if (res.success && res.mastered) {
        if (drillCloseTimerRef.current) clearTimeout(drillCloseTimerRef.current);
        drillCloseTimerRef.current = setTimeout(() => {
          setActiveDrillId((current) => {
            if (current !== err.id) return current;
            setDrillFeedback(null);
            setDrillAnswer('');
            return null;
          });
        }, 2200);
      }
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <div id="errors" className="bg-[#0E1012] border border-neutral-800 rounded-3xl p-6 sm:p-7 space-y-5 shadow-xl">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <div className="w-10 h-10 rounded-2xl bg-amber-500/10 border border-amber-500/20 flex items-center justify-center text-amber-400 shrink-0">
            <AlertCircle className="w-5 h-5" />
          </div>
          <div>
            <div className="flex items-center gap-2 flex-wrap">
              <h2 className="text-base sm:text-lg font-bold text-white">{ru ? 'Тетрадь ошибок' : 'Error notebook'}</h2>
              {activeCount > 0 && (
                <span className="px-2 py-0.5 rounded-full text-[10px] font-black bg-amber-500/20 text-amber-300 border border-amber-500/30">
                  {activeCount} {ru ? 'на доработку' : 'to review'}
                </span>
              )}
              {masteredCount > 0 && (
                <span className="px-2 py-0.5 rounded-full text-[10px] font-bold bg-emerald-500/10 text-emerald-400 border border-emerald-500/20">
                  {masteredCount} {ru ? 'усвоено' : 'mastered'}
                </span>
              )}
            </div>
            <p className="text-xs text-neutral-400 mt-0.5">
              {ru ? 'Интервальное исправление: ошибка считается усвоенной только после 2 верных ответов подряд.' : 'Spaced correction: an error counts as mastered after two correct recalls in a row.'}
            </p>
          </div>
        </div>

        <div className="flex items-center gap-2">
          <div className="flex bg-neutral-900 border border-neutral-800 rounded-xl p-1 text-[11px] font-bold flex-wrap">
            <button
              onClick={() => setFilter('due')}
              className={`px-3 py-1 rounded-lg transition-all cursor-pointer ${
                filter === 'due'
                  ? 'bg-[#D2F544] text-[#0C2418]'
                  : 'text-neutral-400 hover:text-white'
              }`}
            >
              {ru ? 'На сегодня' : 'Due today'} ({dueCount})
            </button>
            <button
              onClick={() => setFilter('unmastered')}
              className={`px-3 py-1 rounded-lg transition-all cursor-pointer ${
                filter === 'unmastered'
                  ? 'bg-neutral-800 text-white'
                  : 'text-neutral-400 hover:text-white'
              }`}
            >
              {ru ? 'Активные' : 'Active'} ({activeCount})
            </button>
            <button
              onClick={() => setFilter('mastered')}
              className={`px-3 py-1 rounded-lg transition-all cursor-pointer ${
                filter === 'mastered'
                  ? 'bg-neutral-800 text-white'
                  : 'text-neutral-400 hover:text-white'
              }`}
            >
              {ru ? 'Усвоенные' : 'Mastered'} ({masteredCount})
            </button>
            <button
              onClick={() => setFilter('all')}
              className={`px-3 py-1 rounded-lg transition-all cursor-pointer ${
                filter === 'all'
                  ? 'bg-neutral-800 text-white'
                  : 'text-neutral-400 hover:text-white'
              }`}
            >
              {ru ? 'Все' : 'All'} ({errors.length})
            </button>
          </div>
          {errors.length > 0 && (
            confirmClearAll ? (
              <div className="inline-flex items-center gap-1.5">
                <button
                  onClick={() => {
                    setConfirmClearAll(false);
                    void clearAll();
                  }}
                  className="px-2 py-1 text-[11px] font-bold rounded-lg bg-red-600 text-white hover:bg-red-500 cursor-pointer"
                >
                  {ru ? 'Подтвердить' : 'Confirm'}
                </button>
                <button
                  onClick={() => setConfirmClearAll(false)}
                  className="px-2 py-1 text-[11px] font-bold rounded-lg bg-neutral-800 text-neutral-300 hover:text-white cursor-pointer"
                >
                  {ru ? 'Отмена' : 'Cancel'}
                </button>
              </div>
            ) : (
              <button
                onClick={() => setConfirmClearAll(true)}
                className="p-2 text-neutral-500 hover:text-red-400 transition-colors rounded-lg hover:bg-neutral-900 cursor-pointer"
                title={ru ? 'Очистить тетрадь' : 'Clear the notebook'}
              >
                <Trash2 className="w-4 h-4" />
              </button>
            )
          )}
        </div>
      </div>

      {filteredErrors.length === 0 ? (
        <div className="p-8 rounded-2xl bg-neutral-900/40 border border-neutral-800/80 text-center space-y-3">
          <div className="w-12 h-12 rounded-2xl bg-emerald-500/10 border border-emerald-500/20 text-emerald-400 mx-auto flex items-center justify-center">
            <CheckCircle2 className="w-6 h-6" />
          </div>
          <div>
            <p className="text-sm font-bold text-white">
              {filter === 'mastered' ? (ru ? 'Пока нет усвоенных ошибок' : 'No mastered errors yet') : (ru ? 'Активных ошибок нет!' : 'No active errors')}
            </p>
            <p className="text-xs text-neutral-400 mt-1 max-w-sm mx-auto">
              {filter === 'mastered'
                ? (ru ? 'Решите активные ошибки 2 раза подряд, чтобы перевести их в статус усвоенных.' : 'Solve active errors twice in a row to mark them as mastered.')
                : (ru ? 'Все сложные моменты отработаны, либо вы еще не проходили практические тренировки.' : 'Everything is reviewed, or you have not taken a practice drill yet.')}
            </p>
          </div>
          <div className="pt-1">
            <Link
              href="/practice"
              className="inline-flex items-center gap-2 px-4 py-2 rounded-xl bg-neutral-900 hover:bg-neutral-800 border border-neutral-700 text-xs font-bold text-white transition-all cursor-pointer"
            >
              <BookOpen className="w-3.5 h-3.5 text-[#D2F544]" />
              <span>{ru ? 'Перейти к тренажерам' : 'Open the drills'}</span>
            </Link>
          </div>
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3 max-h-[460px] overflow-y-auto pr-1 no-scrollbar">
          {filteredErrors.map((err) => {
            const isDrilling = activeDrillId === err.id;
            const feedback = drillFeedback?.id === err.id ? drillFeedback : null;

            return (
              <div
                key={err.id}
                className={`p-4 rounded-2xl border transition-all flex flex-col justify-between space-y-3 ${
                  err.mastered
                    ? 'bg-neutral-900/30 border-neutral-800/50 opacity-75'
                    : 'bg-neutral-900/80 border-neutral-800 hover:border-neutral-700'
                }`}
              >
                <div>
                  <div className="flex items-center justify-between text-[10px] font-bold uppercase tracking-wider mb-1.5">
                    <span className="text-amber-400 font-mono">
                      {err.type}
                      {err.skill ? ` · ${err.skill}` : ''}
                    </span>
                    <div className="flex items-center gap-2">
                      {err.nextReviewAt && !err.mastered && (
                        <span
                          className={`px-1.5 py-0.5 rounded border text-[9px] font-bold ${
                            isDueForReview(err)
                              ? 'bg-[#D2F544]/15 text-[#D2F544] border-[#D2F544]/35'
                              : 'bg-neutral-800 text-neutral-300 border-neutral-700'
                          }`}
                        >
                          {isDueForReview(err)
                            ? ru
                              ? 'Повтор сегодня'
                              : 'Due today'
                            : `${ru ? 'Повтор' : 'Next'}: ${new Date(err.nextReviewAt).toLocaleDateString(ru ? 'ru-RU' : 'en-US')}`}
                        </span>
                      )}
                      {err.intervalDays && err.intervalDays > 0 && (
                        <span className="text-neutral-500">
                          SM-2: {err.intervalDays}{ru ? 'д' : 'd'}
                        </span>
                      )}
                      <span className="text-neutral-500">
                        {ru ? 'Попыток' : 'Attempts'}: {err.attemptsCount}
                      </span>
                    </div>
                  </div>

                  <p className="text-xs font-semibold text-white line-clamp-2">{err.prompt}</p>

                  {/* Previous Answer Comparison */}
                  {!isDrilling && (
                    <div className="mt-2.5 space-y-1 text-xs">
                      <div className="flex items-center gap-1.5 text-red-400">
                        <span className="text-neutral-500 text-[10px]">{ru ? 'Ваш ответ' : 'Your answer'}:</span>
                        <span className="font-mono bg-red-950/40 px-1.5 py-0.5 rounded border border-red-900/40">
                          {err.userAnswer || '—'}
                        </span>
                      </div>
                      {err.explanation && (
                        <p className="text-[11px] text-neutral-400 italic pt-1">
                          {err.explanation}
                        </p>
                      )}
                    </div>
                  )}

                  {/* Active Recall Drill Area */}
                  {isDrilling && (
                    <div className="mt-3 p-3 rounded-xl bg-neutral-950 border border-neutral-800 space-y-2">
                      <div className="flex items-center justify-between text-[11px]">
                        <span className="text-[#D2F544] font-bold flex items-center gap-1">
                          <Sparkles className="w-3 h-3" />
                          {err.consecutiveSuccesses === 1
                            ? ru
                              ? 'Перенос в новый контекст'
                              : 'Transfer to new context'
                            : ru
                            ? 'Контрольный ввод по памяти'
                            : 'Recall from memory'}
                        </span>
                        <span className="text-neutral-400 text-[10px]">
                          {ru ? 'Прогресс' : 'Progress'}: {err.consecutiveSuccesses}/2
                        </span>
                      </div>

                      {err.consecutiveSuccesses === 1 && err.contextVariants && err.contextVariants[0]?.prompt && (
                        <div className="rounded-lg border border-[#D2F544]/30 bg-[#D2F544]/10 p-2 text-[11px] text-neutral-100 leading-relaxed">
                          {err.contextVariants[0].prompt}
                        </div>
                      )}

                      <div className="flex items-center gap-2">
                        <input
                          type="text"
                          value={drillAnswer}
                          onChange={(e) => setDrillAnswer(e.target.value)}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter') handleCheckDrill(err);
                          }}
                          placeholder={ru ? 'Введите правильный ответ...' : 'Type the correct answer...'}
                          className="flex-1 bg-neutral-900 border border-neutral-700 rounded-lg px-2.5 py-1.5 text-xs text-white placeholder-neutral-500 focus:outline-none focus:border-[#D2F544]"
                          autoFocus
                        />
                        <button
                          onClick={() => handleCheckDrill(err)}
                          disabled={!drillAnswer.trim() || isSubmitting}
                          className="px-3 py-1.5 bg-[#D2F544] hover:bg-[#c4f22c] disabled:opacity-40 text-[#0C2418] text-xs font-black rounded-lg transition-all cursor-pointer flex items-center gap-1"
                        >
                          <Check className="w-3 h-3" />
                          <span>{ru ? 'Проверить' : 'Check'}</span>
                        </button>
                        <button
                          onClick={handleCancelDrill}
                          className="p-1.5 text-neutral-500 hover:text-white rounded-lg hover:bg-neutral-800 cursor-pointer transition-colors"
                          title={ru ? 'Отмена' : 'Cancel'}
                        >
                          <X className="w-3.5 h-3.5" />
                        </button>
                      </div>

                      {feedback && (
                        <div
                          className={`p-2 rounded-lg text-[11px] font-semibold border ${
                            feedback.success
                              ? 'bg-emerald-950/60 border-emerald-800/80 text-emerald-300'
                              : 'bg-red-950/60 border-red-800/80 text-red-300'
                          }`}
                        >
                          {feedback.message}
                        </div>
                      )}
                    </div>
                  )}
                </div>

                {/* Footer Status & Actions */}
                <div className="flex items-center justify-between pt-2 border-t border-neutral-800/80 text-xs">
                  <div className="flex items-center gap-2">
                    {err.mastered ? (
                      <span className="text-emerald-400 text-[11px] font-bold flex items-center gap-1">
                        <CheckCircle2 className="w-3.5 h-3.5" />
                        <span>{ru ? 'Усвоено' : 'Mastered'} (2/2)</span>
                      </span>
                    ) : (
                      <div className="flex items-center gap-1.5">
                        <div className="flex items-center gap-1">
                          <span
                            className={`w-2 h-2 rounded-full ${
                              err.consecutiveSuccesses >= 1 ? 'bg-[#D2F544]' : 'bg-neutral-700'
                            }`}
                          />
                          <span
                            className={`w-2 h-2 rounded-full ${
                              err.consecutiveSuccesses >= 2 ? 'bg-[#D2F544]' : 'bg-neutral-700'
                            }`}
                          />
                        </div>
                        <span className="text-[10px] text-neutral-400 font-medium">
                          {err.consecutiveSuccesses}/2 {ru ? 'повторений' : 'recalls'}
                        </span>
                      </div>
                    )}
                  </div>

                  <div className="flex items-center gap-2">
                    {!isDrilling && (
                      <button
                        onClick={() => handleStartDrill(err)}
                        className="px-2.5 py-1 rounded-lg bg-neutral-800 hover:bg-neutral-700 text-white font-bold text-[11px] flex items-center gap-1.5 cursor-pointer transition-all"
                      >
                        <RotateCcw className="w-3 h-3 text-[#D2F544]" />
                        <span>{err.mastered ? (ru ? 'Повторить еще раз' : 'Review again') : (ru ? 'Отработать' : 'Practise')}</span>
                      </button>
                    )}
                    <button
                      onClick={() => removeError(err.id)}
                      className="text-neutral-500 hover:text-red-400 p-1 cursor-pointer transition-colors"
                      title={ru ? 'Удалить из тетради' : 'Remove from the notebook'}
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
