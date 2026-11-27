'use client';

import React, { useState, useEffect, useMemo, useCallback, useRef } from 'react';
import { VOCABULARY_TOTAL } from '@/data/vocabularyPreview';
import { useAuthStore } from '@/store/useAuthStore';
import { useSettingsStore } from '@/store/useSettingsStore';
import { getAuthCacheUserId, hasAuthSession } from '@/lib/auth-session';
import { api, SRSStateResponse } from '@/lib/api';
import { flushSRSOutbox, submitOrQueueSRSReview } from '@/lib/srs-outbox';
import { sound } from '@/lib/sound';
import { Sparkles, RotateCw, Volume2, CheckCircle2, Flame, Award, ArrowRight } from 'lucide-react';

type VocabWord = {
  id: string;
  word: string;
  ipa?: string;
  pos?: string;
  level?: string;
  meaningRu?: string;
  definitionEn?: string;
  example?: string;
  collocations: string[];
};

interface FlashcardProgress {
  id: string;
  intervalDays: number;
  repetitions: number;
  easinessFactor: number;
  dueDate: string; // YYYY-MM-DD
}

interface SrsStorage {
  cards: Record<string, FlashcardProgress>;
  streakDays: number;
  lastStudiedDate: string;
  totalReviewed: number;
}

function localDateString(date: Date = new Date()): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

function shuffleItems<T>(items: T[]): T[] {
  const copy = [...items];
  for (let i = copy.length - 1; i > 0; i -= 1) {
    const j = Math.floor(Math.random() * (i + 1));
    [copy[i], copy[j]] = [copy[j], copy[i]];
  }
  return copy;
}

