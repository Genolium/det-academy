'use client';

import React, { useEffect, useState } from 'react';
import Link from 'next/link';
import {
  CalendarDays,
  Clock,
  ArrowRight,
  AlertCircle,
  BookOpen,
  Coffee,
  Target,
} from 'lucide-react';
import { api, WeeklyPlanResponse } from '@/lib/api';
import { useSettingsStore } from '@/store/useSettingsStore';
import { useAuthStore } from '@/store/useAuthStore';

const WEEKDAY_LABELS: Record<string, { ru: string; en: string }> = {
  mon: { ru: 'Пн', en: 'Mon' },
  tue: { ru: 'Вт', en: 'Tue' },
  wed: { ru: 'Ср', en: 'Wed' },
  thu: { ru: 'Чт', en: 'Thu' },
  fri: { ru: 'Пт', en: 'Fri' },
  sat: { ru: 'Сб', en: 'Sat' },
  sun: { ru: 'Вс', en: 'Sun' },
};

const SKILL_SHORT: Record<string, string> = {
  reading: 'Reading',
  listening: 'Listening',
  writing: 'Writing',
  speaking: 'Speaking',
};

export const WeeklyStudyPlanCard: React.FC = () => {
  const { locale } = useSettingsStore();
  const { isAuthenticated } = useAuthStore();
  const ru = locale === 'ru';

  const [plan, setPlan] = useState<WeeklyPlanResponse | null>(null);
  const [selectedIdx, setSelectedIdx] = useState(0);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    if (!isAuthenticated) return;
    let active = true;
    setLoading(true);
    api
      .getWeeklyStudyPlan()
      .then((res) => {
        if (active) setPlan(res);
      })
      .catch(() => {
        if (active) setPlan(null);
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [isAuthenticated]);

  if (loading) {
    return (
      <div className="bg-[#0E1012] border border-neutral-800 rounded-3xl p-6 h-56 animate-pulse" />
    );
  }

  if (!plan || !plan.configured || !plan.days || plan.days.length === 0) {
    return null;
  }

  const selectedDay = plan.days[selectedIdx] ?? plan.days[0];

  return (
    <section className="bg-[#0E1012] border border-neutral-800 rounded-3xl p-6 sm:p-7 space-y-5 shadow-xl">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <div className="w-10 h-10 rounded-2xl bg-sky-500/10 border border-sky-500/25 flex items-center justify-center text-sky-400 shrink-0">
            <CalendarDays className="w-5 h-5" />
          </div>
          <div>
            <h2 className="text-base sm:text-lg font-bold text-white">
              {ru ? 'Недельный учебный план (7 дней вперёд)' : '7-Day Forward Study Plan'}
            </h2>
            <p className="text-xs text-neutral-400 mt-0.5">
              {plan.startDate} — {plan.endDate} · {plan.timezone} ·{' '}
              {ru ? 'бюджет недели' : 'weekly budget'}:{' '}
              <strong className="text-white">{plan.weeklyBudgetMinutes}</strong> {ru ? 'мин' : 'min'}
            </p>
          </div>
        </div>

        <div className="flex items-center gap-2 text-xs">
          <span className="inline-flex items-center gap-1.5 px-3 py-1 rounded-xl bg-neutral-900 border border-neutral-800 text-neutral-300 font-bold">
            <Target className="w-3.5 h-3.5 text-[#D2F544]" />
            {ru ? 'Приоритет' : 'Focus'}: {SKILL_SHORT[plan.weakestSkill] || plan.weakestSkill}
          </span>
        </div>
      </div>

      {/* 7-day strip */}
      <div className="grid grid-cols-2 sm:grid-cols-4 lg:grid-cols-7 gap-2">
        {plan.days.map((day, idx) => {
          const isSelected = idx === selectedIdx;
          const label = WEEKDAY_LABELS[day.weekday]?.[ru ? 'ru' : 'en'] || day.weekday;
          const dayNum = day.date.slice(8, 10);
          return (
            <button
              key={day.date}
              type="button"
              onClick={() => setSelectedIdx(idx)}
              className={`p-3 rounded-2xl border text-left transition-all cursor-pointer flex flex-col justify-between gap-2 ${
                isSelected
                  ? 'bg-[#D2F544]/15 border-[#D2F544] shadow-md'
                  : day.isRestDay
                  ? 'bg-neutral-950/60 border-neutral-800/70 opacity-70 hover:opacity-100'
                  : 'bg-neutral-900/70 border-neutral-800 hover:border-neutral-700'
              }`}
            >
              <div className="flex items-center justify-between">
                <span className={`text-xs font-black ${isSelected ? 'text-[#D2F544]' : 'text-white'}`}>
                  {idx === 0 ? (ru ? 'Сегодня' : 'Today') : label}
                </span>
                <span className="text-[11px] font-mono text-neutral-500">{dayNum}</span>
              </div>

              {day.isRestDay ? (
                <div className="flex items-center gap-1 text-[11px] text-neutral-400">
                  <Coffee className="w-3 h-3" />
                  <span>{ru ? 'Отдых' : 'Rest'}</span>
                </div>
              ) : (
                <div className="space-y-1">
                  <div className="text-[11px] font-bold text-neutral-200 truncate">
                    {SKILL_SHORT[day.focusSkill] || day.focusSkill}
                  </div>
                  <div className="flex items-center justify-between text-[10px] text-neutral-400">
                    <span>{day.plannedMinutes} {ru ? 'мин' : 'm'}</span>
                    {(day.dueErrorsCount > 0 || day.dueSrsCount > 0) && (
                      <span className="text-amber-300 font-bold">
                        {day.dueErrorsCount + day.dueSrsCount} SRS
                      </span>
                    )}
                  </div>
                </div>
              )}
            </button>
          );
        })}
      </div>

      {/* Selected day detail */}
      <div className="p-4 rounded-2xl bg-neutral-900/60 border border-neutral-800 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-xs font-bold text-white">
            <span>{selectedDay.date}</span>
            <span className="text-neutral-600">•</span>
            <span className="text-neutral-400">
              {selectedDay.isRestDay
                ? ru
                  ? 'Запланированный день отдыха'
                  : 'Scheduled rest day'
                : `${ru ? 'План' : 'Planned'}: ${selectedDay.plannedMinutes} / ${selectedDay.budgetMinutes} ${ru ? 'мин' : 'min'}`}
            </span>
          </div>
          <div className="flex items-center gap-2 text-[11px]">
            {selectedDay.dueErrorsCount > 0 && (
              <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-amber-500/15 text-amber-300 border border-amber-500/30 font-bold">
                <AlertCircle className="w-3 h-3" />
                {selectedDay.dueErrorsCount} {ru ? 'ошиб.' : 'err'}
              </span>
            )}
            {selectedDay.dueSrsCount > 0 && (
              <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-sky-500/15 text-sky-300 border border-sky-500/30 font-bold">
                <BookOpen className="w-3 h-3" />
                {selectedDay.dueSrsCount} {ru ? 'карт.' : 'cards'}
              </span>
            )}
          </div>
        </div>

        {selectedDay.isRestDay || selectedDay.tasks.length === 0 ? (
          <p className="text-xs text-neutral-400">
            {ru
              ? 'На этот день учебная нагрузка не назначена. Вы можете изменить распределение минут по дням недели в настройках цели.'
              : 'No study blocks scheduled for this day. Adjust weekday minutes in your goal settings anytime.'}
          </p>
        ) : (
          <div className="grid grid-cols-1 md:grid-cols-2 gap-2.5">
            {selectedDay.tasks.map((task) => (
              <Link
                key={task.id}
                href={task.actionUrl}
                className="p-3 rounded-xl bg-neutral-950/70 border border-neutral-800 hover:border-[#D2F544]/50 transition-all flex items-center justify-between gap-3 group"
              >
                <div className="min-w-0">
                  <div className="text-xs font-bold text-white truncate group-hover:text-[#D2F544] transition-colors">
                    {task.title}
                  </div>
                  <div className="text-[11px] text-neutral-400 line-clamp-1 mt-0.5">
                    {task.reason || task.description}
                  </div>
                </div>
                <div className="flex items-center gap-2 shrink-0 text-[11px] text-neutral-400">
                  <span className="inline-flex items-center gap-1 font-mono">
                    <Clock className="w-3 h-3" />
                    {task.estimatedMinutes}m
                  </span>
                  <ArrowRight className="w-3.5 h-3.5 text-[#D2F544]" />
                </div>
              </Link>
            ))}
          </div>
        )}
      </div>
    </section>
  );
};
