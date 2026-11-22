'use client';

import React, { useEffect, useRef, useState } from 'react';
import {
  api,
  CohortSummary,
  CohortWorkspace,
  TeacherReviewItem,
} from '@/lib/api';
import { useAuthStore } from '@/store/useAuthStore';
import { useSettingsStore } from '@/store/useSettingsStore';
import { AuthRequiredGuard } from '@/components/auth/AuthRequiredGuard';
import {
  Users,
  Plus,
  Copy,
  Check,
  AlertTriangle,
  Calendar,
  MessageSquare,
  GraduationCap,
} from 'lucide-react';

function TeacherPortalContent() {
  const locale = useSettingsStore((s) => s.locale);
  const ru = locale === 'ru';
  const { user } = useAuthStore();

  const [cohorts, setCohorts] = useState<CohortSummary[]>([]);
  const [selectedId, setSelectedId] = useState<string>('');
  const [workspace, setWorkspace] = useState<CohortWorkspace | null>(null);
  const [loading, setLoading] = useState(true);
  const [copiedCode, setCopiedCode] = useState<string | null>(null);
  const [statusMsg, setStatusMsg] = useState<string | null>(null);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  // Create cohort form
  const [newName, setNewName] = useState('');
  const [newDesc, setNewDesc] = useState('');
  const [creatingCohort, setCreatingCohort] = useState(false);

  // Create assignment form
  const [assignTitle, setAssignTitle] = useState('');
  const [assignType, setAssignType] = useState('practice');
  const [assignDue, setAssignDue] = useState('');
  const [assignInstructions, setAssignInstructions] = useState('');
  const [creatingAssign, setCreatingAssign] = useState(false);

  // Per-evaluation review draft state
  const [reviewDrafts, setReviewDrafts] = useState<
    Record<string, { score: string; comment: string; saving: boolean }>
  >({});
  const workspaceReqIdRef = useRef(0);

  const loadCohorts = async (preferId?: string) => {
    setLoading(true);
    setErrorMsg(null);
    try {
      const list = await api.listTeacherCohorts();
      setCohorts(list);
      const nextId = preferId || (list.length > 0 ? list[0].id : '');
      setSelectedId(nextId);
      if (nextId) {
        await loadWorkspace(nextId);
      } else {
        setWorkspace(null);
      }
    } catch {
      setErrorMsg(ru ? 'Не удалось загрузить группы.' : 'Could not load cohorts.');
    } finally {
      setLoading(false);
    }
  };

  const loadWorkspace = async (cohortId: string) => {
    const reqId = ++workspaceReqIdRef.current;
    try {
      const ws = await api.getCohortWorkspace(cohortId);
      if (reqId !== workspaceReqIdRef.current) return;
      setWorkspace(ws);
      const drafts: Record<string, { score: string; comment: string; saving: boolean }> = {};
      for (const item of ws.reviews) {
        drafts[item.evaluationId] = {
          score: item.overrideScore != null ? String(Math.round(item.overrideScore)) : '',
          comment: item.comment || '',
          saving: false,
        };
      }
      setReviewDrafts(drafts);
    } catch {
      if (reqId !== workspaceReqIdRef.current) return;
      setErrorMsg(ru ? 'Не удалось открыть группу.' : 'Could not load cohort details.');
    }
  };

  useEffect(() => {
    if (user) {
      void loadCohorts();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [user?.id]);

  const handleCreateCohort = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newName.trim() || creatingCohort) return;
    setCreatingCohort(true);
    setErrorMsg(null);
    setStatusMsg(null);
    try {
      const created = await api.createCohort({
        name: newName.trim(),
        description: newDesc.trim(),
      });
      setNewName('');
      setNewDesc('');
      setStatusMsg(
        ru
          ? `Группа «${created.name}» создана. Код приглашения: ${created.joinCode}`
          : `Created cohort "${created.name}". Join code: ${created.joinCode}`
      );
      await loadCohorts(created.id);
    } catch {
      setErrorMsg(ru ? 'Не удалось создать группу.' : 'Could not create cohort.');
    } finally {
      setCreatingCohort(false);
    }
  };

  const handleCreateAssignment = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedId || !assignTitle.trim() || creatingAssign) return;
    setCreatingAssign(true);
    setErrorMsg(null);
    try {
      await api.createCohortAssignment(selectedId, {
        title: assignTitle.trim(),
        taskType: assignType,
        dueDate: assignDue.trim(),
        instructions: assignInstructions.trim(),
      });
      setAssignTitle('');
      setAssignDue('');
      setAssignInstructions('');
      setStatusMsg(ru ? 'Задание добавлено в группу.' : 'Assignment posted to cohort.');
      await loadCohorts(selectedId);
    } catch {
      setErrorMsg(ru ? 'Не удалось создать задание.' : 'Could not post assignment.');
    } finally {
      setCreatingAssign(false);
    }
  };

  const handleSaveReview = async (item: TeacherReviewItem) => {
    const draft = reviewDrafts[item.evaluationId] ?? { score: '', comment: '', saving: false };
    const parsedScore = draft.score.trim() ? Number(draft.score.trim()) : null;
    if (parsedScore !== null && (Number.isNaN(parsedScore) || parsedScore < 10 || parsedScore > 160)) {
      setErrorMsg(ru ? 'Оценка должна быть от 10 до 160.' : 'Override score must be between 10 and 160.');
      return;
    }
    if (parsedScore === null && !draft.comment.trim()) {
      setErrorMsg(ru ? 'Добавьте комментарий или новую оценку.' : 'Enter an override score or feedback comment.');
      return;
    }
    setReviewDrafts((prev) => ({
      ...prev,
      [item.evaluationId]: { ...draft, saving: true },
    }));
    setErrorMsg(null);
    try {
      await api.reviewCohortEvaluation(item.evaluationId, {
        overrideScore: parsedScore,
        comment: draft.comment.trim(),
      });
      setStatusMsg(ru ? 'Оценка и комментарий сохранены.' : 'Review feedback saved.');
      if (selectedId) {
        await loadWorkspace(selectedId);
      } else {
        setReviewDrafts((prev) => ({
          ...prev,
          [item.evaluationId]: { ...(prev[item.evaluationId] ?? draft), saving: false },
        }));
      }
    } catch {
      setErrorMsg(ru ? 'Не удалось сохранить проверку.' : 'Could not save teacher review.');
      setReviewDrafts((prev) => ({
        ...prev,
        [item.evaluationId]: { ...(prev[item.evaluationId] ?? draft), saving: false },
      }));
    }
  };

  const copyCode = async (code: string) => {
    try {
      await navigator.clipboard.writeText(code);
      setCopiedCode(code);
      setTimeout(() => setCopiedCode(null), 2000);
    } catch {
      // Clipboard blocked
    }
  };

  return (
    <div className="min-h-screen bg-[#090B0D] text-white">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-10 space-y-8">
        <header className="flex flex-col lg:flex-row lg:items-end justify-between gap-6 border-b border-neutral-800/80 pb-6">
          <div className="space-y-2">
            <div className="inline-flex items-center gap-2 rounded-full bg-[#D2F544]/10 border border-[#D2F544]/25 px-3 py-1 text-[11px] font-bold text-[#D2F544]">
              <GraduationCap className="w-3.5 h-3.5" />
              <span>{ru ? 'Бесплатный кабинет преподавателя' : 'Free Educator & School Portal'}</span>
            </div>
            <h1 className="text-3xl font-extrabold tracking-tight text-white">
              {ru ? 'Учебные группы и проверка работ' : 'Teacher Cohorts & Writing/Speaking Review'}
            </h1>
            <p className="text-sm text-neutral-400 max-w-2xl">
              {ru
                ? 'Создавайте группы без ограничений, приглашайте учеников по коду, выдавайте задания и проверяйте эссе и устные ответы с корректировкой балла.'
                : 'Create unlimited cohorts, invite learners by code, assign milestones, and review productive Writing/Speaking evaluations with rubric overrides.'}
            </p>
          </div>

          <form
            onSubmit={handleCreateCohort}
            className="bg-[#0E1012] border border-neutral-800 rounded-2xl p-4 flex flex-col sm:flex-row items-stretch sm:items-center gap-2.5 shrink-0"
          >
            <input
              type="text"
              value={newName}
              onChange={(e) => setNewName(e.target.value)}
              placeholder={ru ? 'Название группы' : 'New cohort name'}
              aria-label={ru ? 'Название группы' : 'New cohort name'}
              className="rounded-xl bg-neutral-900 border border-neutral-700 px-3 py-2 text-xs text-white placeholder:text-neutral-500 focus:outline-none focus:border-[#D2F544]"
            />
            <input
              type="text"
              value={newDesc}
              onChange={(e) => setNewDesc(e.target.value)}
              placeholder={ru ? 'Описание (необязательно)' : 'Optional description'}
              aria-label={ru ? 'Описание группы' : 'Cohort description'}
              className="rounded-xl bg-neutral-900 border border-neutral-700 px-3 py-2 text-xs text-white placeholder:text-neutral-500 focus:outline-none focus:border-[#D2F544]"
            />
            <button
              type="submit"
              disabled={creatingCohort || newName.trim().length < 2}
              className="inline-flex items-center justify-center gap-1.5 rounded-xl bg-[#D2F544] text-[#0C2418] hover:bg-[#c4f22c] px-4 py-2 text-xs font-bold transition-colors disabled:opacity-50 cursor-pointer"
            >
              <Plus className="w-3.5 h-3.5" />
              <span>{creatingCohort ? (ru ? 'Создаём…' : 'Creating…') : ru ? 'Создать группу' : 'Create cohort'}</span>
            </button>
          </form>
        </header>

        {statusMsg && (
          <div className="rounded-2xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 text-xs text-emerald-300">
            {statusMsg}
          </div>
        )}
        {errorMsg && (
          <div className="rounded-2xl border border-red-500/30 bg-red-500/10 px-4 py-3 text-xs text-red-300">
            {errorMsg}
          </div>
        )}

        {cohorts.length > 0 && (
          <div className="flex flex-wrap items-center gap-2">
            {cohorts.map((c) => {
              const active = c.id === selectedId;
              return (
                <button
                  key={c.id}
                  type="button"
                  onClick={() => {
                    setSelectedId(c.id);
                    void loadWorkspace(c.id);
                  }}
                  className={`rounded-2xl border px-4 py-2.5 text-left transition-all cursor-pointer ${
                    active
                      ? 'border-[#D2F544] bg-[#D2F544]/10 text-white'
                      : 'border-neutral-800 bg-[#0E1012] text-neutral-300 hover:border-neutral-600'
                  }`}
                >
                  <div className="text-xs font-bold">{c.name}</div>
                  <div className="text-[11px] text-neutral-400 mt-0.5 flex items-center gap-2">
                    <span>
                      {c.studentCount} {ru ? 'учеников' : 'learners'}
                    </span>
                    <span>•</span>
                    <span className="font-mono">{c.joinCode}</span>
                  </div>
                </button>
              );
            })}
          </div>
        )}

        {loading && !workspace ? (
          <div className="rounded-3xl border border-neutral-800 bg-[#0E1012] p-8 text-sm text-neutral-400">
            {ru ? 'Загружаем группы…' : 'Loading cohorts…'}
          </div>
        ) : cohorts.length === 0 ? (
          <div className="rounded-3xl border border-neutral-800 bg-[#0E1012] p-10 text-center space-y-2">
            <Users className="w-8 h-8 text-[#D2F544] mx-auto" />
            <h2 className="text-base font-bold text-white">
              {ru ? 'У вас пока нет учебных групп' : 'No cohorts yet'}
            </h2>
            <p className="text-xs text-neutral-400 max-w-md mx-auto">
              {ru
                ? 'Создайте первую группу сверху — вы получите код вида DET-XXXXXX для приглашения учеников.'
                : 'Create your first cohort above to generate an invite code (DET-XXXXXX) for your students.'}
            </p>
          </div>
        ) : workspace ? (
          <div className="space-y-8">
            {/* Overview & Invite Code */}
            <section className="grid grid-cols-1 md:grid-cols-4 gap-4">
              <div className="rounded-3xl border border-neutral-800 bg-[#0E1012] p-5 space-y-1">
                <p className="text-[11px] uppercase tracking-wider text-neutral-400 font-bold">
                  {ru ? 'Код приглашения' : 'Invite code'}
                </p>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-xl font-mono font-extrabold text-[#D2F544]">
                    {workspace.cohort.joinCode}
                  </span>
                  <button
                    type="button"
                    onClick={() => void copyCode(workspace.cohort.joinCode)}
                    className="rounded-xl border border-neutral-700 bg-neutral-900 p-2 text-neutral-300 hover:text-white cursor-pointer"
                    aria-label={ru ? 'Скопировать код' : 'Copy join code'}
                  >
                    {copiedCode === workspace.cohort.joinCode ? (
                      <Check className="w-4 h-4 text-emerald-400" />
                    ) : (
                      <Copy className="w-4 h-4" />
                    )}
                  </button>
                </div>
              </div>
              <div className="rounded-3xl border border-neutral-800 bg-[#0E1012] p-5 space-y-1">
                <p className="text-[11px] uppercase tracking-wider text-neutral-400 font-bold">
                  {ru ? 'Участники' : 'Learners'}
                </p>
                <p className="text-2xl font-extrabold text-white">{workspace.cohort.studentCount}</p>
              </div>
              <div className="rounded-3xl border border-neutral-800 bg-[#0E1012] p-5 space-y-1">
                <p className="text-[11px] uppercase tracking-wider text-neutral-400 font-bold">
                  {ru ? 'Активны за 7 дней' : 'Active (7d)'}
                </p>
                <p className="text-2xl font-extrabold text-white">{workspace.cohort.activeWeekCount}</p>
              </div>
              <div className="rounded-3xl border border-neutral-800 bg-[#0E1012] p-5 space-y-1">
                <p className="text-[11px] uppercase tracking-wider text-neutral-400 font-bold">
                  {ru ? 'Средний балл' : 'Avg latest score'}
                </p>
                <p className="text-2xl font-extrabold text-white">
                  {workspace.cohort.averageScore != null ? workspace.cohort.averageScore : '—'}
                </p>
              </div>
            </section>

            {/* Student Roster */}
            <section className="rounded-3xl border border-neutral-800 bg-[#0E1012] p-6 space-y-4">
              <div className="flex items-center justify-between gap-2">
                <h2 className="text-base font-bold text-white flex items-center gap-2">
                  <Users className="w-4 h-4 text-[#D2F544]" />
                  <span>{ru ? 'Успеваемость группы' : 'Cohort roster & readiness'}</span>
                </h2>
              </div>
              {workspace.students.length === 0 ? (
                <p className="text-xs text-neutral-400">
                  {ru
                    ? `Передайте ученикам код ${workspace.cohort.joinCode} — они могут ввести его в своём дашборде.`
                    : `Share code ${workspace.cohort.joinCode} so students can join from their dashboard.`}
                </p>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-left text-xs">
                    <thead className="border-b border-neutral-800 text-neutral-400 uppercase text-[11px]">
                      <tr>
                        <th className="py-2.5 pr-4">{ru ? 'Ученик' : 'Learner'}</th>
                        <th className="py-2.5 pr-4">{ru ? 'Последний балл' : 'Latest score'}</th>
                        <th className="py-2.5 pr-4">{ru ? 'Тестов' : 'Tests'}</th>
                        <th className="py-2.5 pr-4">{ru ? 'Серия' : 'Streak'}</th>
                        <th className="py-2.5">{ru ? 'Статус' : 'Status'}</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-neutral-800/70">
                      {workspace.students.map((st) => (
                        <tr key={st.studentId}>
                          <td className="py-3 pr-4">
                            <div className="font-semibold text-white">{st.name || st.email}</div>
                            <div className="text-[11px] text-neutral-500">{st.email}</div>
                          </td>
                          <td className="py-3 pr-4 font-mono text-white">
                            {st.latestScore != null ? `${st.latestScore} / 160` : '—'}
                          </td>
                          <td className="py-3 pr-4 text-neutral-300">{st.completedTests}</td>
                          <td className="py-3 pr-4 text-neutral-300">
                            {st.currentStreak} {ru ? 'дн.' : 'd'}
                          </td>
                          <td className="py-3">
                            {st.atRisk ? (
                              <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/10 border border-amber-500/25 px-2.5 py-0.5 text-[11px] font-semibold text-amber-300">
                                <AlertTriangle className="w-3 h-3" />
                                {ru
                                  ? st.completedTests === 0
                                    ? 'Нет тестов'
                                    : `Пауза ${st.daysSinceActive} дн.`
                                  : st.completedTests === 0
                                    ? 'No tests yet'
                                    : `${st.daysSinceActive}d inactive`}
                              </span>
                            ) : (
                              <span className="inline-flex items-center rounded-full bg-emerald-500/10 border border-emerald-500/25 px-2.5 py-0.5 text-[11px] font-semibold text-emerald-300">
                                {ru ? 'В ритме' : 'On track'}
                              </span>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </section>

            {/* Assignments */}
            <section className="rounded-3xl border border-neutral-800 bg-[#0E1012] p-6 space-y-5">
              <h2 className="text-base font-bold text-white flex items-center gap-2">
                <Calendar className="w-4 h-4 text-[#D2F544]" />
                <span>{ru ? 'Задания для группы' : 'Cohort assignments'}</span>
              </h2>
              <form
                onSubmit={handleCreateAssignment}
                className="grid grid-cols-1 md:grid-cols-12 gap-3 bg-neutral-950/70 border border-neutral-800 rounded-2xl p-4"
              >
                <input
                  type="text"
                  value={assignTitle}
                  onChange={(e) => setAssignTitle(e.target.value)}
                  placeholder={ru ? 'Название задания' : 'Assignment title'}
                  className="md:col-span-4 rounded-xl bg-neutral-900 border border-neutral-700 px-3 py-2 text-xs text-white focus:outline-none focus:border-[#D2F544]"
                />
                <select
                  value={assignType}
                  onChange={(e) => setAssignType(e.target.value)}
                  className="md:col-span-2 rounded-xl bg-neutral-900 border border-neutral-700 px-3 py-2 text-xs text-white focus:outline-none focus:border-[#D2F544]"
                >
                  <option value="practice">{ru ? 'Тренажёр' : 'Practice'}</option>
                  <option value="mock">{ru ? 'Пробный тест' : 'Full mock'}</option>
                  <option value="writing">{ru ? 'Письмо' : 'Writing'}</option>
                  <option value="speaking">{ru ? 'Устная речь' : 'Speaking'}</option>
                </select>
                <input
                  type="date"
                  value={assignDue}
                  onChange={(e) => setAssignDue(e.target.value)}
                  aria-label={ru ? 'Срок сдачи' : 'Due date'}
                  className="md:col-span-2 rounded-xl bg-neutral-900 border border-neutral-700 px-3 py-2 text-xs text-white focus:outline-none focus:border-[#D2F544]"
                />
                <input
                  type="text"
                  value={assignInstructions}
                  onChange={(e) => setAssignInstructions(e.target.value)}
                  placeholder={ru ? 'Инструкция ученикам' : 'Instructions'}
                  className="md:col-span-2 rounded-xl bg-neutral-900 border border-neutral-700 px-3 py-2 text-xs text-white focus:outline-none focus:border-[#D2F544]"
                />
                <button
                  type="submit"
                  disabled={creatingAssign || assignTitle.trim().length < 2}
                  className="md:col-span-2 rounded-xl bg-[#D2F544] text-[#0C2418] hover:bg-[#c4f22c] px-4 py-2 text-xs font-bold transition-colors disabled:opacity-50 cursor-pointer"
                >
                  {creatingAssign ? (ru ? 'Отправка…' : 'Posting…') : ru ? 'Назначить' : 'Post'}
                </button>
              </form>

              {workspace.assignments.length > 0 && (
                <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                  {workspace.assignments.map((a) => (
                    <div
                      key={a.id}
                      className="rounded-2xl border border-neutral-800 bg-neutral-950/60 p-4 space-y-1.5"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-xs font-bold text-white">{a.title}</span>
                        <span className="rounded-full bg-neutral-900 border border-neutral-700 px-2 py-0.5 text-[10px] uppercase text-neutral-300">
                          {a.taskType}
                        </span>
                      </div>
                      {a.dueDate && (
                        <p className="text-[11px] text-neutral-400">
                          {ru ? 'Срок' : 'Due'}: {a.dueDate}
                        </p>
                      )}
                      {a.instructions && (
                        <p className="text-xs text-neutral-300">{a.instructions}</p>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </section>

            {/* Productive Writing / Speaking Evaluation Review Queue */}
            <section className="rounded-3xl border border-neutral-800 bg-[#0E1012] p-6 space-y-5">
              <h2 className="text-base font-bold text-white flex items-center gap-2">
                <MessageSquare className="w-4 h-4 text-[#D2F544]" />
                <span>
                  {ru
                    ? 'Проверка Writing и Speaking работ'
                    : 'Writing & Speaking evaluation review'}
                </span>
              </h2>
              {workspace.reviews.length === 0 ? (
                <p className="text-xs text-neutral-400">
                  {ru
                    ? 'Когда ученики группы завершат задания Writing или Speaking, их ответы появятся здесь для проверки.'
                    : 'Once learners complete Writing or Speaking tasks, their responses appear here for review.'}
                </p>
              ) : (
                <div className="space-y-4">
                  {workspace.reviews.map((item) => {
                    const draft = reviewDrafts[item.evaluationId] ?? {
                      score: item.overrideScore != null ? String(Math.round(item.overrideScore)) : '',
                      comment: item.comment || '',
                      saving: false,
                    };
                    return (
                      <div
                        key={item.evaluationId}
                        className="rounded-2xl border border-neutral-800 bg-neutral-950/70 p-4 space-y-3"
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                          <div className="flex items-center gap-2">
                            <span className="font-bold text-white">{item.studentName}</span>
                            <span className="rounded-full bg-neutral-900 border border-neutral-700 px-2 py-0.5 text-[10px] font-mono text-neutral-300">
                              {item.questionType}
                            </span>
                          </div>
                          <div className="text-[11px] text-neutral-400 font-mono">
                            AI: <strong className="text-white">{Math.round(item.aiScore)}</strong>
                            {item.overrideScore != null && (
                              <span className="ml-2 text-[#D2F544]">
                                → {ru ? 'Балл преподавателя' : 'Override'}:{' '}
                                <strong>{Math.round(item.overrideScore)}</strong>
                              </span>
                            )}
                          </div>
                        </div>

                        {item.prompt && (
                          <p className="text-[11px] text-neutral-400 italic">{item.prompt}</p>
                        )}
                        {item.answerText && (
                          <p className="text-xs text-neutral-200 bg-neutral-900/80 border border-neutral-800 rounded-xl p-3 whitespace-pre-wrap">
                            {item.answerText}
                          </p>
                        )}

                        <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-2">
                          <input
                            type="number"
                            min={10}
                            max={160}
                            value={draft.score}
                            onChange={(e) =>
                              setReviewDrafts((prev) => ({
                                ...prev,
                                [item.evaluationId]: { ...draft, score: e.target.value },
                              }))
                            }
                            placeholder={ru ? 'Балл (10–160)' : 'Score (10-160)'}
                            className="sm:w-36 rounded-xl bg-neutral-900 border border-neutral-700 px-3 py-2 text-xs text-white focus:outline-none focus:border-[#D2F544]"
                          />
                          <input
                            type="text"
                            value={draft.comment}
                            onChange={(e) =>
                              setReviewDrafts((prev) => ({
                                ...prev,
                                [item.evaluationId]: { ...draft, comment: e.target.value },
                              }))
                            }
                            placeholder={ru ? 'Комментарий ученику…' : 'Inline feedback for student…'}
                            className="flex-1 rounded-xl bg-neutral-900 border border-neutral-700 px-3 py-2 text-xs text-white focus:outline-none focus:border-[#D2F544]"
                          />
                          <button
                            type="button"
                            disabled={draft.saving}
                            onClick={() => void handleSaveReview(item)}
                            className="rounded-xl bg-[#D2F544] text-[#0C2418] hover:bg-[#c4f22c] px-4 py-2 text-xs font-bold transition-colors disabled:opacity-50 cursor-pointer"
                          >
                            {draft.saving ? (ru ? 'Сохраняем…' : 'Saving…') : ru ? 'Сохранить' : 'Save review'}
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </section>
          </div>
        ) : null}
      </div>
    </div>
  );
}

export default function TeacherPortalPage() {
  const locale = useSettingsStore((s) => s.locale);
  const ru = locale === 'ru';
  return (
    <AuthRequiredGuard
      badge={ru ? 'Кабинет преподавателя' : 'Teacher & School Portal'}
      title={ru ? 'Вход для преподавателей и школ' : 'Teacher & School Sign-In'}
      subtitle={
        ru
          ? 'Создавайте учебные группы по коду, выдавайте задания и проверяйте Writing/Speaking работы учеников бесплатно.'
          : 'Create free student cohorts with invite codes, post study milestones, and review Writing & Speaking responses with rubric overrides.'
      }
    >
      <TeacherPortalContent />
    </AuthRequiredGuard>
  );
}
