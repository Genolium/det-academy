'use client';

import React, { useMemo, useState } from 'react';
import Link from 'next/link';
import { DailyTask } from '@/lib/api';
import { CheckCircle2, Clock, ArrowRight, Play, Sparkles } from 'lucide-react';
import { useProgressStore } from '@/store/useProgressStore';

interface GuidedSessionRunnerProps {
  tasks: DailyTask[];
  todayBudgetMinutes: number;
  ru: boolean;
}

export const GuidedSessionRunner: React.FC<GuidedSessionRunnerProps> = ({
  tasks,
  todayBudgetMinutes,
  ru,
}) => {
  const completeDailyTask = useProgressStore((state) => state.completeDailyTask);
  const [markingId, setMarkingId] = useState<string | null>(null);

  const completedCount = useMemo(() => tasks.filter((t) => t.completed).length, [tasks]);
  const totalMinutesPlanned = useMemo(
    () => tasks.reduce((sum, task) => sum + (task.estimatedMinutes || 0), 0),
    [tasks]
  );
  const currentStep = useMemo(() => tasks.find((t) => !t.completed) || tasks[0], [tasks]);
  const progressPct = tasks.length > 0 ? Math.round((completedCount / tasks.length) * 100) : 0;

  if (!tasks || tasks.length === 0) return null;

  const handleMarkStepDone = async (taskId: string) => {
    setMarkingId(taskId);
    try {
      await completeDailyTask(taskId);
    } finally {
      setMarkingId(null);
    }
  };

  const allCompleted = completedCount === tasks.length;

  return (
    <div
      data-testid="guided-session-runner"
      className="mt-5 rounded-2xl border border-[#D2F544]/30 bg-gradient-to-br from-[#0E1612] via-[#0B0F10] to-[#0E1012] p-4 sm:p-5 space-y-4"
    >
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div className="space-y-1">
          <div className="flex items-center gap-2 text-[11px] font-black uppercase tracking-wider text-[#D2F544]">
            <Sparkles className="w-3.5 h-3.5" />
            <span>{ru ? 'Управляемая сессия дня' : 'Guided Daily Session'}</span>
          </div>
          <p className="text-sm font-bold text-white">
            {allCompleted
              ? ru
                ? 'Все шаги на сегодня выполнены'
                : 'All steps for today complete'
              : ru
              ? `Шаг ${Math.min(completedCount + 1, tasks.length)} из ${tasks.length}: ${currentStep.title}`
              : `Step ${Math.min(completedCount + 1, tasks.length)} of ${tasks.length}: ${currentStep.title}`}
          </p>
        </div>

        <div className="flex items-center gap-3 text-xs text-neutral-300 shrink-0">
          <span className="inline-flex items-center gap-1 rounded-full bg-neutral-900 border border-neutral-800 px-3 py-1">
            <Clock className="w-3.5 h-3.5 text-[#D2F544]" />
            <span>
              {totalMinutesPlanned} / {todayBudgetMinutes} {ru ? 'мин' : 'min'}
            </span>
          </span>
          <span className="font-black text-[#D2F544]">
            {completedCount}/{tasks.length}
          </span>
        </div>
      </div>

      {/* Progress bar */}
      <div className="h-1.5 w-full rounded-full bg-neutral-900 overflow-hidden">
        <div
          className="h-full bg-[#D2F544] transition-all duration-300"
          style={{ width: `${progressPct}%` }}
        />
      </div>

      {!allCompleted && currentStep && (
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-xl bg-neutral-950/80 border border-neutral-800/80 p-3.5">
          <div className="min-w-0 space-y-0.5">
            <p className="text-xs font-bold text-white">{currentStep.description}</p>
            <p className="text-[11px] text-neutral-400">
              {currentStep.reason}
              {currentStep.estimatedMinutes
                ? ` · ~${currentStep.estimatedMinutes} ${ru ? 'мин' : 'min'}`
                : ''}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2 shrink-0">
            <Link
              href={currentStep.actionUrl}
              className="inline-flex items-center gap-1.5 rounded-xl bg-[#D2F544] hover:bg-[#c4f22c] px-4 py-2 text-xs font-black text-[#0C2418] transition-colors"
            >
              <Play className="w-3.5 h-3.5 fill-current" />
              <span>{ru ? 'Начать шаг' : 'Start step'}</span>
              <ArrowRight className="w-3.5 h-3.5" />
            </Link>
            <button
              type="button"
              disabled={markingId === currentStep.id}
              onClick={() => void handleMarkStepDone(currentStep.id)}
              className="inline-flex items-center gap-1 rounded-xl border border-neutral-700 bg-neutral-900 hover:bg-neutral-800 px-3 py-2 text-xs font-bold text-neutral-200 disabled:opacity-50 cursor-pointer"
            >
              <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400" />
              <span>{markingId === currentStep.id ? '…' : ru ? 'Отметить готовым' : 'Mark done'}</span>
            </button>
          </div>
        </div>
      )}
    </div>
  );
};
