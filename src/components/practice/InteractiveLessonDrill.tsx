'use client';

import React, { useState, useEffect, useRef, useCallback } from 'react';
import Image from 'next/image';
import { GeneratedCTest, getRandomGeneratedCTest } from '@/lib/generators/cTestGenerator';
import { generateReadSelectBatch, VocabularyItem, generateRandomFillInBlank, GeneratedFillInBlank } from '@/lib/generators/vocabularyGenerator';
import { getRandomDictation, DictationItem, playSynthesizedDictation, evaluateDictationAccuracy } from '@/lib/generators/audioDictationGenerator';
import { getRandomWritingPrompt, WritingPrompt, analyzeWritingVocabulary } from '@/lib/generators/writingPromptGenerator';
import {
  interactiveReadingBank,
  interactiveListeningBank,
  writePhotoBank,
} from '@/data/questionBank';
import { sound } from '@/lib/sound';
import { BentoCard } from '@/components/ui/BentoCard';
import { ServerAssignmentDrill } from '@/components/practice/ServerAssignmentDrill';
import { Button } from '@/components/ui/Button';
import { PillBadge } from '@/components/ui/PillBadge';
import { CountdownTimer } from '@/components/ui/CountdownTimer';
import { api, PracticeAssignment } from '@/lib/api';
import { hasAuthSession } from '@/lib/auth-session';
import { useSettingsStore } from '@/store/useSettingsStore';
import { 
  Sparkles, 
  CheckCircle2, 
  XCircle, 
  RotateCcw, 
  Volume2, 
  Trophy, 
  Lightbulb, 
  AlertCircle, 
  Eye, 
  Mic,
} from 'lucide-react';

interface SpeechRecognitionResultItem {
  transcript: string;
}

interface SpeechRecognitionResultList {
  length: number;
  [index: number]: {
    [index: number]: SpeechRecognitionResultItem;
  };
}

interface SpeechRecognitionEventLike {
  results: SpeechRecognitionResultList;
}

interface SpeechRecognitionLike {
  lang: string;
  continuous: boolean;
  interimResults: boolean;
  onresult: ((evt: SpeechRecognitionEventLike) => void) | null;
  onerror: (() => void) | null;
  start: () => void;
  stop: () => void;
}

type WindowWithSpeech = Window & {
  SpeechRecognition?: new () => SpeechRecognitionLike;
  webkitSpeechRecognition?: new () => SpeechRecognitionLike;
};

interface InteractiveLessonDrillProps {
  lessonSlug: string;
  category: string;
  onDrillCompleted?: () => void;
}