export const SrsFlashcards: React.FC = () => {
  const [vocabData, setVocabData] = useState<VocabWord[]>([]);
  const { locale } = useSettingsStore();
  const ru = locale === 'ru';
  const { user } = useAuthStore();

  useEffect(() => {
    let active = true;
    // Defer the 62 KB vocabulary chunk until after the dashboard shell paints.
    const load = () => {
      void import('@/data/academicVocabulary.json').then((mod) => {
        if (!active) return;
        setVocabData(mod.default as VocabWord[]);
      });
    };
    const idle = window.requestIdleCallback?.(
      () => load(),
      { timeout: 1500 }
    );
    if (idle === undefined) {
      const timer = window.setTimeout(load, 0);
      return () => { active = false; window.clearTimeout(timer); };
    }
    return () => {
      active = false;
      window.cancelIdleCallback?.(idle);
    };
  }, []);
  const [queueMode, setQueueMode] = useState<'due' | 'new' | 'all'>('due');
  const [currentIndex, setCurrentIndex] = useState(0);
  const [isFlipped, setIsFlipped] = useState(false);
  const [storage, setStorage] = useState<SrsStorage>({
    cards: {},
    streakDays: 0,
    lastStudiedDate: '',
    totalReviewed: 0,
  });
  const [isSpeaking, setIsSpeaking] = useState(false);
  const [recallChoice, setRecallChoice] = useState<string | null>(null);
  const [recallChecked, setRecallChecked] = useState(false);

  const cacheUserId = user?.id || getAuthCacheUserId();
  const storageKey = cacheUserId ? `det_srs_progress_${cacheUserId}` : 'det_srs_progress_guest';

  // Load progress from backend (if logged in) or fallback to user-scoped localStorage
  useEffect(() => {
    let isMounted = true;

    async function loadSRS() {
      if (hasAuthSession()) {
        if (cacheUserId) await flushSRSOutbox(cacheUserId);
        try {
          const resp: SRSStateResponse = await api.getUserSRSState();
          if (resp && isMounted) {
            const mappedCards: Record<string, FlashcardProgress> = {};
            for (const [k, v] of Object.entries(resp.cards || {})) {
              mappedCards[k] = {
                id: v.cardId,
                intervalDays: v.intervalDays,
                repetitions: v.repetitions,
                easinessFactor: v.easinessFactor,
                dueDate: v.dueDate,
              };
            }
            const s: SrsStorage = {
              cards: mappedCards,
              streakDays: resp.stats?.streakDays || 0,
              lastStudiedDate: resp.stats?.lastStudiedDate || '',
              totalReviewed: resp.stats?.totalReviewed || 0,
            };
            setStorage(s);
            try {
              localStorage.setItem(storageKey, JSON.stringify(s));
            } catch {}
            return;
          }
        } catch {
          // fallback to localStorage
        }
      }

      try {
        const saved = localStorage.getItem(storageKey);
        if (saved && isMounted) {
          setStorage(JSON.parse(saved));
        } else if (isMounted) {
          setStorage({
            cards: {},
            streakDays: 0,
            lastStudiedDate: '',
            totalReviewed: 0,
          });
        }
      } catch {
        // ignore
      }
    }

    loadSRS();
    const onOnline = () => {
      if (cacheUserId) void flushSRSOutbox(cacheUserId);
    };
    window.addEventListener('online', onOnline);
    return () => {
      isMounted = false;
      window.removeEventListener('online', onOnline);
    };
  }, [storageKey, cacheUserId]);

  const saveStorage = useCallback((newStorage: SrsStorage) => {
    setStorage(newStorage);
    try {
      localStorage.setItem(storageKey, JSON.stringify(newStorage));
    } catch {
      // ignore
    }
  }, [storageKey]);

  // Today's local calendar date string YYYY-MM-DD
  const todayStr = useMemo(() => localDateString(), []);

  // Partition cards into queues
  const { dueCards, newCards, allCards } = useMemo(() => {
    const due: VocabWord[] = [];
    const fresh: VocabWord[] = [];

    vocabData.forEach((w) => {
      const card = storage.cards[w.id];
      if (!card) {
        fresh.push(w);
      } else if (card.dueDate <= todayStr) {
        due.push(w);
      }
    });

    // Sort due cards: overdue first
    due.sort((a, b) => {
      const aDate = storage.cards[a.id]?.dueDate || '';
      const bDate = storage.cards[b.id]?.dueDate || '';
      return aDate.localeCompare(bDate);
    });

    return {
      dueCards: due,
      newCards: fresh,
      allCards: vocabData,
    };
  }, [storage.cards, todayStr, vocabData]);

  // Determine active list according to mode
  const computedActiveList = useMemo(() => {
    if (queueMode === 'due') {
      return dueCards;
    }
    if (queueMode === 'new') {
      return newCards.slice(0, 15);
    }
    return allCards;
  }, [queueMode, dueCards, newCards, allCards]);

  // Freeze the queue for the duration of a session so grading a card does not
  // remove it from the list and shift the next card into the skipped index.
  const [sessionQueue, setSessionQueue] = useState<VocabWord[]>([]);
  const sessionModeRef = useRef(queueMode);
  const gradingRef = useRef(false);

  useEffect(() => {
    if (sessionModeRef.current !== queueMode) {
      sessionModeRef.current = queueMode;
      setSessionQueue(computedActiveList);
      setCurrentIndex(0);
    } else if (sessionQueue.length === 0 && computedActiveList.length > 0) {
      setSessionQueue(computedActiveList);
    }
  }, [queueMode, computedActiveList, sessionQueue.length]);

  useEffect(() => {
    return () => {
      sound.stopSpeaking();
    };
  }, []);

  const activeList = sessionQueue.length > 0 ? sessionQueue : computedActiveList;

  const currentWord = activeList[currentIndex] || activeList[0] || null;

  useEffect(() => {
    setRecallChoice(null);
    setRecallChecked(false);
    setIsFlipped(false);
  }, [currentIndex, queueMode]);

  const recallOptions = useMemo(() => {
    if (!currentWord) return [];
    const candidates = vocabData.filter(
      (entry) => entry.id !== currentWord.id && entry.definitionEn
    );
    const pool = shuffleItems(candidates)
      .slice(0, 3)
      .map((entry) => entry.definitionEn);
    return shuffleItems([currentWord.definitionEn, ...pool]);
  }, [currentWord, vocabData]);

  const cardProgress = currentWord
    ? storage.cards[currentWord.id] || {
        id: currentWord.id,
        intervalDays: 1,
        repetitions: 0,
        easinessFactor: 2.5,
        dueDate: todayStr,
      }
    : null;

  // Speak word aloud using unified sound engine (server TTS or filtered English browser voice)
  const handleSpeak = (e: React.MouseEvent) => {
    e.stopPropagation();
    if (!currentWord) return;
    setIsSpeaking(true);
    sound.speakEnglish(currentWord.word, () => setIsSpeaking(false), 0.9);
  };

  // SuperMemo SM-2 Algorithm update with server sync (guarded against rapid double-clicks)
  const handleGrade = async (quality: 1 | 3 | 4 | 5) => {
    if (!currentWord || !cardProgress || gradingRef.current) return;
    gradingRef.current = true;
    try {

    let { intervalDays, repetitions, easinessFactor } = cardProgress;

    // Quality < 3 means repetition failed
    if (quality < 3) {
      repetitions = 0;
      intervalDays = 1;
    } else {
      if (repetitions === 0) {
        intervalDays = 1;
      } else if (repetitions === 1) {
        intervalDays = 6;
      } else {
        intervalDays = Math.round(intervalDays * easinessFactor);
        if (intervalDays < 1) intervalDays = 1;
      }
      repetitions++;
    }

    // Update Easiness Factor (EF)
    const qDiff = 5 - quality;
    easinessFactor = easinessFactor + (0.1 - qDiff * (0.08 + qDiff * 0.02));
    if (easinessFactor < 1.3) easinessFactor = 1.3;

    const nextDueDateObj = new Date();
    nextDueDateObj.setDate(nextDueDateObj.getDate() + intervalDays);
    const nextDueDateStr = localDateString(nextDueDateObj);

    // Honest streak calculation in the learner's local calendar day
    const yesterday = new Date();
    yesterday.setDate(yesterday.getDate() - 1);
    const yesterdayStr = localDateString(yesterday);

    let newStreak = storage.streakDays;
    if (storage.lastStudiedDate === todayStr) {
      if (newStreak === 0) newStreak = 1;
    } else if (storage.lastStudiedDate === yesterdayStr) {
      newStreak = (storage.streakDays || 0) + 1;
    } else {
      newStreak = 1;
    }

    const updatedStorage: SrsStorage = {
      ...storage,
      streakDays: newStreak,
      lastStudiedDate: todayStr,
      totalReviewed: storage.totalReviewed + 1,
      cards: {
        ...storage.cards,
        [currentWord.id]: {
          id: currentWord.id,
          intervalDays,
          repetitions,
          easinessFactor,
          dueDate: nextDueDateStr,
        },
      },
    };

    saveStorage(updatedStorage);

    // Sync with backend if authenticated
    if (hasAuthSession()) {
      if (cacheUserId) {
        await submitOrQueueSRSReview(cacheUserId, currentWord.id, quality);
      }
    }

    // Advance to next card
    setIsFlipped(false);
    if (currentIndex + 1 < activeList.length) {
      setCurrentIndex((prev) => prev + 1);
    } else {
      setCurrentIndex(0);
    }
    } finally {
      gradingRef.current = false;
    }
  };

  const isDueSessionFinished = queueMode === 'due' && dueCards.length === 0;

  return (
    <div className="bg-[#0E1012] border border-neutral-800 rounded-3xl p-6 sm:p-8 space-y-6 shadow-xl relative overflow-hidden">
      <div className="absolute top-0 left-0 w-80 h-80 bg-[#D2F544]/5 rounded-full blur-3xl pointer-events-none" />

      {/* Header with Streak Counter */}
      <div className="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-4 border-b border-neutral-800/80 pb-5">
        <div>
          <div className="flex items-center gap-2 mb-1 flex-wrap">
            <span className="px-2.5 py-0.5 rounded-full text-[10px] font-extrabold uppercase tracking-wider bg-[#D2F544]/15 text-[#D2F544] border border-[#D2F544]/30 flex items-center gap-1">
              <Sparkles className="w-3 h-3" />
              {ru ? 'Интервальное повторение (SuperMemo SM-2)' : 'Spaced repetition (SuperMemo SM-2)'}
            </span>
            <span className="text-neutral-500 text-xs">•</span>
            <span className="text-xs text-neutral-400 font-medium">{VOCABULARY_TOTAL} {ru ? 'слов Academic Word List' : 'Academic Word List words'}</span>
          </div>
          <h2 className="text-xl font-black text-white tracking-tight">
            {ru ? 'Академический словарь C1/C2' : 'Academic vocabulary C1/C2'}
          </h2>
          <p className="text-xs text-neutral-400 mt-1">
            {ru ? 'Высокочастотные академические термины для максимального балла в секциях Writing и Speaking.' : 'High-frequency academic terms for a stronger Writing and Speaking score.'}
          </p>
        </div>

        {/* Stats Pills */}
        <div className="flex items-center gap-3 shrink-0">
          <div className="flex items-center gap-1.5 px-3 py-1.5 rounded-2xl bg-amber-500/10 border border-amber-500/20 text-amber-400 text-xs font-bold">
            <Flame className="w-4 h-4 fill-current text-amber-500" />
            <span>{storage.streakDays} {ru ? 'дн. ударный режим' : 'day streak'}</span>
          </div>

          <div className="flex items-center gap-1.5 px-3 py-1.5 rounded-2xl bg-neutral-900 border border-neutral-800 text-neutral-300 text-xs font-bold">
            <Award className="w-4 h-4 text-[#D2F544]" />
            <span>{storage.totalReviewed} {ru ? 'повторений' : 'reviews'}</span>
          </div>
        </div>
      </div>

      {/* Queue Mode Selector */}
      <div className="flex flex-wrap items-center justify-between gap-3 bg-neutral-900/60 p-1.5 rounded-2xl border border-neutral-800">
        <div className="flex items-center gap-1 text-xs font-bold">
          <button
            onClick={() => {
              setQueueMode('due');
              setCurrentIndex(0);
              setIsFlipped(false);
            }}
            className={`px-3 py-1.5 rounded-xl transition-all cursor-pointer flex items-center gap-1.5 ${
              queueMode === 'due'
                ? 'bg-neutral-800 text-white shadow-sm'
                : 'text-neutral-400 hover:text-white'
            }`}
          >
            <span>{ru ? 'К повторению сегодня' : 'Due today'}</span>
            <span
              className={`px-1.5 py-0.2 rounded-full text-[10px] font-black ${
                dueCards.length > 0
                  ? 'bg-amber-500/20 text-amber-300 border border-amber-500/30'
                  : 'bg-neutral-800 text-neutral-400'
              }`}
            >
              {dueCards.length}
            </span>
          </button>

          <button
            onClick={() => {
              setQueueMode('new');
              setCurrentIndex(0);
              setIsFlipped(false);
            }}
            className={`px-3 py-1.5 rounded-xl transition-all cursor-pointer flex items-center gap-1.5 ${
              queueMode === 'new'
                ? 'bg-neutral-800 text-white shadow-sm'
                : 'text-neutral-400 hover:text-white'
            }`}
          >
            <span>{ru ? 'Новые слова' : 'New words'}</span>
            <span className="px-1.5 py-0.2 rounded-full text-[10px] font-black bg-neutral-800 text-neutral-400">
              {newCards.length}
            </span>
          </button>

          <button
            onClick={() => {
              setQueueMode('all');
              setCurrentIndex(0);
              setIsFlipped(false);
            }}
            className={`px-3 py-1.5 rounded-xl transition-all cursor-pointer flex items-center gap-1.5 ${
              queueMode === 'all'
                ? 'bg-neutral-800 text-white shadow-sm'
                : 'text-neutral-400 hover:text-white'
            }`}
          >
            <span>{ru ? 'Все карточки' : 'All cards'}</span>
            <span className="px-1.5 py-0.2 rounded-full text-[10px] font-black bg-neutral-800 text-neutral-400">
              {allCards.length}
            </span>
          </button>
        </div>

        <div className="text-[11px] text-neutral-400 px-2 font-medium">
          {ru ? 'Освоено терминов' : 'Words mastered'}: <strong className="text-[#D2F544]">{Object.values(storage.cards).filter((c) => c.repetitions >= 3).length}</strong>
        </div>
      </div>

      {/* When Due Session Is Complete */}
      {isDueSessionFinished ? (
        <div className="max-w-xl mx-auto p-8 rounded-3xl bg-neutral-900/60 border border-neutral-800 text-center space-y-4">
          <div className="w-14 h-14 rounded-2xl bg-emerald-500/10 border border-emerald-500/25 text-emerald-400 mx-auto flex items-center justify-center">
            <CheckCircle2 className="w-8 h-8" />
          </div>
          <div>
            <h3 className="text-lg font-black text-white">{ru ? 'Все карточки на сегодня повторены!' : 'All cards for today are reviewed!'}</h3>
            <p className="text-xs text-neutral-400 mt-1.5 max-w-sm mx-auto leading-relaxed">
              {ru ? 'Отличная работа по сохранению интервалов памяти. Следующие слова вернутся по графику SM-2.' : 'Good work keeping the memory intervals. The next words return on the SM-2 schedule.'}
            </p>
          </div>
          <div className="pt-2 flex flex-wrap items-center justify-center gap-3">
            <button
              onClick={() => {
                setQueueMode('new');
                setCurrentIndex(0);
                setIsFlipped(false);
              }}
              className="px-4 py-2.5 rounded-xl bg-[#D2F544] hover:bg-[#c4f22c] text-[#0C2418] font-black text-xs transition-all shadow-md active:scale-95 flex items-center gap-2 cursor-pointer"
            >
              <span>{ru ? 'Учить 15 новых слов' : 'Learn 15 new words'}</span>
              <ArrowRight className="w-3.5 h-3.5" />
            </button>
            <button
              onClick={() => {
                setQueueMode('all');
                setCurrentIndex(0);
                setIsFlipped(false);
              }}
              className="px-4 py-2.5 rounded-xl bg-neutral-800 hover:bg-neutral-700 text-white font-bold text-xs transition-all cursor-pointer"
            >
              {ru ? 'Просмотреть весь словарь' : 'Browse the whole dictionary'}
            </button>
          </div>
        </div>
      ) : currentWord && cardProgress ? (
        /* Interactive 3D Flip Flashcard */
        <div className="max-w-xl mx-auto">
          {!isFlipped && (
            <div className="mb-4 rounded-2xl border border-neutral-800 bg-[#0E1012] p-4 space-y-2">
              <p className="text-[10px] font-black uppercase tracking-wider text-neutral-400">
                {ru ? 'Recall check: выберите правильное определение' : 'Recall check: choose the correct definition'}
              </p>
              {recallOptions.map((option, index) => {
                const selected = recallChoice === option;
                const correct = option === currentWord.definitionEn;
                return (
                  <button
                    key={index}
                    disabled={recallChecked}
                    onClick={() => {
                      setRecallChoice(option ?? '');
                      setRecallChecked(true);
                    }}
                    className={`w-full text-left rounded-xl border px-3 py-2 text-xs transition-colors ${
                      recallChecked && correct
                        ? 'border-emerald-500/50 bg-emerald-500/10 text-emerald-200'
                        : recallChecked && selected && !correct
                        ? 'border-red-500/50 bg-red-500/10 text-red-200'
                        : 'border-neutral-800 text-neutral-300 hover:border-neutral-600'
                    }`}
                  >
                    {option}
                  </button>
                );
              })}
              {recallChecked && (
                <p className="text-[11px] text-neutral-400">
                  {recallChoice === currentWord.definitionEn
                    ? (ru ? 'Верно. Теперь оцените, насколько легко вспомнили слово.' : 'Correct. Now rate how easily you recalled the word.')
                    : (ru ? 'Пока неверно. Посмотрите определение на карточке и повторите позже.' : 'Not quite. Check the definition on the card and review it later.')}
                </p>
              )}
            </div>
          )}
          <div
            onClick={() => setIsFlipped(!isFlipped)}
            className={`cursor-pointer min-h-[290px] rounded-3xl p-6 sm:p-8 border transition-all duration-300 flex flex-col justify-between relative shadow-2xl select-none ${
              isFlipped
                ? 'bg-neutral-900/95 border-[#D2F544]/40 shadow-[#D2F544]/5'
                : 'bg-[#121518] border-neutral-800 hover:border-neutral-700'
            }`}
          >
            {/* Card Top Meta */}
            <div className="flex items-center justify-between">
              <span className="text-[11px] font-black uppercase tracking-wider px-2.5 py-0.5 rounded-full bg-emerald-500/15 text-emerald-400 border border-emerald-500/30">
                {ru ? 'Уровень' : 'Level'} {currentWord.level}
              </span>

              <div className="flex items-center gap-2">
                <span className="text-xs text-neutral-400 font-semibold italic">
                  {currentWord.pos}
                </span>
                <button
                  type="button"
                  onClick={handleSpeak}
                  className={`p-2 rounded-xl border border-neutral-700 hover:border-[#D2F544] text-neutral-300 hover:text-white transition-all cursor-pointer ${
                    isSpeaking ? 'bg-[#D2F544] text-[#0C2418]' : 'bg-neutral-800/80'
                  }`}
                  title={ru ? 'Произнести слово' : 'Pronounce the word'}
                >
                  <Volume2 className="w-4 h-4" />
                </button>
              </div>
            </div>

            {/* Card Center Content */}
            <div className="py-6 text-center space-y-2">
              {!isFlipped ? (
                <>
                  <h3 className="text-3xl sm:text-4xl font-black text-white tracking-tight">
                    {currentWord.word}
                  </h3>
                  <p className="text-sm font-mono text-neutral-400">{currentWord.ipa}</p>
                  <p className="text-xs text-neutral-400 pt-4 flex items-center justify-center gap-1.5">
                    <RotateCw className="w-3.5 h-3.5 text-[#D2F544]" />
                    <span>{ru ? 'Нажмите на карточку, чтобы перевернуть' : 'Tap the card to flip it'}</span>
                  </p>
                </>
              ) : (
                <div className="text-left space-y-3">
                  <div className="border-b border-neutral-800 pb-2">
                    <span className="text-[10px] uppercase font-bold text-neutral-400">{ru ? 'Перевод:' : 'Meaning:'}</span>
                    <h4 className="text-xl font-black text-[#D2F544]">{currentWord.meaningRu}</h4>
                  </div>

                  <div>
                    <span className="text-[10px] uppercase font-bold text-neutral-400">{ru ? 'Определение:' : 'Definition:'}</span>
                    <p className="text-xs text-neutral-300 leading-relaxed font-medium">
                      {currentWord.definitionEn}
                    </p>
                  </div>

                  <div className="p-3 rounded-xl bg-neutral-950/60 border border-neutral-800/60 text-xs text-neutral-300 italic">
                    &ldquo;{currentWord.example}&rdquo;
                  </div>

                  <div className="flex flex-wrap gap-1.5 pt-1">
                    {currentWord.collocations.map((col) => (
                      <span
                        key={col}
                        className="text-[10px] font-semibold px-2 py-0.5 rounded-md bg-neutral-800 text-neutral-300"
                      >
                        {col}
                      </span>
                    ))}
                  </div>
                </div>
              )}
            </div>

            {/* Card Bottom: Progress Info */}
            <div className="flex items-center justify-between text-[11px] text-neutral-400 border-t border-neutral-800/60 pt-3">
              <span>
                {ru ? `Карточка ${currentIndex + 1} из ${activeList.length}` : `Card ${currentIndex + 1} of ${activeList.length}`}
              </span>
              <span>{ru ? <>Интервал памяти: ~{cardProgress.intervalDays} дн.</> : <>Memory interval: ~{cardProgress.intervalDays} d.</>}</span>
            </div>
          </div>

          {/* Rating Buttons (SuperMemo SM-2 Feedback) */}
          {isFlipped && (
            <div className="grid grid-cols-4 gap-2 pt-4">
              <button
                onClick={() => handleGrade(1)}
                className="px-2 py-3 rounded-2xl bg-rose-950/40 hover:bg-rose-900/60 border border-rose-800/60 text-rose-300 text-xs font-bold transition-all text-center cursor-pointer active:scale-95"
              >
                <div className="text-sm font-black">{ru ? 'Снова' : 'Again'}</div>
                <div className="text-[10px] text-rose-400/80">{ru ? 'сброс' : 'reset'}</div>
              </button>

              <button
                onClick={() => handleGrade(3)}
                className="px-2 py-3 rounded-2xl bg-amber-950/40 hover:bg-amber-900/60 border border-amber-800/60 text-amber-300 text-xs font-bold transition-all text-center cursor-pointer active:scale-95"
              >
                <div className="text-sm font-black">{ru ? 'Трудно' : 'Hard'}</div>
                <div className="text-[10px] text-amber-400/80">{ru ? 'короче' : 'shorter'}</div>
              </button>

              <button
                onClick={() => handleGrade(4)}
                className="px-2 py-3 rounded-2xl bg-blue-950/40 hover:bg-blue-900/60 border border-blue-800/60 text-blue-300 text-xs font-bold transition-all text-center cursor-pointer active:scale-95"
              >
                <div className="text-sm font-black">{ru ? 'Хорошо' : 'Good'}</div>
                <div className="text-[10px] text-blue-400/80">{ru ? 'стандарт' : 'standard'}</div>
              </button>

              <button
                onClick={() => handleGrade(5)}
                className="px-2 py-3 rounded-2xl bg-emerald-950/40 hover:bg-emerald-900/60 border border-emerald-800/60 text-emerald-300 text-xs font-bold transition-all text-center cursor-pointer active:scale-95"
              >
                <div className="text-sm font-black">{ru ? 'Легко' : 'Easy'}</div>
                <div className="text-[10px] text-emerald-400/80">{ru ? 'дольше' : 'longer'}</div>
              </button>
            </div>
          )}
        </div>
      ) : null}
    </div>
  );
};
