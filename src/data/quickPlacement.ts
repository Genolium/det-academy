export type QuickPlacementQuestion = {
  id: string;
  word: string;
  isReal: boolean;
  level: 'B1' | 'B2' | 'C1';
};

/** Twelve Read & Select items: a 2-minute vocabulary-based level check. */
export const quickPlacementQuestions: QuickPlacementQuestion[] = [
  { id: 'qp-1', word: 'adequate', isReal: true, level: 'B1' },
  { id: 'qp-2', word: 'conseptual', isReal: false, level: 'B1' },
  { id: 'qp-3', word: 'coherent', isReal: true, level: 'B1' },
  { id: 'qp-4', word: 'reinforce', isReal: true, level: 'B1' },
  { id: 'qp-5', word: 'counterbrain', isReal: false, level: 'B2' },
  { id: 'qp-6', word: 'ambiguous', isReal: true, level: 'B2' },
  { id: 'qp-7', word: 'consequent', isReal: true, level: 'B2' },
  { id: 'qp-8', word: 'sploration', isReal: false, level: 'B2' },
  { id: 'qp-9', word: 'empirical', isReal: true, level: 'C1' },
  { id: 'qp-10', word: 'dehumanics', isReal: false, level: 'C1' },
  { id: 'qp-11', word: 'infrastructure', isReal: true, level: 'C1' },
  { id: 'qp-12', word: 'intrinsic', isReal: true, level: 'C1' },
];

export type QuickPlacementResult = {
  level: 'A2' | 'B1' | 'B2' | 'C1';
  correct: number;
  total: number;
  completedAt: string;
};

export function scoreQuickPlacement(answers: boolean[]): QuickPlacementResult {
  const correct = quickPlacementQuestions.reduce(
    (total, question, index) => (answers[index] === question.isReal ? total + 1 : total),
    0
  );
  const level: QuickPlacementResult['level'] =
    correct >= 10 ? 'C1' : correct >= 7 ? 'B2' : correct >= 4 ? 'B1' : 'A2';
  return {
    level,
    correct,
    total: quickPlacementQuestions.length,
    completedAt: new Date().toISOString().slice(0, 10),
  };
}

export const QUICK_PLACEMENT_STORAGE_KEY = 'det_onboarding_placement';
export const ONBOARDING_DONE_STORAGE_KEY = 'det_onboarding_done_v1';

export function readQuickPlacement(): QuickPlacementResult | null {
  if (typeof window === 'undefined') return null;
  try {
    const raw = localStorage.getItem(QUICK_PLACEMENT_STORAGE_KEY);
    return raw ? (JSON.parse(raw) as QuickPlacementResult) : null;
  } catch {
    return null;
  }
}