export const InteractiveLessonDrill: React.FC<InteractiveLessonDrillProps> = ({
  lessonSlug,
  onDrillCompleted,
}) => {
  const locale = useSettingsStore((s) => s.locale);
  const ru = locale === 'ru';
  // Map the practice drill to the current 13 DET task types.
  const isReadSelect = lessonSlug === 'read-and-select';
  const isFillBlanks = lessonSlug === 'fill-in-the-blanks';
  const isCTest = lessonSlug === 'read-and-complete';
  const isListenType = lessonSlug === 'listen-and-type';
  const isInteractiveReading = lessonSlug === 'interactive-reading';
  const isInteractiveListening = lessonSlug === 'interactive-listening';
  // Accept the old query slug in bookmarks while using the canonical slug in
  // new links.
  const isPhotoWriting = lessonSlug === 'write-about-photo' || lessonSlug === 'write-about-the-photo';
  const isInteractiveWriting = lessonSlug === 'interactive-writing';
  const isWritingSample = lessonSlug === 'writing-sample';
  const isPhotoSpeaking = lessonSlug === 'speak-about-photo';
  const isReadThenSpeak = lessonSlug === 'read-then-speak';
  const isSpeakingSample = lessonSlug === 'speaking-sample';

  // General State
  const [drillCompleted, setDrillCompleted] = useState(false);
  const practiceLimit = isReadSelect
    ? 75
    : isFillBlanks
      ? 120
      : isCTest
        ? 180
        : isListenType
          ? 180
          : isInteractiveReading
            ? 420
            : isInteractiveListening
              ? 240
              : isPhotoWriting
                ? 180
                : isInteractiveWriting
                  ? 480
                  : isWritingSample
                    ? 300
                    : 0;
  const [practiceTimeLeft, setPracticeTimeLeft] = useState(practiceLimit);
  const [practiceExpired, setPracticeExpired] = useState(false);
  const [assignment, setAssignment] = useState<PracticeAssignment | null>(null);
  const [loadingNextAssignment, setLoadingNextAssignment] = useState(false);
  const [nextAssignmentError, setNextAssignmentError] = useState<string | null>(null);
  const [serverSolvedCount, setServerSolvedCount] = useState(0);
  // A malformed payload (for example an empty object from a proxy) must never
  // crash the drill: without a usable assignment the local mode is used.
  const hasServerAssignment = Boolean(assignment?.assignmentId);
  const [isServerGrading, setIsServerGrading] = useState(false);
  const [serverGradeError, setServerGradeError] = useState<string | null>(null);
  const [serverGradedBadge, setServerGradedBadge] = useState<{ isCorrect: boolean; score: number } | null>(null);

  useEffect(() => {
    if (!practiceLimit) return;
    setPracticeTimeLeft(practiceLimit);
    setPracticeExpired(false);
    const deadline = Date.now() + practiceLimit * 1000;
    const timer = setInterval(() => {
      const remaining = Math.max(0, Math.ceil((deadline - Date.now()) / 1000));
      setPracticeTimeLeft(remaining);
      if (remaining <= 0) {
        clearInterval(timer);
        setPracticeExpired(true);
      }
    }, 250);
    return () => clearInterval(timer);
  }, [lessonSlug, practiceLimit]);

  const assignmentId = assignment?.assignmentId;
  const assignmentQuestionId = assignment?.questionId;

  const persistDrillAttempt = useCallback(async (
    questionType: string,
    userResponse: Record<string, unknown>,
    isCorrect: boolean,
    score: number
  ) => {
    if (!assignmentId) return;
    try {
      const result = await api.recordPracticeAttempt({
        assignmentId,
        questionId: assignmentQuestionId,
        questionType,
        promptContext: `Local drill: ${lessonSlug}`,
        userResponse,
        isCorrect,
        score,
      });
      setServerGradedBadge({ isCorrect: result.isCorrect, score: result.score });
      if (typeof window !== 'undefined') {
        const params = new URLSearchParams(window.location.search);
        const recLogId = params.get('recLogId');
        const recQuestionId = params.get('questionId') || assignmentQuestionId;
        if (recLogId && recQuestionId) {
          void api
            .recordRecommendationOutcome({
              recommendationLogId: recLogId,
              questionId: recQuestionId,
              isCorrect: result.isCorrect,
              score: result.score,
            })
            .catch(() => {});
        }
      }
    } catch {
      // The local result is still shown; the assignment may already be consumed.
    }
  }, [assignmentId, assignmentQuestionId, lessonSlug]);

  // Only issue server assignments for drill types backed by server prompts or open-ended AI/rubric evaluation.
  // Interactive Reading/Listening local banks must not submit mismatched answers to unrelated server assignments.
  const resolvedAssignmentType = isCTest
    ? 'C_TEST'
    : isReadSelect
      ? 'READ_SELECT'
      : isFillBlanks
        ? 'FILL_BLANKS'
        : isListenType
          ? 'LISTEN_TYPE'
          : isPhotoWriting
            ? 'WRITE_PHOTO'
            : isInteractiveWriting || isWritingSample
              ? 'WRITING_SAMPLE'
              : isReadThenSpeak
                ? 'READ_THEN_SPEAK'
                : isPhotoSpeaking || isSpeakingSample
                  ? 'SPEAKING_SAMPLE'
                  : '';

  const loadAssignment = useCallback(async (excludeQuestionId?: string) => {
    if (!resolvedAssignmentType || !hasAuthSession()) return null;
    if (excludeQuestionId) {
      setLoadingNextAssignment(true);
      setNextAssignmentError(null);
    }
    try {
      const asgn = await api.getPracticeAssignment(resolvedAssignmentType, excludeQuestionId);
      if (asgn?.assignmentId) {
        setAssignment(asgn);
        setNextAssignmentError(null);
      }
      return asgn;
    } catch (err: unknown) {
      if (excludeQuestionId) {
        const status = err && typeof err === 'object' && 'status' in err ? Number((err as { status?: number }).status) : 0;
        setNextAssignmentError(
          status === 429
            ? 'Дневной лимит заданий исчерпан. Попробуйте завтра.'
            : 'Не удалось загрузить следующее задание. Попробуйте ещё раз.'
        );
      }
      return null;
    } finally {
      if (excludeQuestionId) {
        setLoadingNextAssignment(false);
      }
    }
  }, [resolvedAssignmentType]);

  useEffect(() => {
    let active = true;
    setAssignment(null);
    setNextAssignmentError(null);
    setServerSolvedCount(0);
    if (!resolvedAssignmentType || !hasAuthSession()) {
      return () => {
        active = false;
      };
    }
    void api
      .getPracticeAssignment(resolvedAssignmentType)
      .then((asgn) => {
        if (active && asgn?.assignmentId) {
          setAssignment(asgn);
        }
      })
      .catch(() => {
        // Guest mode fallback
      });
    return () => {
      active = false;
    };
  }, [resolvedAssignmentType]);

  // 1. C-Test Drill State
  const [cTest, setCTest] = useState<GeneratedCTest>(() => getRandomGeneratedCTest());
  const [cTestInputs, setCTestInputs] = useState<Record<number, string>>({});
  const [cTestChecked, setCTestChecked] = useState(false);
  const [cTestScore, setCTestScore] = useState<number | null>(null);

  // 2. Read & Select Drill State (Text Words)
  const [rsWords, setRsWords] = useState<VocabularyItem[]>(() => generateReadSelectBatch(8));
  const [rsIndex, setRsIndex] = useState(0);
  const [rsAnswers, setRsAnswers] = useState<boolean[]>([]);
  const [rsUserChoices, setRsUserChoices] = useState<boolean[]>([]);
  const [rsFinished, setRsFinished] = useState(false);

  // 4. Fill in the Blanks Drill State
  const [fib, setFib] = useState<GeneratedFillInBlank>(() => generateRandomFillInBlank());
  const [fibInput, setFibInput] = useState('');
  const [fibChecked, setFibChecked] = useState(false);
  const [fibCorrect, setFibCorrect] = useState(false);

  // 5. Listen & Type Drill State (DET: 1 initial play + 2 replays = 3 total)
  const [dictation, setDictation] = useState<DictationItem>(() => getRandomDictation());
  const [dictInput, setDictInput] = useState('');
  const [replaysLeft, setReplaysLeft] = useState(2);
  const [hasStartedAudio, setHasStartedAudio] = useState(false);
  const [isPlayingAudio, setIsPlayingAudio] = useState(false);
  const [dictResult, setDictResult] = useState<ReturnType<typeof evaluateDictationAccuracy> | null>(null);

  // 7. Interactive Reading State
  const [readingBlockIndex, setReadingBlockIndex] = useState(0);
  const currentReadingBlock = interactiveReadingBank[readingBlockIndex % interactiveReadingBank.length];
  const [readingGapChoice, setReadingGapChoice] = useState('');
  const [readingSentenceIdx, setReadingSentenceIdx] = useState<number | null>(null);
  const [readingHighlightDone, setReadingHighlightDone] = useState(false);
  const [readingChecked, setReadingChecked] = useState(false);

  // 8. Interactive Listening State
  const [listeningBlockIndex, setListeningBlockIndex] = useState(0);
  const currentListeningBlock = interactiveListeningBank[listeningBlockIndex % interactiveListeningBank.length];
  const [listeningTurnIdx, setListeningTurnIdx] = useState(0);
  const [listeningChosenTurns, setListeningChosenTurns] = useState<number[]>([]);
  const [listeningFinished, setListeningFinished] = useState(false);

  // 9. Photo Writing State (Write About Photo)
  const [photoWriteIndex, setPhotoWriteIndex] = useState(0);
  const currentPhotoItem = writePhotoBank[photoWriteIndex % writePhotoBank.length];
  const [photoWriteText, setPhotoWriteText] = useState('');
  const [photoWriteAnalysis, setPhotoWriteAnalysis] = useState<ReturnType<typeof analyzeWritingVocabulary> | null>(null);
  const [photoShowModel, setPhotoShowModel] = useState(false);

  // 10. Interactive Writing & Writing Sample State
  const [writingPrompt, setWritingPrompt] = useState<WritingPrompt>(() => getRandomWritingPrompt());
  const [writingText, setWritingText] = useState('');
  const [writingAnalysis, setWritingAnalysis] = useState<ReturnType<typeof analyzeWritingVocabulary> | null>(null);
  const [showModelAnswer, setShowModelAnswer] = useState(false);

  // 11. Speaking Monologues State (Speak About Photo, Read/Listen Speak, Speaking Sample)
  const [speakingSecRemaining, setSpeakingSecRemaining] = useState(0);
  const [isSpeakingActive, setIsSpeakingActive] = useState(false);
  const [speakingTranscript, setSpeakingTranscript] = useState('');
  const [speakingCompleted, setSpeakingCompleted] = useState(false);
  const speakingTimerRef = useRef<NodeJS.Timeout | null>(null);
  const speakingRecognitionRef = useRef<SpeechRecognitionLike | null>(null);
  const speakingTranscriptRef = useRef<string>('');

  // Reset drill state when lesson slug changes
  useEffect(() => {
    setDrillCompleted(false);

    // Reset C-Test
    setCTest(getRandomGeneratedCTest());
    setCTestInputs({});
    setCTestChecked(false);
    setCTestScore(null);

    // Reset Read & Select
    setRsWords(generateReadSelectBatch(8));
    setRsIndex(0);
    setRsAnswers([]);
    setRsUserChoices([]);
    setRsFinished(false);

    // Reset FIB
    setFib(generateRandomFillInBlank());
    setFibInput('');
    setFibChecked(false);
    setFibCorrect(false);

    // Reset Listen & Type
    setDictation(getRandomDictation());
    setDictInput('');
    setReplaysLeft(2);
    setHasStartedAudio(false);
    setIsPlayingAudio(false);
    setDictResult(null);

    // Reset Interactive Reading
    setReadingGapChoice('');
    setReadingSentenceIdx(null);
    setReadingHighlightDone(false);
    setReadingChecked(false);

    // Reset Interactive Listening
    setListeningTurnIdx(0);
    setListeningChosenTurns([]);
    setListeningFinished(false);

    // Reset Photo Writing
    setPhotoWriteText('');
    setPhotoWriteAnalysis(null);
    setPhotoShowModel(false);

    // Reset Essay Writing
    setWritingPrompt(getRandomWritingPrompt());
    setWritingText('');
    setWritingAnalysis(null);
    setShowModelAnswer(false);

    // Reset Speaking
    setIsSpeakingActive(false);
    setSpeakingSecRemaining(0);
    setSpeakingTranscript('');
    setSpeakingCompleted(false);
    if (speakingTimerRef.current) clearInterval(speakingTimerRef.current);
    if (speakingRecognitionRef.current) {
      try { speakingRecognitionRef.current.stop(); } catch {}
    }
  }, [lessonSlug]);

  // -------------------------------------------------------------
  // HANDLERS: C-Test
  // -------------------------------------------------------------
  const handleCTestCheck = async () => {
    let correct = 0;
    cTest.gaps.forEach((gap) => {
      const userVal = (cTestInputs[gap.index] || '').trim().toLowerCase();
      if (userVal === gap.missing.toLowerCase()) correct++;
    });
    setCTestScore(correct);
    setCTestChecked(true);
    const scoreRatio = cTest.gaps.length > 0 ? correct / cTest.gaps.length : 0;
    const clientPassed = correct >= Math.floor(cTest.gaps.length * 0.5);

    setIsServerGrading(true);
    setServerGradeError(null);
    try {
      const res = await api.recordPracticeAttempt({
        assignmentId: assignment?.assignmentId,
        questionId: assignment?.questionId,
        questionType: 'C_TEST',
        promptContext: cTest.title || 'C-Test text reconstruction',
        userResponse: { inputs: cTestInputs, correctCount: correct, total: cTest.gaps.length },
        isCorrect: correct === cTest.gaps.length,
        score: scoreRatio,
      });
      setServerGradedBadge({ isCorrect: res.isCorrect, score: res.score });
      if (res.isCorrect || res.score >= 0.5 || clientPassed) {
        setDrillCompleted(true);
        onDrillCompleted?.();
      }
    } catch {
      if (!hasServerAssignment && clientPassed) {
        setDrillCompleted(true);
        onDrillCompleted?.();
      }
    } finally {
      setIsServerGrading(false);
    }
  };

  const handleCTestReset = () => {
    setCTest(getRandomGeneratedCTest());
    setCTestInputs({});
    setCTestChecked(false);
    setCTestScore(null);
    setServerGradedBadge(null);
    setServerGradeError(null);
  };

  // -------------------------------------------------------------
  // HANDLERS: Read & Select (Text)
  // -------------------------------------------------------------
  const handleRsChoice = (userBelievesReal: boolean) => {
    const currentWord = rsWords[rsIndex];
    const isCorrect = userBelievesReal === currentWord.isReal;
    const newAnswers = [...rsAnswers, isCorrect];
    const newChoices = [...rsUserChoices, userBelievesReal];
    setRsAnswers(newAnswers);
    setRsUserChoices(newChoices);

    if (rsIndex + 1 < rsWords.length) {
      setRsIndex(rsIndex + 1);
    } else {
      setRsFinished(true);
      const correctTotal = newAnswers.filter(Boolean).length;
      const scoreRatio = rsWords.length > 0 ? correctTotal / rsWords.length : 0;
      const clientPassed = correctTotal >= Math.floor(rsWords.length * 0.6);

      setIsServerGrading(true);
      setServerGradeError(null);
      void (async () => {
        try {
          const res = await api.recordPracticeAttempt({
            assignmentId: assignment?.assignmentId,
            questionId: assignment?.questionId,
            questionType: 'READ_SELECT',
            promptContext: 'Read and Select vocabulary drill',
            userResponse: { answers: newAnswers, choices: newChoices, total: rsWords.length },
            isCorrect: correctTotal === rsWords.length,
            score: scoreRatio,
          });
          setServerGradedBadge({ isCorrect: res.isCorrect, score: res.score });
          if (res.isCorrect || res.score >= 0.5 || clientPassed) {
            setDrillCompleted(true);
            onDrillCompleted?.();
          }
        } catch {
          // A failed server submission must not be presented as verified
          // mastery. Local practice remains available only without an
          // assignment (guest/offline mode).
          if (!hasServerAssignment && clientPassed) {
            setDrillCompleted(true);
            onDrillCompleted?.();
          }
        } finally {
          setIsServerGrading(false);
        }
      })();
    }
  };

  const handleRsReset = () => {
    setRsWords(generateReadSelectBatch(8));
    setRsIndex(0);
    setRsAnswers([]);
    setRsUserChoices([]);
    setRsFinished(false);
    setServerGradedBadge(null);
    setServerGradeError(null);
  };

  // -------------------------------------------------------------
  // HANDLERS: Fill in the Blanks
  // -------------------------------------------------------------
  const handleFibCheck = async () => {
    const isOk = fibInput.trim().toLowerCase() === fib.missingLetters.toLowerCase();
    setFibCorrect(isOk);
    setFibChecked(true);

    setIsServerGrading(true);
    setServerGradeError(null);
    try {
      const res = await api.recordPracticeAttempt({
        assignmentId: assignment?.assignmentId,
        questionId: assignment?.questionId,
        questionType: 'FILL_BLANKS',
        promptContext: `${fib.sentenceBefore} [${fib.givenPrefix}...] ${fib.sentenceAfter}`,
        userResponse: { input: fibInput, correctWord: fib.fullWord },
        isCorrect: isOk,
        score: isOk ? 1.0 : 0.0,
      });
      setServerGradedBadge({ isCorrect: res.isCorrect, score: res.score });
      if (res.isCorrect || isOk) {
        setDrillCompleted(true);
        onDrillCompleted?.();
      }
    } catch {
      if (!hasServerAssignment && isOk) {
        setDrillCompleted(true);
        onDrillCompleted?.();
      }
    } finally {
      setIsServerGrading(false);
    }
  };

  const handleFibReset = () => {
    setFib(generateRandomFillInBlank());
    setFibInput('');
    setFibChecked(false);
    setFibCorrect(false);
    setServerGradedBadge(null);
    setServerGradeError(null);
  };

  // -------------------------------------------------------------
  // HANDLERS: Listen & Type
  // -------------------------------------------------------------
  const handlePlayDictation = async () => {
    if (!hasStartedAudio) {
      setHasStartedAudio(true);
      setIsPlayingAudio(true);
      try {
        await playSynthesizedDictation(dictation.sentence);
      } finally {
        setIsPlayingAudio(false);
      }
    } else if (replaysLeft > 0) {
      setReplaysLeft(replaysLeft - 1);
      setIsPlayingAudio(true);
      try {
        await playSynthesizedDictation(dictation.sentence);
      } finally {
        setIsPlayingAudio(false);
      }
    }
  };

  const handleDictCheck = async () => {
    const evalResult = evaluateDictationAccuracy(dictInput, dictation.sentence);
    setDictResult(evalResult);
    const clientPassed = evalResult.similarity >= 0.65;

    setIsServerGrading(true);
    setServerGradeError(null);
    try {
      const res = await api.recordPracticeAttempt({
        assignmentId: assignment?.assignmentId,
        questionId: assignment?.questionId,
        questionType: 'LISTEN_TYPE',
        promptContext: dictation.sentence,
        userResponse: { input: dictInput, similarity: evalResult.similarity },
        isCorrect: evalResult.similarity >= 0.85,
        score: evalResult.similarity,
      });
      setServerGradedBadge({ isCorrect: res.isCorrect, score: res.score });
      if (res.isCorrect || res.score >= 0.65 || clientPassed) {
        setDrillCompleted(true);
        onDrillCompleted?.();
      }
    } catch {
      if (!hasServerAssignment && clientPassed) {
        setDrillCompleted(true);
        onDrillCompleted?.();
      }
    } finally {
      setIsServerGrading(false);
    }
  };

  const handleDictReset = () => {
    setDictation(getRandomDictation());
    setDictInput('');
    setReplaysLeft(2);
    setHasStartedAudio(false);
    setDictResult(null);
    setServerGradedBadge(null);
    setServerGradeError(null);
  };

  // -------------------------------------------------------------
  // HANDLERS: Interactive Reading
  // -------------------------------------------------------------
  const handleReadingCheckAll = () => {
    let score = 0;
    if (readingGapChoice === currentReadingBlock.gapSentence.correct) score += 35;
    if (readingSentenceIdx === currentReadingBlock.sentenceOptions.correctIndex) score += 35;
    if (readingHighlightDone) score += 30;
    setReadingChecked(true);
    void persistDrillAttempt('INTERACTIVE_READING', {
      gapChoice: readingGapChoice,
      sentenceIndex: readingSentenceIdx,
      highlighted: readingHighlightDone,
      score,
    }, score >= 60, score / 100);
    if (score >= 60) {
      setDrillCompleted(true);
      onDrillCompleted?.();
    }
  };

  // -------------------------------------------------------------
  // HANDLERS: Interactive Listening
  // -------------------------------------------------------------
  const currentListenTurn = currentListeningBlock.turns[listeningTurnIdx];

  const handleChooseListenTurn = (choiceIdx: number) => {
    const updated = [...listeningChosenTurns, choiceIdx];
    setListeningChosenTurns(updated);
    if (listeningTurnIdx + 1 < currentListeningBlock.turns.length) {
      setListeningTurnIdx(listeningTurnIdx + 1);
    } else {
      setListeningFinished(true);
      let correct = 0;
      currentListeningBlock.turns.forEach((t, i) => {
        if (updated[i] === t.correctIndex) correct++;
      });
      void persistDrillAttempt('INTERACTIVE_LISTENING', {
        choices: updated,
        correctCount: correct,
        totalTurns: currentListeningBlock.turns.length,
      }, correct >= 2, correct / Math.max(1, currentListeningBlock.turns.length));
      if (correct >= 2) {
        setDrillCompleted(true);
        onDrillCompleted?.();
      }
    }
  };

  // -------------------------------------------------------------
  // HANDLERS: Photo Writing
  // -------------------------------------------------------------
  const handlePhotoWriteAnalyze = () => {
    const analysis = analyzeWritingVocabulary(photoWriteText);
    setPhotoWriteAnalysis(analysis);
    void persistDrillAttempt('WRITE_PHOTO', {
      text: photoWriteText,
      wordCount: analysis.wordCount,
    }, !analysis.isGibberish && analysis.wordCount >= 20, 0.5);
    if (!analysis.isGibberish && analysis.wordCount >= 20) {
      setDrillCompleted(true);
      onDrillCompleted?.();
    }
  };

  // -------------------------------------------------------------
  // HANDLERS: Essay & Sample Writing
  // -------------------------------------------------------------
  const handleWritingAnalyze = () => {
    const analysis = analyzeWritingVocabulary(writingText);
    setWritingAnalysis(analysis);
    void persistDrillAttempt('WRITING_SAMPLE', {
      text: writingText,
      wordCount: analysis.wordCount,
    }, !analysis.isGibberish && analysis.wordCount >= writingPrompt.minWords * 0.5, 0.5);
    if (!analysis.isGibberish && analysis.wordCount >= writingPrompt.minWords * 0.5) {
      setDrillCompleted(true);
      onDrillCompleted?.();
    }
  };

  useEffect(() => {
    return () => {
      if (speakingTimerRef.current) {
        clearInterval(speakingTimerRef.current);
        speakingTimerRef.current = null;
      }
      if (speakingRecognitionRef.current) {
        try {
          speakingRecognitionRef.current.stop();
        } catch {}
        speakingRecognitionRef.current = null;
      }
    };
  }, []);

  // -------------------------------------------------------------
  // HANDLERS: Speaking Monologues (Lessons 14, 15, 16)
  // -------------------------------------------------------------
  const stopSpeakingSession = useCallback(() => {
    setIsSpeakingActive(false);
    if (speakingTimerRef.current) {
      clearInterval(speakingTimerRef.current);
      speakingTimerRef.current = null;
    }
    if (speakingRecognitionRef.current) {
      try { speakingRecognitionRef.current.stop(); } catch {}
      speakingRecognitionRef.current = null;
    }
    const words = (speakingTranscriptRef.current || '').trim().split(/\s+/).filter(Boolean);
    if (words.length >= 5) {
      const speakType = isReadThenSpeak ? 'READ_THEN_SPEAK' : 'SPEAKING_SAMPLE';
      void persistDrillAttempt(speakType, {
        transcript: speakingTranscriptRef.current,
        durationSec: 60,
      }, true, 0.5);
      setSpeakingCompleted(true);
      setDrillCompleted(true);
      onDrillCompleted?.();
    } else {
      setSpeakingCompleted(false);
      setSpeakingTranscript('Речь не распознана или сказано менее 5 слов. Попробуйте записать ответ ещё раз.');
    }
  }, [isReadThenSpeak, onDrillCompleted, persistDrillAttempt]);

  const stopSpeakingSessionRef = useRef(stopSpeakingSession);
  useEffect(() => {
    stopSpeakingSessionRef.current = stopSpeakingSession;
  }, [stopSpeakingSession]);

  const startSpeakingTimer = (durationSeconds: number) => {
    if (speakingTimerRef.current) {
      clearInterval(speakingTimerRef.current);
      speakingTimerRef.current = null;
    }
    if (speakingRecognitionRef.current) {
      try { speakingRecognitionRef.current.stop(); } catch {}
      speakingRecognitionRef.current = null;
    }
    setIsSpeakingActive(true);
    setSpeakingSecRemaining(durationSeconds);
    speakingTranscriptRef.current = '';
    setSpeakingTranscript('');
    setSpeakingCompleted(false);

    // Audio recording via SpeechRecognition if available
    const win = typeof window !== 'undefined' ? (window as unknown as WindowWithSpeech) : null;
    const SpeechRecognition = win?.SpeechRecognition || win?.webkitSpeechRecognition;
    if (SpeechRecognition) {
      try {
        const rec = new SpeechRecognition();
        rec.lang = 'en-US';
        rec.continuous = true;
        rec.interimResults = true;
        rec.onresult = (evt: SpeechRecognitionEventLike) => {
          let fullText = '';
          for (let i = 0; i < evt.results.length; ++i) {
            fullText += evt.results[i][0].transcript + ' ';
          }
          const text = fullText.trim();
          speakingTranscriptRef.current = text;
          setSpeakingTranscript(text);
        };
        speakingRecognitionRef.current = rec;
        rec.start();
      } catch {}
    }

    const deadline = Date.now() + durationSeconds * 1000;
    speakingTimerRef.current = setInterval(() => {
      const remaining = Math.max(0, Math.ceil((deadline - Date.now()) / 1000));
      setSpeakingSecRemaining(remaining);
      if (remaining <= 0) {
        stopSpeakingSessionRef.current();
      }
    }, 250);
  };

  if (
    assignment &&
    ['READ_SELECT', 'FILL_BLANKS', 'C_TEST', 'LISTEN_TYPE'].includes(assignment.questionType)
  ) {
    return (
      <ServerAssignmentDrill
        key={assignment.assignmentId}
        assignment={assignment}
        solvedCount={serverSolvedCount}
        loadingNext={loadingNextAssignment}
        nextError={nextAssignmentError}
        onSubmitted={() => setServerSolvedCount((count) => count + 1)}
        onCompleted={onDrillCompleted}
        onNextAssignment={async () => {
          await loadAssignment(assignment.questionId);
        }}
      />
    );
  }

  return (
    <div className="mt-12 pt-8 border-t border-neutral-200">
      <div className="flex items-center justify-between mb-6">
        <div className="flex items-center gap-3">
          <div className="w-10 h-10 rounded-2xl bg-[#D2F544] flex items-center justify-center text-black font-black shadow-sm">
            <Sparkles className="w-5 h-5" />
          </div>
          <div>
            <h3 className="text-xl font-black text-neutral-900 flex items-center gap-2">
              Интерактивная практика (Live Task Drill)
            </h3>
            <p className="text-xs text-neutral-500 font-medium">
              Отработайте именно этот тип экзаменационного задания Duolingo в реальном времени с проверкой
            </p>
          </div>
        </div>

        {drillCompleted && (
          <PillBadge variant="mint">
            <CheckCircle2 className="w-3.5 h-3.5 mr-1 text-[#0C2418]" />{' '}
            {serverGradedBadge ? 'Практика сдана!' : 'Локальная тренировка завершена'}
          </PillBadge>
        )}
      </div>

      <BentoCard variant="light" className="p-6 rounded-3xl border border-neutral-200/80 shadow-md">
        {/* Server Authoritative status banner */}
        <div className="flex flex-wrap items-center justify-between gap-2 mb-6 pb-4 border-b border-neutral-200/80 text-xs">
          <div className="flex items-center gap-2">
            <span className={`w-2.5 h-2.5 rounded-full ${hasServerAssignment ? 'bg-emerald-500 ring-2 ring-emerald-200' : 'bg-neutral-300'}`} />
            <span className="font-semibold text-neutral-800">
              {hasServerAssignment ? `Серверное задание #${String(assignment?.assignmentId).slice(0, 8)}` : 'Локальный режим практики'}
            </span>
            {assignment?.cefrLevel && (
              <span className="text-[10px] font-bold px-1.5 py-0.5 rounded bg-neutral-100 text-neutral-600 border border-neutral-200">
                {assignment.cefrLevel}
              </span>
            )}
          </div>
          <div className="flex items-center gap-2">
            {isServerGrading && (
              <span className="inline-flex items-center gap-1.5 text-amber-700 font-medium animate-pulse">
                <span className="w-2 h-2 rounded-full bg-amber-500" />
                Серверная проверка...
              </span>
            )}
            {serverGradedBadge && (
              <span className="inline-flex items-center gap-1 px-2.5 py-1 rounded-full text-xs font-bold bg-emerald-50 text-emerald-800 border border-emerald-200">
                <CheckCircle2 className="w-3.5 h-3.5 text-emerald-600" />
                Оценка backend: {Math.round(serverGradedBadge.score * 100)}%
              </span>
            )}
            {serverGradeError && (
              <span className="inline-flex items-center gap-1 px-2.5 py-1 rounded-full text-xs font-bold bg-rose-50 text-rose-800 border border-rose-200">
                <AlertCircle className="w-3.5 h-3.5 text-rose-600" />
                {serverGradeError}
              </span>
            )}
            {practiceLimit > 0 && (
              <CountdownTimer
                seconds={practiceTimeLeft}
                totalSeconds={practiceLimit}
                tone="practice"
                warnAt={Math.min(60, Math.max(10, practiceLimit / 2))}
                criticalAt={Math.min(10, Math.max(3, practiceLimit / 4))}
              />
            )}
            {practiceExpired && (
              <span className="text-[10px] font-bold text-amber-800">
                {lessonSlug.includes('writing') || lessonSlug.includes('read') ? 'Время вышло — можно завершить' : 'Время вышло'}
              </span>
            )}
          </div>
        </div>
        
        {/* ========================================================================= */}
        {/* LESSON 3: READ AND SELECT (Text Words) */}
        {/* ========================================================================= */}
        {isReadSelect && (
          <div>
            {!rsFinished ? (
              <div className="text-center py-6">
                <div className="text-xs font-bold text-neutral-400 mb-2">
                  {ru
                    ? `Слово ${rsIndex + 1} из ${rsWords.length} · Сложность ${rsWords[rsIndex].difficulty}`
                    : `Word ${rsIndex + 1} of ${rsWords.length} · Level ${rsWords[rsIndex].difficulty}`}
                </div>
                <div className="text-3xl sm:text-4xl font-black text-neutral-900 tracking-wider mb-8">
                  {rsWords[rsIndex].word}
                </div>

                <div className="flex justify-center gap-4 max-w-sm mx-auto">
                  <Button
                    variant="outline"
                    className="flex-1 border-neutral-300 hover:border-red-500 text-red-700 font-bold py-3 text-sm cursor-pointer"
                    onClick={() => handleRsChoice(false)}
                  >
                    <XCircle className="w-4 h-4 mr-1.5" /> {ru ? 'Фейк (No)' : 'Fake (No)'}
                  </Button>
                  <Button
                    className="flex-1 bg-[#D2F544] text-neutral-900 font-bold hover:bg-[#c3e839] py-3 text-sm cursor-pointer"
                    onClick={() => handleRsChoice(true)}
                  >
                    <CheckCircle2 className="w-4 h-4 mr-1.5" /> {ru ? 'Реальное (Yes)' : 'Real (Yes)'}
                  </Button>
                </div>
              </div>
            ) : (
              <div>
                <div className="text-center py-4 mb-4">
                  <Trophy className="w-10 h-10 text-amber-500 mx-auto mb-2" />
                  <h4 className="text-lg font-black text-neutral-900">
                    {ru ? 'Раунд завершен!' : 'Round complete!'}
                  </h4>
                  <p className="text-xs text-neutral-600">
                    {ru ? (
                      <>
                        Верно отвечено: <b>{rsAnswers.filter(Boolean).length} из {rsWords.length} слов</b>
                      </>
                    ) : (
                      <>
                        Correct answers: <b>{rsAnswers.filter(Boolean).length} of {rsWords.length} words</b>
                      </>
                    )}
                  </p>
                </div>

                <div className="bg-white rounded-2xl border border-neutral-200 overflow-hidden mb-5">
                  <div className="px-4 py-3 bg-neutral-50 border-b border-neutral-200 font-bold text-xs uppercase tracking-wider text-neutral-600">
                    {ru ? 'Детальный разбор каждого слова:' : 'Word-by-word breakdown:'}
                  </div>
                  <div className="divide-y divide-neutral-200">
                    {rsWords.map((item, idx) => {
                      const isCorrect = rsAnswers[idx];
                      const userChoice = rsUserChoices[idx];
                      return (
                        <div key={idx} className="p-4 flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3 text-xs">
                          <div className="flex-1">
                            <div className="flex items-center gap-2">
                              <span className="text-base font-black text-neutral-900">{item.word}</span>
                              <span className={`px-2 py-0.5 rounded-full text-[10px] font-black ${
                                item.isReal ? 'bg-green-100 text-green-900' : 'bg-amber-100 text-amber-900'
                              }`}>
                                {item.isReal
                                  ? ru
                                    ? 'Реальное слово (C1/C2)'
                                    : 'Real word (C1/C2)'
                                  : ru
                                    ? 'DET Trap (Псевдослово)'
                                    : 'DET Trap (Pseudo-word)'}
                              </span>
                            </div>
                            <p className="text-neutral-600 mt-1 text-xs leading-relaxed">{item.definition}</p>
                          </div>
                          <div className="text-right whitespace-nowrap">
                            <span className={`font-bold px-2.5 py-1 rounded-lg text-xs ${
                              isCorrect ? 'bg-green-100 text-green-800' : 'bg-red-100 text-red-800'
                            }`}>
                              {isCorrect
                                ? ru
                                  ? '✓ Верно'
                                  : '✓ Correct'
                                : ru
                                  ? `✕ Ошибка (Вы: ${userChoice ? 'Yes' : 'No'})`
                                  : `✕ Incorrect (You: ${userChoice ? 'Yes' : 'No'})`}
                            </span>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </div>

                <div className="flex justify-center">
                  <Button size="md" onClick={handleRsReset}>
                    <RotateCcw className="w-3.5 h-3.5 mr-1.5" /> Тренировать еще 8 слов
                  </Button>
                </div>
              </div>
            )}
          </div>
        )}

        {/* ========================================================================= */}
        {/* LESSON 5: FILL IN THE BLANKS */}
        {/* ========================================================================= */}
        {isFillBlanks && (
          <div>
            <div className="flex items-center justify-between mb-4">
              <span className="text-xs font-bold text-neutral-500 uppercase tracking-wider">
                Fill in the Blanks · Уровень {fib.difficulty}
              </span>
              <Button size="sm" variant="ghost" onClick={handleFibReset} className="text-xs cursor-pointer">
                <RotateCcw className="w-3 h-3 mr-1" /> Другое предложение
              </Button>
            </div>

            <div className="bg-white p-6 rounded-2xl border border-neutral-200 text-lg leading-relaxed text-neutral-900">
              {fib.sentenceBefore}
              <span className="font-black text-[#0C2418] bg-[#E3F8ED] px-2 py-0.5 rounded-lg border border-[#0C2418]/20 mx-1">
                {fib.givenPrefix}
                <input
                  type="text"
                  maxLength={fib.missingLetters.length}
                  value={fibInput}
                  disabled={fibChecked}
                  onChange={(e) => setFibInput(e.target.value)}
                  placeholder={'_'.repeat(fib.missingLetters.length)}
                  style={{ width: `${Math.max(2, fib.missingLetters.length * 1.1)}rem` }}
                  className="bg-transparent text-center font-black outline-none border-b-2 border-black tracking-widest"
                />
              </span>
              {fib.sentenceAfter}
            </div>

            <div className="mt-4 flex items-center justify-between text-xs text-neutral-500">
              <span>
                Длина недостающей части: <b>{fib.missingLetters.length} букв</b> (Американский спеллинг)
              </span>

              {!fibChecked ? (
                <Button size="sm" onClick={handleFibCheck}>Проверить</Button>
              ) : (
                <Button size="sm" variant="outline" onClick={handleFibReset}>Следующее задание</Button>
              )}
            </div>

            {fibChecked && (
              <div className={`mt-4 p-4 rounded-2xl border text-xs leading-relaxed ${
                fibCorrect ? 'bg-green-50 border-green-200 text-green-900' : 'bg-red-50 border-red-200 text-red-900'
              }`}>
                <div className="font-bold text-sm mb-1 flex items-center gap-1.5">
                  {fibCorrect ? '✓ Абсолютно верно!' : `✕ Неверно. Правильное слово: "${fib.fullWord}"`}
                </div>
                <p>{fib.explanation}</p>
              </div>
            )}
          </div>
        )}

        {/* ========================================================================= */}
        {/* LESSON 6: READ AND COMPLETE (C-Test) */}
        {/* ========================================================================= */}
        {isCTest && (
          <div>
            <div className="flex items-center justify-between mb-4">
              <div>
                <span className="text-xs font-bold text-neutral-700 uppercase tracking-wider">
                  Академический текст: {cTest.title}
                </span>
                <span className="ml-2 text-[10px] font-black bg-neutral-100 text-neutral-700 px-2 py-0.5 rounded-full border border-neutral-200">
                  Уровень {cTest.difficulty} · Пропусков: {cTest.gaps.length}
                </span>
              </div>
              <Button size="sm" variant="ghost" onClick={handleCTestReset} className="text-xs">
                <RotateCcw className="w-3 h-3 mr-1" /> Новый текст
              </Button>
            </div>

            <div className="bg-white p-6 sm:p-8 rounded-2xl border border-neutral-200 text-base sm:text-lg leading-loose text-neutral-800">
              {cTest.segments.map((segment, idx) => {
                if (segment.type === 'text') {
                  return <span key={idx}>{segment.content}</span>;
                }
                const gap = segment.gap;
                const userVal = cTestInputs[gap.index] || '';
                const isExact = userVal.trim().toLowerCase() === gap.missing.toLowerCase();

                return (
                  <span key={idx} className="inline-flex items-center mx-1 align-baseline">
                    <span className="font-black text-neutral-900">{gap.prefix}</span>
                    <input
                      type="text"
                      maxLength={gap.missing.length}
                      value={userVal}
                      disabled={cTestChecked}
                      onChange={(e) => {
                        setCTestInputs({ ...cTestInputs, [gap.index]: e.target.value });
                      }}
                      placeholder={'_'.repeat(gap.missing.length)}
                      style={{ width: `${Math.max(2, gap.missing.length * 1.05)}rem` }}
                      className={`text-center font-bold px-1 py-0.5 border-b-2 outline-none transition-all ${
                        cTestChecked
                          ? isExact
                            ? 'border-green-500 bg-green-100 text-green-900 font-black'
                            : 'border-red-500 bg-red-100 text-red-900 line-through'
                          : 'border-neutral-400 focus:border-[#0C2418] bg-neutral-50/80 focus:bg-white'
                      }`}
                    />
                    {gap.suffix && <span className="font-semibold text-neutral-900">{gap.suffix}</span>}
                  </span>
                );
              })}
            </div>

            {cTestChecked ? (
              <div className="mt-6 space-y-4">
                <div className="p-5 bg-neutral-100 rounded-2xl border border-neutral-200 flex flex-col sm:flex-row items-start sm:items-center justify-between gap-4">
                  <div>
                    <div className="text-base font-black text-neutral-900 flex items-center gap-2">
                      <Trophy className="w-5 h-5 text-amber-500" />
                      Результат: {cTestScore} из {cTest.gaps.length} верных слов
                    </div>
                    <p className="text-xs text-neutral-600 mt-1">
                      {cTestScore! >= Math.floor(cTest.gaps.length * 0.7)
                        ? '🎉 Отличный результат! Контекст понят правильно.'
                        : '💡 Ознакомьтесь с разбором пропущенных слов ниже и попробуйте еще раз.'}
                    </p>
                  </div>
                  <Button size="sm" onClick={handleCTestReset}>
                    <RotateCcw className="w-3.5 h-3.5 mr-1" /> Следующий текст
                  </Button>
                </div>

                <div className="bg-white p-5 rounded-2xl border border-neutral-200">
                  <h4 className="text-xs font-bold uppercase tracking-wider text-neutral-500 mb-3">
                    Детальный разбор каждого пропуска:
                  </h4>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
                    {cTest.gaps.map((g) => {
                      const userVal = (cTestInputs[g.index] || '').trim().toLowerCase();
                      const isCorrect = userVal === g.missing.toLowerCase();
                      return (
                        <div
                          key={g.index}
                          className={`p-3 rounded-xl border flex items-center justify-between ${
                            isCorrect ? 'bg-green-50 border-green-200 text-green-900' : 'bg-red-50 border-red-200 text-red-900'
                          }`}
                        >
                          <div>
                            <span className="font-bold text-sm">{g.fullWord}</span>
                            <span className="text-[11px] block text-neutral-600">
                              Дано: <b>{g.prefix}</b> + вставить: <b>{g.missing}</b>
                            </span>
                          </div>
                          <div className="text-right">
                            {isCorrect ? (
                              <span className="font-bold text-green-700">✓ Верно</span>
                            ) : (
                              <span className="font-bold text-red-700">Введено: &quot;{userVal || '—'}&quot;</span>
                            )}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </div>
              </div>
            ) : (
              <div className="mt-5 flex justify-end">
                <Button size="md" onClick={handleCTestCheck}>Проверить ответы</Button>
              </div>
            )}
          </div>
        )}

        {/* ========================================================================= */}
        {/* LESSON 7: LISTEN AND TYPE */}
        {/* ========================================================================= */}
        {isListenType && (
          <div>
            <div className="flex items-center justify-between mb-4">
              <div>
                <span className="text-xs font-bold text-neutral-700 uppercase tracking-wider">
                  Диктант · {dictation.topic}
                </span>
                <span className="ml-2 text-[10px] font-black bg-neutral-100 text-neutral-700 px-2 py-0.5 rounded-full border border-neutral-200">
                  {dictation.difficulty}
                </span>
              </div>
              <div className="text-xs font-bold text-neutral-600">
                Повторов осталось: <b className="text-neutral-900">{replaysLeft} из 2</b>
              </div>
            </div>

            <div className="flex flex-col sm:flex-row items-start sm:items-center gap-4 mb-4">
              <Button
                onClick={handlePlayDictation}
                disabled={isPlayingAudio || (hasStartedAudio && replaysLeft === 0)}
                className="bg-[#D2F544] text-neutral-900 font-bold hover:bg-[#c3e839]"
              >
                <Volume2 className="w-5 h-5 mr-2" />
                {isPlayingAudio
                  ? 'Воспроизведение...'
                  : !hasStartedAudio
                  ? 'Слушать аудио (1-й раз)'
                  : `Повторить аудио (${replaysLeft} повтора)`}
              </Button>
              <span className="text-xs text-neutral-500">
                По регламенту DET доступно 1 основное прослушивание и до 2 повторов (всего 3).
              </span>
            </div>

            <textarea
              rows={2}
              value={dictInput}
              disabled={!!dictResult}
              onChange={(e) => setDictInput(e.target.value)}
              placeholder="Напечатайте услышанное предложение строго на английском..."
              className="w-full p-4 rounded-xl border border-neutral-300 font-medium text-neutral-900 focus:outline-none focus:border-black text-sm"
            />

            {dictResult ? (
              <div className="mt-4 p-5 bg-neutral-50 rounded-2xl border border-neutral-200 space-y-3">
                <div className="flex items-center justify-between">
                  <div className="text-sm font-black text-neutral-900 flex items-center gap-2">
                    <Trophy className="w-4 h-4 text-amber-500" /> Точность совпадения: {Math.round(dictResult.similarity * 100)}%
                  </div>
                  <Button size="sm" variant="outline" onClick={handleDictReset}>
                    <RotateCcw className="w-3.5 h-3.5 mr-1" /> Новый диктант
                  </Button>
                </div>

                <div>
                  <div className="text-[11px] font-bold text-neutral-500 uppercase tracking-wider mb-1.5">
                    Пословный разбор:
                  </div>
                  <div className="flex flex-wrap gap-1.5 p-3 bg-white rounded-xl border border-neutral-200 text-xs">
                    {dictResult.wordDiff.map((wd, i) => (
                      <span
                        key={i}
                        className={`px-2 py-1 rounded font-bold ${
                          wd.status === 'correct'
                            ? 'bg-green-100 text-green-900 border border-green-300'
                            : wd.status === 'missing'
                            ? 'bg-amber-100 text-amber-900 border border-amber-300 line-through'
                            : 'bg-red-100 text-red-900 border border-red-300'
                        }`}
                        title={wd.status === 'missing' ? 'Пропущено слово' : wd.user ? `Ваш ввод: ${wd.user}` : ''}
                      >
                        {wd.expected || wd.user}
                      </span>
                    ))}
                  </div>
                </div>

                <div className="text-xs text-neutral-700 bg-white p-3 rounded-xl border border-neutral-200">
                  <span className="font-bold block text-neutral-900 mb-0.5">Оригинал: &quot;{dictation.sentence}&quot;</span>
                  <span className="text-neutral-500">Перевод: {dictation.translationRu}</span>
                </div>
              </div>
            ) : (
              <div className="mt-4 flex justify-end">
                <Button size="sm" onClick={handleDictCheck}>Проверить диктант</Button>
              </div>
            )}
          </div>
        )}

        {/* ========================================================================= */}
        {/* LESSON 9: INTERACTIVE READING */}
        {/* ========================================================================= */}
        {isInteractiveReading && (
          <div>
            <div className="flex items-center justify-between mb-4">
              <div>
                <span className="text-xs font-bold text-neutral-700 uppercase tracking-wider">
                  Interactive Reading · {currentReadingBlock.passageTitle}
                </span>
                <span className="ml-2 text-[10px] font-black bg-neutral-100 text-neutral-700 px-2 py-0.5 rounded-full border border-neutral-200">
                  {currentReadingBlock.difficulty}
                </span>
              </div>
              <Button
                size="sm"
                variant="ghost"
                onClick={() => {
                  setReadingBlockIndex((prev) => prev + 1);
                                setReadingGapChoice('');
                  setReadingSentenceIdx(null);
                  setReadingHighlightDone(false);
                  setReadingChecked(false);
                }}
                className="text-xs"
              >
                <RotateCcw className="w-3 h-3 mr-1" /> Другой отрывок
              </Button>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
              {/* Passage Column */}
              <div className="bg-[#111315] text-neutral-200 p-6 rounded-2xl text-xs sm:text-sm leading-relaxed border border-neutral-800 max-h-[380px] overflow-y-auto">
                <h4 className="font-bold text-[#D2F544] uppercase mb-3 text-xs tracking-wider">
                  Академический текст:
                </h4>
                <p className="mb-4">{currentReadingBlock.passageText}</p>

                <div className="p-3 bg-neutral-900 rounded-xl border border-neutral-700/60 text-xs">
                  <span className="font-bold text-amber-300 block mb-1">Задание на выделение факта:</span>
                  <p className="text-neutral-400 mb-2">{currentReadingBlock.highlightPrompt}</p>
                  <button
                    onClick={() => setReadingHighlightDone(true)}
                    className={`p-2.5 rounded-lg border text-left w-full transition-all cursor-pointer ${
                      readingHighlightDone
                        ? 'bg-[#D2F544]/20 border-[#D2F544] text-[#D2F544] font-bold'
                        : 'bg-neutral-800 border-neutral-700 hover:border-neutral-500 text-neutral-300'
                    }`}
                  >
                    &ldquo;{currentReadingBlock.highlightCorrectSubstring}&rdquo;
                  </button>
                </div>
              </div>

              {/* Questions Column */}
              <div className="space-y-4">
                {/* 1. Missing Gap */}
                <div className="bg-white p-4 rounded-2xl border border-neutral-200 text-xs">
                  <span className="font-bold text-neutral-900 block mb-2">
                    1. Выберите слово для заполнения пропуска в предложении:
                  </span>
                  <p className="text-neutral-700 mb-2">
                    {currentReadingBlock.gapSentence.before}{' '}
                    <select
                      value={readingGapChoice}
                      onChange={(e) => setReadingGapChoice(e.target.value)}
                      className="inline-block bg-neutral-100 border border-neutral-300 rounded px-2 py-1 font-bold text-neutral-900"
                    >
                      <option value="">(выбрать)</option>
                      {currentReadingBlock.gapSentence.options.map((opt) => (
                        <option key={opt} value={opt}>{opt}</option>
                      ))}
                    </select>{' '}
                    {currentReadingBlock.gapSentence.after}
                  </p>
                </div>

                {/* 2. Sentence Insertion */}
                <div className="bg-white p-4 rounded-2xl border border-neutral-200 text-xs">
                  <span className="font-bold text-neutral-900 block mb-2">
                    2. Выберите предложение, наиболее подходящее по смыслу в текст:
                  </span>
                  <div className="space-y-2">
                    {currentReadingBlock.sentenceOptions.options.map((opt, idx) => (
                      <button
                        key={idx}
                        onClick={() => setReadingSentenceIdx(idx)}
                        className={`w-full text-left p-2.5 rounded-xl border text-xs transition-all cursor-pointer ${
                          readingSentenceIdx === idx
                            ? 'bg-[#D2F544] border-black text-black font-bold'
                            : 'bg-neutral-50 border-neutral-200 text-neutral-800 hover:bg-neutral-100'
                        }`}
                      >
                        {opt}
                      </button>
                    ))}
                  </div>
                </div>

                <div className="flex justify-end">
                  <Button size="sm" onClick={handleReadingCheckAll}>Проверить ответы</Button>
                </div>
              </div>
            </div>

            {readingChecked && (
              <div className="mt-4 p-4 bg-neutral-100 rounded-2xl border border-neutral-200 text-xs text-neutral-800 flex items-center justify-between">
                <span>
                  Пропуск: {readingGapChoice === currentReadingBlock.gapSentence.correct ? '✓ Верно' : '✕ Ошибка'} · 
                  Вставка предложения: {readingSentenceIdx === currentReadingBlock.sentenceOptions.correctIndex ? ' ✓ Верно' : ' ✕ Ошибка'} · 
                  Выделение: {readingHighlightDone ? ' ✓ Выполнено' : ' ✕ Не выбрано'}
                </span>
                <span className="font-black text-emerald-800">Блок проверен</span>
              </div>
            )}
          </div>
        )}

        {/* ========================================================================= */}
        {/* LESSON 10: INTERACTIVE LISTENING (Dialogue Interaction) */}
        {/* ========================================================================= */}
        {isInteractiveListening && (
          <div>
            <div className="flex items-center justify-between mb-4">
              <div>
                <span className="text-xs font-bold text-neutral-700 uppercase tracking-wider">
                  Interactive Listening · Диалог с преподавателем
                </span>
                <span className="ml-2 text-[10px] font-black bg-neutral-100 text-neutral-700 px-2 py-0.5 rounded-full border border-neutral-200">
                  Реплика {Math.min(listeningTurnIdx + 1, currentListeningBlock.turns.length)} из {currentListeningBlock.turns.length}
                </span>
              </div>
              <Button
                size="sm"
                variant="ghost"
                onClick={() => {
                  setListeningBlockIndex((prev) => prev + 1);
                  setListeningTurnIdx(0);
                  setListeningChosenTurns([]);
                  setListeningFinished(false);
                }}
                className="text-xs"
              >
                <RotateCcw className="w-3 h-3 mr-1" /> Другой диалог
              </Button>
            </div>

            {/* Scenario Header */}
            <div className="p-4 bg-neutral-100 rounded-2xl border border-neutral-200 text-xs text-neutral-700 mb-4">
              <strong className="text-neutral-900 block mb-1">Сценарий общения:</strong>
              {currentListeningBlock.scenario}
            </div>

            {!listeningFinished && currentListenTurn ? (
              <div className="space-y-4">
                {/* Audio line box */}
                <div className="p-5 bg-neutral-900 rounded-2xl border border-neutral-800 text-white flex items-center gap-4">
                  <button
                    onClick={() => sound.speakEnglish(currentListenTurn.speakerAudioText)}
                    className="w-12 h-12 rounded-xl bg-[#D2F544] text-[#0C2418] flex items-center justify-center shrink-0 hover:scale-105 active:scale-95 transition-transform cursor-pointer"
                  >
                    <Volume2 className="w-6 h-6" />
                  </button>
                  <div>
                    <span className="text-xs font-bold text-[#D2F544] block mb-0.5">{currentListenTurn.speaker}</span>
                    <p className="text-sm italic text-neutral-200">&ldquo;{currentListenTurn.speakerAudioText}&rdquo;</p>
                  </div>
                </div>

                {/* 4 Choices */}
                <div className="space-y-2">
                  <span className="text-xs font-bold text-neutral-500 uppercase tracking-wider block">
                    Выберите академически подходящий ответ:
                  </span>
                  {currentListenTurn.options.map((opt, optIdx) => (
                    <button
                      key={optIdx}
                      onClick={() => handleChooseListenTurn(optIdx)}
                      className="w-full text-left p-3.5 rounded-xl bg-white hover:bg-[#D2F544] hover:text-[#0C2418] text-[#0E1012] font-semibold text-xs sm:text-sm border border-neutral-200 transition-all cursor-pointer shadow-sm active:scale-[0.99]"
                    >
                      {opt}
                    </button>
                  ))}
                </div>
              </div>
            ) : (
              <div className="text-center py-6 bg-white rounded-2xl border border-neutral-200">
                <Trophy className="w-10 h-10 text-amber-500 mx-auto mb-2" />
                <h4 className="text-base font-black text-neutral-900">Диалог успешно завершен!</h4>
                <p className="text-xs text-neutral-600 mt-1 mb-4">
                  Все реплики академической беседы прослушаны и сопоставлены.
                </p>
                <div className="p-4 bg-neutral-50 rounded-xl max-w-lg mx-auto border border-neutral-200 text-xs text-left mb-4">
                  <span className="font-bold text-neutral-900 block mb-1">Финальная инструкция DET:</span>
                  {currentListeningBlock.summaryPrompt}
                </div>
                <Button size="sm" onClick={() => {
                  setListeningTurnIdx(0);
                  setListeningChosenTurns([]);
                  setListeningFinished(false);
                }}>
                  Пройти диалог заново
                </Button>
              </div>
            )}
          </div>
        )}

        {/* ========================================================================= */}
        {/* LESSON 11: WRITE ABOUT PHOTO */}
        {/* ========================================================================= */}
        {isPhotoWriting && (
          <div>
            <div className="flex items-center justify-between mb-4">
              <span className="text-xs font-bold text-neutral-500 uppercase tracking-wider">
                Write About the Photo · Описание изображения за 60 секунд
              </span>
              <Button
                size="sm"
                variant="ghost"
                onClick={() => {
                  setPhotoWriteIndex((prev) => prev + 1);
                  setPhotoWriteText('');
                  setPhotoWriteAnalysis(null);
                  setPhotoShowModel(false);
                }}
                className="text-xs cursor-pointer"
              >
                <RotateCcw className="w-3 h-3 mr-1" /> Новое изображение
              </Button>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-6 mb-4">
              {/* Photo */}
              <div className="rounded-2xl overflow-hidden border border-neutral-200 bg-neutral-100 flex items-center justify-center p-2 max-h-72">
                <Image
                  src={currentPhotoItem.imageUrl}
                  alt={currentPhotoItem.altText}
                  width={640}
                  height={420}
                  unoptimized
                  className="max-h-64 w-auto rounded-xl object-contain shadow-sm"
                />
              </div>

              {/* Instructions and Textarea */}
              <div className="flex flex-col justify-between">
                <div>
                  <div className="p-3 bg-neutral-50 rounded-xl border border-neutral-200 text-xs text-neutral-700 mb-3">
                    <span className="font-bold text-neutral-900 block mb-0.5">Регламент DET:</span>
                    Напишите минимум 1–3 развернутых предложения с описанием переднего плана, действий и обстановки (рекомендуется 25+ слов).
                  </div>

                  <textarea
                    rows={4}
                    value={photoWriteText}
                    onChange={(e) => setPhotoWriteText(e.target.value)}
                    placeholder="This photograph showcases a professional working inside..."
                    className="w-full p-3.5 rounded-xl border border-neutral-300 font-medium text-neutral-900 focus:outline-none focus:border-black text-xs sm:text-sm"
                  />
                </div>

                <div className="mt-3 flex items-center justify-between text-xs text-neutral-500">
                  <span>Слов: <b>{photoWriteText.trim().split(/\s+/).filter(Boolean).length}</b> / мин. 20</span>
                  <div className="flex items-center gap-2">
                    <Button size="sm" variant="ghost" onClick={() => setPhotoShowModel(!photoShowModel)}>
                      <Eye className="w-3.5 h-3.5 mr-1" /> {photoShowModel ? 'Скрыть' : 'Образец C1'}
                    </Button>
                    <Button size="sm" onClick={handlePhotoWriteAnalyze}>Проверить описание</Button>
                  </div>
                </div>
              </div>
            </div>

            {/* Analysis & Model */}
            {photoWriteAnalysis && (
              <div className="mt-4 p-4 bg-neutral-50 rounded-2xl border border-neutral-200 space-y-2 text-xs">
                {photoWriteAnalysis.isGibberish ? (
                  <p className="text-red-700 font-bold">⚠️ Обнаружен бессмысленный набор символов.</p>
                ) : (
                  <div>
                    <span className="font-bold text-emerald-800 block mb-1">✓ Локальная проверка текста:</span>
                    <p className="text-neutral-700">Объем: {photoWriteAnalysis.wordCount} слов. Это не оценка DET и не сохраняется на сервере.</p>
                  </div>
                )}
              </div>
            )}

            {photoShowModel && (
              <div className="mt-4 p-4 bg-[#E3F8ED] border border-[#0C2418]/20 rounded-2xl text-xs text-[#0C2418]">
                <span className="font-bold block mb-1">Пример ответа (не официальная оценка):</span>
                <p>
                  &ldquo;This photograph portrays a professional engaged in detailed analytical work inside a modern facility. In the foreground, specialized instruments and equipment are systematically arranged, reflecting a high level of operational precision.&rdquo;
                </p>
              </div>
            )}
          </div>
        )}

        {/* ========================================================================= */}
        {/* LESSONS 12 & 13: INTERACTIVE WRITING & WRITING SAMPLE */}
        {/* ========================================================================= */}
        {(isInteractiveWriting || isWritingSample) && (
          <div>
            <div className="flex items-center justify-between mb-4">
              <span className="text-xs font-bold text-neutral-500 uppercase tracking-wider">
                {isInteractiveWriting ? 'Interactive Writing · Двухчастный формат' : 'Writing Sample · Академическое эссе'}
              </span>
              <Button
                size="sm"
                variant="ghost"
                onClick={() => {
                  setWritingPrompt(getRandomWritingPrompt());
                  setWritingText('');
                  setWritingAnalysis(null);
                  setShowModelAnswer(false);
                }}
                className="text-xs"
              >
                <RotateCcw className="w-3 h-3 mr-1" /> Новая тема
              </Button>
            </div>

            <div className="p-4 bg-white rounded-2xl border border-neutral-200 mb-4">
              <span className="text-[11px] font-bold uppercase tracking-wider text-neutral-400 block mb-1">
                Тема эссе:
              </span>
              <p className="text-sm font-bold text-neutral-900 leading-relaxed">{writingPrompt.prompt}</p>
            </div>

            <textarea
              rows={5}
              value={writingText}
              onChange={(e) => setWritingText(e.target.value)}
              placeholder="Введите академический ответ без сокращений (use 'do not', 'cannot')..."
              className="w-full p-4 rounded-xl border border-neutral-300 font-medium text-neutral-900 focus:outline-none focus:border-black text-sm"
            />

            <div className="mt-3 flex items-center justify-between text-xs text-neutral-500">
              <span>Слов: <b>{writingText.trim().split(/\s+/).filter(Boolean).length}</b> / мин. {writingPrompt.minWords}</span>
              <div className="flex items-center gap-2">
                <Button size="sm" variant="ghost" onClick={() => setShowModelAnswer(!showModelAnswer)}>
                  <Eye className="w-3.5 h-3.5 mr-1" /> {showModelAnswer ? 'Скрыть образец' : 'Показать образец'}
                </Button>
                <Button size="sm" onClick={handleWritingAnalyze}>Анализ эссе</Button>
              </div>
            </div>

            {writingAnalysis && (
              <div className="mt-4 p-5 bg-neutral-50 rounded-2xl border border-neutral-200 space-y-3">
                {writingAnalysis.isGibberish ? (
                  <div className="p-4 bg-red-50 border border-red-200 rounded-xl text-xs text-red-900 flex items-start gap-2">
                    <AlertCircle className="w-4 h-4 text-red-600 shrink-0 mt-0.5" />
                    <div>
                      <span className="font-bold block">Случайный набор символов</span>
                      {writingAnalysis.feedbackMessage}
                    </div>
                  </div>
                ) : (
                  <>
                    {writingAnalysis.hasContractions && (
                      <div className="p-3 bg-amber-50 border border-amber-200 rounded-xl text-xs text-amber-900">
                        ⚠️ <b>Обнаружены неформальные сокращения (don&apos;t, can&apos;t и др.).</b> В академическом письме DET обязательно пишите раздельно: <i>do not, cannot</i>.
                      </div>
                    )}
                    {writingAnalysis.wordCount < writingPrompt.minWords && (
                      <div className="p-3 bg-amber-50 border border-amber-200 rounded-xl text-xs text-amber-900">
                        ⚠️ Написано {writingAnalysis.wordCount} из {writingPrompt.minWords} рекомендуемых слов.
                      </div>
                    )}
                    {writingAnalysis.suggestions.length > 0 && (
                      <div>
                        <div className="flex items-center gap-2 font-bold text-xs text-neutral-900 mb-2">
                          <Lightbulb className="w-4 h-4 text-amber-500" /> Рекомендации по лексике C1/C2 (VIP Vocab):
                        </div>
                        <div className="space-y-1.5 text-xs">
                          {writingAnalysis.suggestions.map((s, i) => (
                            <div key={i} className="text-neutral-700 bg-white p-2.5 rounded-lg border border-neutral-200">
                              Замените простое <b>&quot;{s.word}&quot;</b> на продвинутые аналоги: <i className="text-emerald-700 font-semibold">{s.upgrades.join(', ')}</i>
                            </div>
                          ))}
                        </div>
                      </div>
                    )}
                  </>
                )}
              </div>
            )}

            {showModelAnswer && (
              <div className="mt-4 p-5 bg-[#E3F8ED] border border-[#0C2418]/20 rounded-2xl text-xs text-[#0C2418]">
                <span className="font-bold text-sm block mb-1">Образцовый академический ответ (Model Answer 130+ баллов):</span>
                <p className="leading-relaxed">{writingPrompt.modelAnswer}</p>
              </div>
            )}
          </div>
        )}

        {/* ========================================================================= */}
        {/* LESSONS 14, 15, 16: SPOKEN MONOLOGUES & SAMPLES */}
        {/* ========================================================================= */}
        {(isPhotoSpeaking || isReadThenSpeak || isSpeakingSample) && (
          <div>
            <div className="flex items-center justify-between mb-4">
              <span className="text-xs font-bold text-neutral-500 uppercase tracking-wider">
                {isPhotoSpeaking ? 'Speak About the Photo · 75–85 секунд монолога' :
                 isReadThenSpeak ? 'Read, Then Speak · Развернутый ответ по карточке' :
                 'Speaking Sample · Итоговое академическое видеоинтервью'}
              </span>
              <span className="text-xs font-mono font-bold text-neutral-400">
                Целевое время: {isPhotoSpeaking ? '80 сек' : isReadThenSpeak ? '90 сек' : '120–150 сек'}
              </span>
            </div>

            {/* Prompt Display */}
            {isPhotoSpeaking && (
              <div className="flex flex-col sm:flex-row gap-6 mb-5 items-center">
                <Image
                  src={currentPhotoItem.imageUrl}
                  alt={currentPhotoItem.altText}
                  width={640}
                  height={420}
                  unoptimized
                  className="w-full sm:w-1/2 max-h-56 object-cover rounded-2xl border border-neutral-200"
                />
                <div className="p-4 bg-neutral-50 rounded-2xl border border-neutral-200 text-xs text-neutral-700 space-y-2 flex-1">
                  <span className="font-bold text-neutral-900 block">5-зонный маршрут говорения (75–85 сек):</span>
                  <ol className="list-decimal pl-4 space-y-1">
                    <li>Общий план (Present Continuous): Who is doing what and where.</li>
                    <li>Пространственные детали (foreground, adjacent to).</li>
                    <li>Предметы в руках и мимика.</li>
                    <li>Академическая гипотеза (judging by their posture...).</li>
                    <li>Синтезирующий вывод об атмосфере кадра.</li>
                  </ol>
                </div>
              </div>
            )}

            {isReadThenSpeak && (
              <div className="p-5 bg-white rounded-2xl border-2 border-neutral-200 mb-5">
                <span className="text-xs font-bold text-[#0C2418] uppercase tracking-wider block mb-2">
                  Карточка вопроса (Card Prompt):
                </span>
                <p className="text-sm sm:text-base font-bold text-neutral-900 mb-3 leading-relaxed">
                  Talk about a challenging academic or professional project you recently completed.
                </p>
                <ul className="text-xs text-neutral-600 space-y-1 list-disc pl-5">
                  <li>What was the project about, and why was it significant?</li>
                  <li>What principal obstacles did you or your team encounter?</li>
                  <li>How did you resolve these challenges, and what valuable lesson did you learn?</li>
                </ul>
              </div>
            )}

            {isSpeakingSample && (
              <div className="p-5 bg-neutral-900 rounded-2xl border border-neutral-800 text-white mb-5">
                <span className="text-xs font-mono text-[#D2F544] uppercase tracking-wider block mb-2 font-bold">
                  University Video Interview Prompt:
                </span>
                <p className="text-sm sm:text-base font-bold text-neutral-100 mb-2 leading-relaxed">
                  &ldquo;Should artificial intelligence tools be integrated into higher education curricula, or do they undermine academic integrity?&rdquo;
                </p>
                <p className="text-xs text-neutral-400">
                  Говорите прямо в камеру спокойным уверенным тоном. Приведите 2 аргумента и контраргумент.
                </p>
              </div>
            )}

            {/* Speaking Session Control */}
            <div className="p-6 bg-neutral-50 rounded-2xl border border-neutral-200 flex flex-col items-center justify-center text-center">
              {!isSpeakingActive ? (
                <div>
                  <button
                    onClick={() => startSpeakingTimer(isPhotoSpeaking ? 80 : isReadThenSpeak ? 90 : 120)}
                    className="w-16 h-16 mx-auto rounded-full bg-[#D2F544] hover:bg-[#c3e839] text-[#0C2418] flex items-center justify-center shadow-md transition-transform active:scale-95 cursor-pointer mb-3"
                  >
                    <Mic className="w-8 h-8" />
                  </button>
                  <span className="text-xs font-bold text-neutral-800 block">
                    Начать устную сессию с таймером
                  </span>
                  <span className="text-[11px] text-neutral-400">
                    Активирует микрофон и обратный отсчет времени говорения
                  </span>
                </div>
              ) : (
                <div className="space-y-3">
                  <div className="w-16 h-16 mx-auto rounded-full bg-red-500 text-white flex items-center justify-center shadow-lg animate-pulse">
                    <Mic className="w-8 h-8" />
                  </div>
                  <div className="text-2xl font-black text-neutral-900">
                    Осталось: <span className="text-red-600">{speakingSecRemaining} сек</span>
                  </div>
                  <Button size="sm" variant="outline" onClick={stopSpeakingSession} className="text-xs">
                    Завершить досрочно
                  </Button>
                </div>
              )}
            </div>

            {/* Speaking Feedback */}
            {speakingCompleted && (
              <div className="mt-4 p-5 bg-white rounded-2xl border border-neutral-200 space-y-3">
                <div className="flex items-center justify-between">
                  <div className="text-sm font-black text-neutral-900 flex items-center gap-2">
                    <Trophy className="w-4 h-4 text-amber-500" /> Устный ответ зафиксирован
                  </div>
                  <span className="text-xs font-bold px-3 py-1 rounded-full bg-emerald-100 text-emerald-800">
                    Сессия завершена
                  </span>
                </div>
                {speakingTranscript && (
                  <div className="text-xs text-neutral-600 bg-neutral-50 p-3 rounded-xl border border-neutral-200">
                    <span className="font-bold block text-neutral-800 mb-1">Транскрипт ответа:</span>
                    <i>{speakingTranscript}</i>
                  </div>
                )}
                <div className="text-xs text-neutral-600">
                  💡 <b>Чек-лист самопроверки:</b> непрерывная беглость без вокализованных пауз (uh/um), раскрытие всех подвопросов, уверенный контакт с камерой.
                </div>
              </div>
            )}
          </div>
        )}

      </BentoCard>
    </div>
  );
};
