'use client';

import React, { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowRight, CheckCircle2, Loader2, RotateCcw, Volume2, XCircle } from 'lucide-react';
import { api, PracticeAssignment, PracticeAttemptResult } from '@/lib/api';
import { sound } from '@/lib/sound';
import { useSettingsStore } from '@/store/useSettingsStore';
import { CountdownTimer } from '@/components/ui/CountdownTimer';

interface ServerAssignmentDrillProps {
  assignment: PracticeAssignment;
  onCompleted?: () => void;
  onSubmitted?: () => void;
  onNextAssignment?: () => Promise<void> | void;
  loadingNext?: boolean;
  solvedCount?: number;
  nextError?: string | null;
}

type Payload = Record<string, unknown>;

interface CTestSegmentItem {
  text?: string;
  prefix?: string;
  missingLength?: number;
  blankIndex?: number;
}

function asString(payload: Payload | undefined, key: string): string {
  if (!payload) return '';
  const value = payload[key];
  return typeof value === 'string' ? value : '';
}

function parseCTestInlineText(rawText: string): CTestSegmentItem[] {
  if (!rawText) return [];
  const segments: CTestSegmentItem[] = [];
  const regex = /([A-Za-z]+)(_+)/g;
  let lastIndex = 0;
  let blankIndex = 0;
  let match: RegExpExecArray | null;
  while ((match = regex.exec(rawText)) !== null) {
    if (match.index > lastIndex) {
      segments.push({ text: rawText.slice(lastIndex, match.index) });
    }
    segments.push({
      prefix: match[1],
      missingLength: Math.max(1, match[2].length),
      blankIndex,
    });
    blankIndex += 1;
    lastIndex = match.index + match[0].length;
  }
  if (lastIndex < rawText.length) {
    segments.push({ text: rawText.slice(lastIndex) });
  }
  return segments;
}

