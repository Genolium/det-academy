'use client';

import React, { useEffect, useState } from 'react';
import { api, StudentCohortView } from '@/lib/api';
import { useSettingsStore } from '@/store/useSettingsStore';
import { Users, Calendar, MessageSquare, CheckCircle2 } from 'lucide-react';

export const StudentCohortsWidget: React.FC = () => {
  const locale = useSettingsStore((s) => s.locale);
  const ru = locale === 'ru';
  const [cohorts, setCohorts] = useState<StudentCohortView[]>([]);
  const [joinCode, setJoinCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = async () => {
    try {
      const items = await api.listStudentCohorts();
      setCohorts(items);
    } catch {
      // Optional widget
    }
  };

  useEffect(() => {
    void load();
  }, []);

  const handleJoin = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!joinCode.trim() || busy) return;
    setBusy(true);
    setError(null);
    setMessage(null);
    try {
      const joined = await api.joinCohort(joinCode.trim().toUpperCase());
      setJoinCode('');
      setMessage(
        ru ? `Вы присоединились к группе «${joined.name}».` : `Joined cohort "${joined.name}".`
      );
      await load();
    } catch {
      setError(
        ru
          ? 'Код группы не найден. Проверьте правильность кода у преподавателя.'
          : 'Cohort code not found. Double-check the code with your teacher.'
      );
    } finally {
      setBusy(false);
    }
  };

  return (
    <section
      className="bg-[#0E1012] border border-neutral-800 rounded-3xl p-6 text-white space-y-5"
      data-testid="student-cohorts-widget"
    >
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div className="flex items-center gap-3">
          <div className="w-10 h-10 rounded-2xl bg-[#D2F544]/15 border border-[#D2F544]/30 flex items-center justify-center text-[#D2F544]">
            <Users className="w-5 h-5" />
          </div>
          <div>
            <h2 className="text-base font-bold text-white">
              {ru ? 'Учебные группы и задания' : 'Study cohorts & assignments'}
            </h2>
            <p className="text-xs text-neutral-400">
              {ru
                ? 'Подключитесь к группе преподавателя по коду приглашения, чтобы видеть задания и комментарии.'
                : 'Join a teacher cohort with an invite code to see assignments and instructor feedback.'}
            </p>
          </div>
        </div>

        <form onSubmit={handleJoin} className="flex items-center gap-2">
          <input
            type="text"
            value={joinCode}
            onChange={(e) => setJoinCode(e.target.value)}
            placeholder="DET-XXXXXX"
            aria-label={ru ? 'Код группы' : 'Cohort join code'}
            className="w-36 rounded-full bg-neutral-900 border border-neutral-700 px-3.5 py-2 text-xs font-mono text-white placeholder:text-neutral-500 focus:outline-none focus:border-[#D2F544]"
          />
          <button
            type="submit"
            disabled={busy || !joinCode.trim()}
            className="rounded-full bg-[#D2F544] text-[#0C2418] hover:bg-[#c4f22c] px-4 py-2 text-xs font-bold transition-colors disabled:opacity-50 cursor-pointer"
          >
            {busy ? (ru ? 'Вход…' : 'Joining…') : ru ? 'Войти' : 'Join'}
          </button>
        </form>
      </div>

      {message && (
        <p className="text-xs text-emerald-300 flex items-center gap-1.5">
          <CheckCircle2 className="w-4 h-4 shrink-0" />
          <span>{message}</span>
        </p>
      )}
      {error && <p className="text-xs text-red-400">{error}</p>}

      {cohorts.length > 0 && (
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          {cohorts.map((view) => (
            <div
              key={view.cohort.id}
              className="rounded-2xl border border-neutral-800 bg-neutral-950/60 p-4 space-y-3"
            >
              <div className="flex items-center justify-between gap-2">
                <div>
                  <h3 className="text-sm font-bold text-white">{view.cohort.name}</h3>
                  <p className="text-[11px] text-neutral-400">
                    {ru ? 'Преподаватель' : 'Instructor'}: {view.teacherName}
                  </p>
                </div>
                <span className="rounded-full border border-neutral-700 px-2.5 py-0.5 text-[11px] font-mono text-neutral-300">
                  {view.cohort.joinCode}
                </span>
              </div>

              {view.assignments && view.assignments.length > 0 && (
                <div className="space-y-2">
                  <p className="text-[11px] font-bold uppercase tracking-wider text-neutral-400 flex items-center gap-1.5">
                    <Calendar className="w-3.5 h-3.5 text-[#D2F544]" />
                    {ru ? 'Задания группы' : 'Assignments'}
                  </p>
                  {view.assignments.slice(0, 3).map((a) => (
                    <div
                      key={a.id}
                      className="rounded-xl border border-neutral-800/80 bg-neutral-900/70 px-3 py-2 text-xs"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="font-semibold text-white">{a.title}</span>
                        {a.dueDate && (
                          <span className="text-[11px] text-neutral-400">{a.dueDate}</span>
                        )}
                      </div>
                      {a.instructions && (
                        <p className="text-[11px] text-neutral-400 mt-1">{a.instructions}</p>
                      )}
                    </div>
                  ))}
                </div>
              )}

              {view.feedback && view.feedback.length > 0 && (
                <div className="space-y-2">
                  <p className="text-[11px] font-bold uppercase tracking-wider text-neutral-400 flex items-center gap-1.5">
                    <MessageSquare className="w-3.5 h-3.5 text-[#D2F544]" />
                    {ru ? 'Комментарии преподавателя' : 'Instructor feedback'}
                  </p>
                  {view.feedback.slice(0, 2).map((fb) => (
                    <div
                      key={fb.evaluationId}
                      className="rounded-xl border border-neutral-800/80 bg-neutral-900/70 px-3 py-2 text-xs space-y-1"
                    >
                      <div className="flex items-center justify-between gap-2 text-[11px] text-neutral-400">
                        <span>{fb.questionType}</span>
                        <span>
                          {fb.overrideScore != null
                            ? `${Math.round(fb.overrideScore)} / 160`
                            : `${Math.round(fb.aiScore)} / 160`}
                        </span>
                      </div>
                      {fb.comment && <p className="text-neutral-200">{fb.comment}</p>}
                    </div>
                  ))}
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </section>
  );
};