export function ServerAssignmentDrill({
  assignment,
  onCompleted,
  onSubmitted,
  onNextAssignment,
  loadingNext = false,
  solvedCount = 0,
  nextError = null,
}: ServerAssignmentDrillProps) {
  const { locale, strictMode } = useSettingsStore();
  const ru = locale === 'ru';
  const payload = useMemo(() => (assignment.contentPayload || {}) as Payload, [assignment.contentPayload]);

  const [answer, setAnswer] = useState('');
  const [selected, setSelected] = useState<boolean | null>(null);
  const [cTestInputs, setCTestInputs] = useState<Record<string, string>>({});
  const [submitting, setSubmitting] = useState(false);
  const [result, setResult] = useState<PracticeAttemptResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [playCount, setPlayCount] = useState(0);
  const [isPlayingAudio, setIsPlayingAudio] = useState(false);
  const startedAtRef = useRef(Date.now());

  const limit = Math.max(0, Number(assignment.timeLimitSec || 0));
  const [timeLeft, setTimeLeft] = useState(limit);
  const timeExpired = limit > 0 && timeLeft <= 0;
  const lockedByTimer = strictMode && timeExpired;

  useEffect(() => {
    sound.stopSpeech();
    setAnswer('');
    setSelected(null);
    setCTestInputs({});
    setSubmitting(false);
    setResult(null);
    setError(null);
    setPlayCount(0);
    setIsPlayingAudio(false);
    startedAtRef.current = Date.now();
    setTimeLeft(limit);
    return () => {
      sound.stopSpeech();
    };
  }, [assignment.assignmentId, limit]);

  useEffect(() => {
    if (!limit || result) return;
    setTimeLeft(limit);
    const deadline = Date.now() + limit * 1000;
    const timer = setInterval(() => {
      const remaining = Math.max(0, Math.ceil((deadline - Date.now()) / 1000));
      setTimeLeft(remaining);
      if (remaining <= 0) clearInterval(timer);
    }, 250);
    return () => clearInterval(timer);
  }, [assignment.assignmentId, limit, result]);

  const word = asString(payload, 'word');

  const fibView = useMemo(() => {
    const givenPrefix = asString(payload, 'givenPrefix') || asString(payload, 'prefix');
    const totalLength = Number(payload.totalLength || 0);
    const explicitLength = Number(payload.length || 0);
    let sentenceBefore = asString(payload, 'sentenceBefore');
    let sentenceAfter = asString(payload, 'sentenceAfter');
    const rawSentence = asString(payload, 'sentence');
    if (!sentenceBefore && !sentenceAfter && rawSentence) {
      const blankMatch = rawSentence.match(/([A-Za-z]*)(_+)/);
      if (blankMatch && blankMatch.index !== undefined) {
        const matchedPrefix = givenPrefix || blankMatch[1] || '';
        const beforeEnd = blankMatch.index + blankMatch[1].length - (givenPrefix ? matchedPrefix.length : 0);
        sentenceBefore = rawSentence.slice(0, Math.max(0, beforeEnd));
        sentenceAfter = rawSentence.slice(blankMatch.index + blankMatch[0].length);
      } else {
        sentenceBefore = rawSentence;
      }
    }
    const blankUnderscores = rawSentence.match(/_+/)?.[0]?.length || 0;
    const missingLength = Math.max(
      1,
      explicitLength || (totalLength > 0 ? totalLength - givenPrefix.length : 0) || blankUnderscores || 4
    );
    return { sentenceBefore, givenPrefix, sentenceAfter, missingLength };
  }, [payload]);

  const cTestView = useMemo(() => {
    const rawSegments = Array.isArray(payload.segments)
      ? (payload.segments as Array<{ text?: string; prefix?: string; missingLength?: number }>)
      : [];
    const inlineSegments: CTestSegmentItem[] = [];
    let blankCounter = 0;
    if (rawSegments.length > 0) {
      for (const seg of rawSegments) {
        if (typeof seg.text === 'string') {
          inlineSegments.push({ text: seg.text });
        } else {
          inlineSegments.push({
            prefix: seg.prefix || '',
            missingLength: Math.max(1, Number(seg.missingLength || 1)),
            blankIndex: blankCounter,
          });
          blankCounter += 1;
        }
      }
    } else if (asString(payload, 'text')) {
      inlineSegments.push(...parseCTestInlineText(asString(payload, 'text')));
    }

    const damagedTokens = Array.isArray(payload.damagedTokens)
      ? (payload.damagedTokens as Array<{ prefix?: string; missingLength?: number }>)
      : inlineSegments
          .filter((seg) => typeof seg.blankIndex === 'number')
          .map((seg) => ({ prefix: seg.prefix, missingLength: seg.missingLength }));

    return {
      title: asString(payload, 'title') || 'Read and Complete',
      firstSentence: asString(payload, 'firstSentence'),
      lastSentence: asString(payload, 'lastSentence'),
      inlineSegments,
      damagedTokens,
    };
  }, [payload]);

  const audioSentence = asString(payload, 'audioSentence') || asString(payload, 'spokenText');
  const playsAllowed = Math.max(1, Number(payload.playsAllowed || 3));
  const playsLeft = Math.max(0, playsAllowed - playCount);

  const expectedCTestAnswers = useMemo(() => {
    const raw = result?.correctAnswers?.answers;
    return Array.isArray(raw) ? raw.map((item) => String(item ?? '')) : [];
  }, [result]);

  const expectedReadSelectIsReal = useMemo(() => {
    if (!result) return null;
    if (typeof result.correctAnswers?.isReal === 'boolean') {
      return result.correctAnswers.isReal;
    }
    if (result.correctAnswer === 'yes') return true;
    if (result.correctAnswer === 'no') return false;
    return null;
  }, [result]);

  const expectedFillWord = useMemo(() => {
    if (!result) return '';
    const ca = result.correctAnswers;
    const missing = asString(ca, 'missingLetters') || asString(ca, 'answer');
    return asString(ca, 'fullWord') || (missing ? `${fibView.givenPrefix}${missing}` : '') || result.correctAnswer || '';
  }, [fibView.givenPrefix, result]);

  const expectedListenSentence = useMemo(() => {
    if (!result) return '';
    const ca = result.correctAnswers;
    return asString(ca, 'expectedSentence') || asString(ca, 'text') || result.correctAnswer || audioSentence;
  }, [audioSentence, result]);

  const canSubmit = useMemo(() => {
    if (lockedByTimer || result) return false;
    if (assignment.questionType === 'READ_SELECT') return selected !== null;
    if (assignment.questionType === 'C_TEST') {
      return (
        cTestView.damagedTokens.length > 0 &&
        cTestView.damagedTokens.every((_, index) => Boolean(cTestInputs[String(index)]?.trim()))
      );
    }
    return answer.trim().length > 0;
  }, [answer, assignment.questionType, cTestInputs, cTestView.damagedTokens, lockedByTimer, result, selected]);

  const handlePlayAudio = () => {
    if (!audioSentence || isPlayingAudio) return;
    if (!result && playsLeft <= 0) return;
    setIsPlayingAudio(true);
    if (!result) {
      setPlayCount((prev) => prev + 1);
    }
    sound.speakEnglish(audioSentence, () => setIsPlayingAudio(false));
  };

  const submit = async () => {
    if (!canSubmit || submitting) return;
    setSubmitting(true);
    setError(null);
    try {
      let userResponse: Payload;
      if (assignment.questionType === 'READ_SELECT') {
        userResponse = { isReal: selected === true };
      } else if (assignment.questionType === 'C_TEST') {
        userResponse = { inputs: cTestInputs };
      } else {
        userResponse = { input: answer.trim() };
      }
      const timeSpentSec = Math.max(1, Math.round((Date.now() - startedAtRef.current) / 1000));
      const attempt = await api.recordPracticeAttempt({
        assignmentId: assignment.assignmentId,
        questionType: assignment.questionType,
        questionId: assignment.questionId,
        userResponse,
        timeSpentSec,
      });
      setResult(attempt);
      if (typeof window !== 'undefined') {
        const params = new URLSearchParams(window.location.search);
        const recLogId = params.get('recLogId');
        const recQuestionId = params.get('questionId') || assignment.questionId;
        if (recLogId && recQuestionId) {
          void api
            .recordRecommendationOutcome({
              recommendationLogId: recLogId,
              questionId: recQuestionId,
              isCorrect: attempt.isCorrect,
              score: attempt.score,
            })
            .catch(() => {});
        }
      }
      onSubmitted?.();
      if (attempt.isCorrect || attempt.score >= 0.6) onCompleted?.();
    } catch {
      setError(
        ru
          ? 'Сервер не подтвердил результат. Задание не будет зачтено.'
          : 'The server did not confirm the result. It will not be credited.'
      );
    } finally {
      setSubmitting(false);
    }
  };

  const label =
    {
      READ_SELECT: 'Read and Select',
      FILL_BLANKS: 'Fill in the Blanks',
      C_TEST: 'Read and Complete',
      LISTEN_TYPE: 'Listen and Type',
    }[assignment.questionType] || assignment.questionType;

  return (
    <div className="rounded-2xl border border-neutral-800 bg-[#111315] p-5 text-white" data-testid="server-assignment">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-[10px] font-black uppercase tracking-wider text-[#D2F544]">
          {ru ? 'Серверное задание' : 'Server assignment'} · {label}
        </span>
        <div className="flex flex-wrap items-center gap-2">
          {solvedCount > 0 && (
            <span className="rounded-full border border-emerald-700/60 bg-emerald-500/10 px-2.5 py-0.5 text-[10px] font-bold text-emerald-300">
              {ru ? 'Решено' : 'Solved'}: {solvedCount}
            </span>
          )}
          <span className="rounded-full border border-neutral-700 px-2 py-0.5 text-[10px] text-neutral-400">
            {assignment.difficultyBand}
          </span>
          {limit > 0 && !result && (
            <CountdownTimer
              seconds={timeLeft}
              totalSeconds={limit}
              tone={strictMode ? 'exam' : 'practice'}
              warnAt={Math.min(30, Math.max(5, limit / 2))}
              criticalAt={Math.min(10, Math.max(3, limit / 4))}
            />
          )}
          {onNextAssignment && (
            <button
              type="button"
              onClick={() => void onNextAssignment()}
              disabled={loadingNext}
              className="inline-flex items-center gap-1 rounded-full border border-neutral-700 px-2.5 py-1 text-[11px] font-semibold text-neutral-300 transition-colors hover:border-neutral-500 hover:text-white disabled:opacity-50"
            >
              <RotateCcw className={`h-3 w-3 ${loadingNext ? 'animate-spin' : ''}`} />
              {ru ? 'Другой пример' : 'Another'}
            </button>
          )}
        </div>
      </div>

      {assignment.questionType === 'READ_SELECT' ? (
        <div className="mt-4">
          <p className="mb-3 text-xs text-neutral-400">
            {ru ? 'Это реальное английское слово?' : 'Is this a real English word?'}
          </p>
          <div className="rounded-xl border border-neutral-700 bg-neutral-950 px-6 py-6 text-center font-mono text-3xl font-bold">
            {word || '—'}
          </div>
          <div className="mt-4 flex gap-2">
            <button
              type="button"
              disabled={Boolean(result) || lockedByTimer || submitting}
              onClick={() => setSelected(true)}
              className={`rounded-full px-5 py-2.5 text-xs font-bold transition-colors disabled:opacity-75 ${
                selected === true
                  ? 'bg-emerald-500 text-white'
                  : 'border border-emerald-800 bg-emerald-950 text-emerald-300 hover:bg-emerald-900/60'
              }`}
            >
              {ru ? 'Реальное' : 'Real'}
            </button>
            <button
              type="button"
              disabled={Boolean(result) || lockedByTimer || submitting}
              onClick={() => setSelected(false)}
              className={`rounded-full px-5 py-2.5 text-xs font-bold transition-colors disabled:opacity-75 ${
                selected === false
                  ? 'bg-rose-500 text-white'
                  : 'border border-rose-800 bg-rose-950 text-rose-300 hover:bg-rose-900/60'
              }`}
            >
              {ru ? 'Псевдослово' : 'Pseudo-word'}
            </button>
          </div>
        </div>
      ) : null}

      {assignment.questionType === 'FILL_BLANKS' ? (
        <div className="mt-4">
          <div className="rounded-xl border border-neutral-800 bg-neutral-950 p-5 text-sm leading-relaxed text-neutral-200">
            {fibView.sentenceBefore}
            <span className="mx-1 inline-flex items-center gap-1 rounded border border-[#D2F544]/40 bg-[#D2F544]/10 px-2 py-1 font-mono">
              {fibView.givenPrefix}
              <input
                value={answer}
                onChange={(event) => setAnswer(event.target.value.replace(/[^A-Za-z]/g, ''))}
                onKeyDown={(event) => {
                  if (event.key === 'Enter') {
                    event.preventDefault();
                    void submit();
                  }
                }}
                maxLength={fibView.missingLength}
                disabled={Boolean(result) || lockedByTimer}
                aria-label={ru ? 'Недостающие буквы слова' : 'Missing letters'}
                className="w-24 bg-transparent text-center font-mono text-[#D2F544] outline-none"
                placeholder={'_'.repeat(fibView.missingLength)}
              />
            </span>
            {fibView.sentenceAfter}
          </div>
          <p className="mt-2 text-[10px] text-neutral-500">
            {ru ? 'Недостающая часть' : 'Missing part'}: {fibView.missingLength} {ru ? 'букв' : 'letters'}
          </p>
        </div>
      ) : null}

      {assignment.questionType === 'C_TEST' ? (
        <div className="mt-4">
          <p className="text-sm font-bold text-white">{cTestView.title}</p>
          {cTestView.inlineSegments.length > 0 ? (
            <div className="mt-3 rounded-xl border border-neutral-800 bg-neutral-950 p-5 text-sm leading-loose text-neutral-200">
              {cTestView.inlineSegments.map((seg, idx) => {
                if (typeof seg.text === 'string') {
                  return <span key={idx}>{seg.text}</span>;
                }
                const blankIdx = seg.blankIndex ?? 0;
                const val = cTestInputs[String(blankIdx)] || '';
                const expected = expectedCTestAnswers[blankIdx] || '';
                const blankRight =
                  result && expected ? val.trim().toLowerCase() === expected.trim().toLowerCase() : null;
                return (
                  <span
                    key={idx}
                    className={`mx-0.5 inline-flex items-baseline rounded border px-1.5 py-0.5 font-mono text-sm ${
                      blankRight === true
                        ? 'border-emerald-500/60 bg-emerald-500/15 text-emerald-200'
                        : blankRight === false
                          ? 'border-rose-500/60 bg-rose-500/15 text-rose-200'
                          : 'border-neutral-700 bg-neutral-900'
                    }`}
                  >
                    <span className="font-semibold text-neutral-200">{seg.prefix || ''}</span>
                    <input
                      value={val}
                      onChange={(event) =>
                        setCTestInputs((current) => ({
                          ...current,
                          [String(blankIdx)]: event.target.value
                            .replace(/[^A-Za-z]/g, '')
                            .slice(0, Number(seg.missingLength || 1)),
                        }))
                      }
                      maxLength={Number(seg.missingLength || 1)}
                      disabled={Boolean(result) || lockedByTimer}
                      style={{ width: `${Math.max(2, Number(seg.missingLength || 1) * 0.8)}rem` }}
                      className="bg-transparent text-center font-mono text-[#D2F544] outline-none"
                      placeholder={'_'.repeat(Number(seg.missingLength || 1))}
                    />
                  </span>
                );
              })}
            </div>
          ) : (
            <>
              <p className="mt-1 text-[11px] text-neutral-400">{cTestView.firstSentence}</p>
              <div className="mt-3 grid gap-2 sm:grid-cols-2">
                {cTestView.damagedTokens.map((token, index) => {
                  const val = cTestInputs[String(index)] || '';
                  const expected = expectedCTestAnswers[index] || '';
                  const blankRight =
                    result && expected ? val.trim().toLowerCase() === expected.trim().toLowerCase() : null;
                  return (
                    <label
                      key={index}
                      className={`flex items-center gap-2 rounded-lg border px-3 py-2 font-mono text-sm ${
                        blankRight === true
                          ? 'border-emerald-500/60 bg-emerald-500/10'
                          : blankRight === false
                            ? 'border-rose-500/60 bg-rose-500/10'
                            : 'border-neutral-800 bg-neutral-950'
                      }`}
                    >
                      <span className="text-neutral-300">{token.prefix || ''}</span>
                      <input
                        value={val}
                        onChange={(event) =>
                          setCTestInputs((current) => ({
                            ...current,
                            [String(index)]: event.target.value
                              .replace(/[^A-Za-z]/g, '')
                              .slice(0, Number(token.missingLength || 1)),
                          }))
                        }
                        maxLength={Number(token.missingLength || 1)}
                        disabled={Boolean(result) || lockedByTimer}
                        className="min-w-0 flex-1 bg-transparent text-[#D2F544] outline-none"
                        placeholder={'_'.repeat(Number(token.missingLength || 1))}
                      />
                    </label>
                  );
                })}
              </div>
              <p className="mt-2 text-[11px] text-neutral-400">{cTestView.lastSentence}</p>
            </>
          )}
        </div>
      ) : null}

      {assignment.questionType === 'LISTEN_TYPE' ? (
        <div className="mt-4">
          <div className="flex flex-wrap items-center gap-3">
            <button
              type="button"
              onClick={handlePlayAudio}
              disabled={!audioSentence || isPlayingAudio || (!result && playsLeft <= 0)}
              className="inline-flex items-center gap-2 rounded-full border border-[#D2F544]/40 bg-[#D2F544]/10 px-4 py-2 text-xs font-bold text-[#D2F544] disabled:opacity-40"
            >
              <Volume2 className="h-3.5 w-3.5" />{' '}
              {isPlayingAudio
                ? ru
                  ? 'Воспроизведение...'
                  : 'Playing...'
                : ru
                  ? 'Прослушать предложение'
                  : 'Play the sentence'}
            </button>
            {!result && (
              <span className="text-[11px] text-neutral-400">
                {ru ? 'Осталось прослушиваний' : 'Plays left'}: {playsLeft} / {playsAllowed}
              </span>
            )}
          </div>
          <textarea
            value={answer}
            onChange={(event) => setAnswer(event.target.value)}
            disabled={Boolean(result) || lockedByTimer}
            rows={3}
            className="mt-3 w-full rounded-xl border border-neutral-700 bg-neutral-950 px-3 py-2 text-sm text-white outline-none focus:border-[#D2F544]"
            placeholder={ru ? 'Введите услышанное, включая пунктуацию' : 'Type what you hear, including punctuation'}
          />
        </div>
      ) : null}

      <div className="mt-4 flex flex-wrap items-center gap-3">
        {!result ? (
          <>
            <button
              type="button"
              onClick={() => void submit()}
              disabled={!canSubmit || submitting}
              className="inline-flex items-center gap-2 rounded-full bg-[#D2F544] px-5 py-2.5 text-xs font-black text-[#0C2418] disabled:opacity-40"
            >
              {submitting ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : null}
              {ru ? 'Проверить на сервере' : 'Check on the server'}
            </button>
            {lockedByTimer && onNextAssignment ? (
              <button
                type="button"
                data-testid="next-server-assignment"
                onClick={() => void onNextAssignment()}
                disabled={loadingNext}
                className="inline-flex items-center gap-2 rounded-full bg-white px-5 py-2.5 text-xs font-black text-[#0C2418] disabled:opacity-50"
              >
                {loadingNext ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : null}
                {ru ? 'Следующее задание' : 'Next question'}
                <ArrowRight className="h-3.5 w-3.5" />
              </button>
            ) : null}
          </>
        ) : (
          <>
            <div
              className={`inline-flex items-center gap-2 rounded-full px-4 py-2 text-xs font-bold ${
                result.isCorrect ? 'bg-emerald-500/15 text-emerald-300' : 'bg-rose-500/15 text-rose-300'
              }`}
            >
              {result.isCorrect ? <CheckCircle2 className="h-4 w-4" /> : <XCircle className="h-4 w-4" />}
              {ru ? 'Результат подтверждён сервером' : 'Result confirmed by server'}: {Math.round(result.score * 100)}%
            </div>
            {onNextAssignment ? (
              <button
                type="button"
                data-testid="next-server-assignment"
                onClick={() => void onNextAssignment()}
                disabled={loadingNext}
                className="inline-flex items-center gap-2 rounded-full bg-[#D2F544] px-5 py-2.5 text-xs font-black text-[#0C2418] transition-colors hover:bg-[#c3e839] disabled:opacity-50"
              >
                {loadingNext ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : null}
                {ru ? 'Следующее задание' : 'Next question'}
                <ArrowRight className="h-3.5 w-3.5" />
              </button>
            ) : null}
          </>
        )}
      </div>

      {result ? (
        <div
          data-testid="server-answer-feedback"
          className={`mt-4 rounded-xl border p-4 text-xs leading-relaxed ${
            result.isCorrect
              ? 'border-emerald-700/50 bg-emerald-950/30 text-emerald-100'
              : 'border-amber-700/50 bg-neutral-900/90 text-neutral-100'
          }`}
        >
          {assignment.questionType === 'READ_SELECT' && expectedReadSelectIsReal !== null ? (
            <div>
              <span className="font-bold text-white">{ru ? 'Правильный ответ:' : 'Correct answer:'}</span>{' '}
              <span className="font-mono font-bold text-[#D2F544]">{word}</span> —{' '}
              {expectedReadSelectIsReal
                ? ru
                  ? 'Реальное английское слово'
                  : 'Real English word'
                : ru
                  ? 'Псевдослово (ловушка DET)'
                  : 'Pseudo-word (DET trap)'}
            </div>
          ) : null}

          {assignment.questionType === 'FILL_BLANKS' && expectedFillWord ? (
            <div className="space-y-1">
              <div>
                <span className="font-bold text-white">{ru ? 'Правильное слово:' : 'Correct word:'}</span>{' '}
                <span className="font-mono font-bold text-[#D2F544]">{expectedFillWord}</span>
              </div>
              {!result.isCorrect ? (
                <div className="text-rose-300">
                  {ru ? 'Ваш ввод:' : 'Your input:'} {fibView.givenPrefix}
                  {answer || '—'}
                </div>
              ) : null}
            </div>
          ) : null}

          {assignment.questionType === 'C_TEST' ? (
            <div className="space-y-2">
              <div className="font-bold text-white">
                {ru ? 'Разбор правильных ответов по пропускам:' : 'Correct answers by blank:'}
              </div>
              {expectedCTestAnswers.length > 0 ? (
                <div className="grid gap-1.5 sm:grid-cols-2">
                  {expectedCTestAnswers.map((expected, index) => {
                    const token = cTestView.damagedTokens[index];
                    const prefix = token?.prefix || '';
                    const userVal = cTestInputs[String(index)] || '';
                    const matched = userVal.trim().toLowerCase() === expected.trim().toLowerCase();
                    return (
                      <div
                        key={index}
                        className={`flex items-center justify-between rounded-lg border px-2.5 py-1.5 font-mono text-[11px] ${
                          matched
                            ? 'border-emerald-700/50 bg-emerald-950/40 text-emerald-200'
                            : 'border-rose-700/50 bg-rose-950/40 text-rose-200'
                        }`}
                      >
                        <span>
                          {index + 1}. <b>{prefix}</b>
                          <span className="text-[#D2F544]">{expected}</span>
                        </span>
                        <span>{matched ? '✓' : `${prefix}${userVal || '—'}`}</span>
                      </div>
                    );
                  })}
                </div>
              ) : result.correctAnswer ? (
                <div className="font-mono text-[#D2F544]">{result.correctAnswer}</div>
              ) : null}
            </div>
          ) : null}

          {assignment.questionType === 'LISTEN_TYPE' && expectedListenSentence ? (
            <div className="space-y-1">
              <div>
                <span className="font-bold text-white">{ru ? 'Правильное предложение:' : 'Correct sentence:'}</span>{' '}
                <span className="font-medium text-[#D2F544]">&ldquo;{expectedListenSentence}&rdquo;</span>
              </div>
              {!result.isCorrect ? (
                <div className="text-rose-300">
                  {ru ? 'Ваш ответ:' : 'Your answer:'} &ldquo;{answer || '—'}&rdquo;
                </div>
              ) : null}
            </div>
          ) : null}
        </div>
      ) : null}

      {timeExpired && !result ? (
        <p role="status" className="mt-3 text-xs font-bold text-amber-300">
          {lockedByTimer
            ? ru
              ? 'Время задания в строгом режиме истекло. Нажмите «Следующее задание», чтобы продолжить.'
              : 'Time is up in strict mode. Click Next question to continue.'
            : ru
              ? 'Таймер DET вышел — в обычном режиме можно всё равно проверить ответ или перейти к следующему заданию.'
              : 'DET timer elapsed — in practice mode you can still check your answer or skip to the next question.'}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="mt-3 text-xs text-rose-300">
          {error}
        </p>
      ) : null}
      {nextError ? (
        <p role="alert" className="mt-3 text-xs text-rose-300">
          {nextError}
        </p>
      ) : null}
    </div>
  );
}
