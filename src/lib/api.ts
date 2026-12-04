import { clearAuthToken, getAuthToken, getCsrfToken, setAuthUser } from '@/lib/auth-session';
import { getDeviceId } from '@/lib/device-id';

const API_BASE_URL =
  process.env.NEXT_PUBLIC_API_URL !== undefined && process.env.NEXT_PUBLIC_API_URL !== ''
    ? process.env.NEXT_PUBLIC_API_URL
    : process.env.NEXT_PUBLIC_API_SAME_ORIGIN === 'true'
    ? ''
    : typeof window !== 'undefined' && window.location.hostname !== 'localhost' && window.location.hostname !== '127.0.0.1'
    ? ''
    : 'http://localhost:18080';

export interface User {
  id: string;
  email: string;
  name: string;
  role: 'student' | 'editor' | 'admin' | 'superadmin';
  avatarUrl?: string;
  emailVerified?: boolean;
  locale: string;
  createdAt: string;
}

export interface AuthResponse {
  /** Present for API clients; browser sessions rely on HttpOnly cookies. */
  token?: string;
  user: User;
  verificationRequired?: boolean;
}

export interface SocialAccount {
  id: string;
  userId: string;
  provider: 'google' | 'vk' | 'yandex' | 'apple';
  providerUserId: string;
  email: string;
  createdAt: string;
}

export interface LinkedProvidersResponse {
  providers: SocialAccount[] | null;
  hasPassword: boolean;
  email: string;
}

export interface TheoryCatalogLesson {
  id: string;
  number: number;
  slug: string;
  title_ru: string;
  title_en: string;
  category: string;
  category_label_ru: string;
  category_label_en: string;
  format: string;
  scoring: string;
  time_limit: string;
  rules: string[];
  strategy_steps: string[];
  formula?: string;
  examples: Array<{ question?: string; sampleText?: string; audioPrompt?: string; modelAnswer: string; comment: string }>;
  pitfalls: string[];
  is_trackable: boolean;
  publish_status: string;
  version: string;
  updated_at: string;
}

export interface TheoryCatalogResponse {
  version: string;
  updated_at: string;
  status: string;
  lessons: TheoryCatalogLesson[];
}

export interface TheoryProgressResponse {
  completedLessons: string[];
  totalLessons: number;
  progressPercent: number;
  isAllCompleted: boolean;
}

export interface DashboardResponse {
  streak: { streakDays: number; lastActiveDate: string };
  theory: TheoryProgressResponse;
  sessions: BackendTestSession[];
  studyPlan: StudyPlanResponse | null;
  goalsConfigured: boolean;
  bestWpm: number;
  errors: UserErrorItem[];
}

export interface BackendCertificate {
  id: string;
  userId: string;
  testSessionId: string;
  candidateName: string;
  overallScore: number;
  literacyScore: number;
  comprehensionScore: number;
  productionScore: number;
  conversationScore: number;
  issuedAt: string;
  pdfUrl?: string;
  isVerified: boolean;
}

export interface BackendQuestion {
  id: string;
  type: string;
  difficultyBand: string;
  contentPayload: Record<string, unknown>;
  timeLimitSec: number;
}

export interface BackendTestSession {
  id: string;
  userId: string;
  candidateName: string;
  status: string;
  currentStage: number;
  stageName: string;
  difficultyLevel: string;
  overallScore?: number;
  readingScore?: number;
  listeningScore?: number;
  writingScore?: number;
  speakingScore?: number;
  literacyScore?: number;
  comprehensionScore?: number;
  productionScore?: number;
  conversationScore?: number;
  deadlineAt?: string;
  createdAt: string;
  completedAt?: string;
}

export interface BlueprintStage {
  stageName: string;
  displayName: string;
  skillCategory: string;
  itemCount: number;
  timeLimitSec: number;
  description: string;
}

export interface ExamBlueprint {
  version: string;
  totalStages: number;
  stages: BlueprintStage[];
}

export interface SessionDetailsResponse {
  session: BackendTestSession;
  questions: BackendQuestion[];
  responses: Array<{
    id: string;
    sessionId: string;
    questionId: string;
    userResponse: unknown;
    rawScore: number;
    timeSpentSec: number;
  }>;
  blueprint: ExamBlueprint;
}

export interface SessionCompleteResponse {
  session: BackendTestSession;
  scores: {
    overall: number;
    reading: number;
    listening: number;
    writing: number;
    speaking: number;
    literacy: number;
    comprehension: number;
    production: number;
    conversation: number;
    completeness: number;
    confidence: 'low' | 'medium' | 'high' | string;
    rangeLow: number;
    rangeHigh: number;
    notMeasured?: string[];
    answeredQuestions: number;
    /** 0..1 share of assigned items the learner answered. */
    answerCoverage?: number;
    timeoutEvents?: number;
  };
  certificateEligible: boolean;
  certificate?: {
    id: string;
    candidateName: string;
    overallScore: number;
    readingScore?: number;
    listeningScore?: number;
    writingScore?: number;
    speakingScore?: number;
    literacyScore: number;
    comprehensionScore: number;
    productionScore: number;
    conversationScore: number;
    issuedAt: string;
    pdfUrl?: string;
    isVerified: boolean;
  };
}

export interface MediaAsset {
  id: string;
  userId: string;
  sessionId?: string;
  questionId?: string;
  fileType: string;
  filePath: string;
  url: string;
  fileSize: number;
  durationSec: number;
  createdAt: string;
}

export interface ReviewItem {
  questionId: string;
  questionType: string;
  stageName: string;
  prompt: string;
  userAnswer: string;
  correctAnswer?: string;
  isCorrect: boolean;
  rawScore: number;
  timeSpentSec?: number;
}

export interface ReviewSkill {
  name: string;
  score: number;
  correct: number;
  total: number;
  accuracy: number;
}

export interface ReviewPlanItem {
  title: string;
  description: string;
  href: string;
  minutes: number;
  reason: string;
}

export interface SessionReviewResponse {
  sessionId: string;
  items: ReviewItem[];
  skills?: ReviewSkill[];
  weeklyPlan?: ReviewPlanItem[];
  nextAction?: string;
}

export interface PronunciationWordReport {
  word: string;
  start: number;
  end: number;
  score: number;
  issue?: 'quiet' | 'unclear' | 'muffled' | 'unexpected' | 'low-confidence';
  confidence?: number;
  referenceWord?: string;
  referencePhonemes?: string[];
  spokenPhonemes?: string[];
  phonemeDistance?: number;
  phonemeScore?: number;
}

/** Browser-computed pronunciation feedback. Display-only, never a grading input. */
export interface PronunciationReport {
  version: number;
  method: 'g2p-phoneme-alignment' | 'clarity-proxy';
  phonemeScore?: number;
  phonemeMeasuredWords?: number;
  phonemeModel?: string;
  overallScore: number;
  words: PronunciationWordReport[];
  timingSource: 'asr-segment-arrivals' | 'uniform-estimate';
  durationSec: number;
  measuredWords: number;
  referenceText?: string;
  referencePlaybackText?: string;
  referenceMatchRate?: number;
  notes?: string[];
}

export interface EvaluationResult {
  id: string;
  responseId?: string;
  sessionId: string;
  questionId: string;
  questionType: string;
  status: 'COMPLETED' | 'EMPTY' | 'INSUFFICIENT' | 'FAILED';
  score: number;
  wordCount: number;
  uniqueWords: number;
  lexicalDiversity: number;
  academicWords: string[];
  connectors: string[];
  relevanceScore: number;
  cefrLevel: 'Pre-A1' | 'A1' | 'A2' | 'B1' | 'B2' | 'C1' | 'C2';
  speakingDuration?: number;
  wpm?: number;
  speechRate?: number;
  pauseRatio?: number;
  pauseCount?: number;
  fillerCount?: number;
  pronunciationStability?: number;
  pauses?: Array<{ start: number; end: number }>;
  pronunciation?: PronunciationReport;
  recommendations: string[];
  audioUrl?: string;
  transcript?: string;
  transcriptSource?: string;
  provider?: string;
  evaluatorVersion?: string;
  feedbackStatus?: string;
  feedback?: string;
  evidenceSpans?: Array<{
    start: number;
    end: number;
    text: string;
    label: string;
    suggestion?: string;
  }>;
  rubric?: Array<{
    key: string;
    label: string;
    score: number;
    band: string;
    evidence: string;
    suggestion: string;
  }>;
  nextAction?: string;
  retryCount?: number;
  lastError?: string;
  createdAt: string;
}

// --- Stage D: Study Plan, SRS, Error Notebook & Skills ---

export interface UserGoal {
  userId: string;
  targetScore: number;
  targetDate: string; // YYYY-MM-DD
  dailyMinutes: number;
  targetUniversityId?: string;
  timezone?: string;
  weekdayMinutes?: Record<string, number>;
  updatedAt: string;
}

export interface UpdateGoalsRequest {
  targetScore: number;
  targetDate: string;
  dailyMinutes: number;
  targetUniversityId?: string;
  timezone?: string;
  weekdayMinutes?: Record<string, number>;
}

export interface DailyTask {
  id: string;
  type: string;
  title: string;
  description: string;
  actionUrl: string;
  count?: number;
  priority: 'HIGH' | 'MEDIUM' | 'LOW';
  /** Planning cost, used to fit the task into the available time. */
  estimatedMinutes: number;
  /** Why the task was assigned. */
  reason: string;
  completed: boolean;
  completedAt?: string;
}

export interface UserGoalsResponse {
  configured: boolean;
  goal: UserGoal | null;
}

export interface WeeklyReport {
  weekStart: string;
  weekEnd: string;
  studyDays: number;
  sessions: number;
  mockTests: number;
  srsReviews: number;
  errorsAdded: number;
  errorsMastered: number;
  currentEstimate: number;
  rangeLow: number;
  rangeHigh: number;
  weakestSkill: string;
  recommendations: string[];
}

export interface StudyPlanResponse {
  /** False until the student has chosen a target. */
  configured: boolean;
  targetScore: number;
  targetDate: string;
  daysRemaining: number;
  dailyMinutes: number;
  todayBudgetMinutes?: number;
  timezone?: string;
  weekdayMinutes?: Record<string, number>;
  currentEstimate: number;
  weakestSkill: string;
  weeklyHoursNeeded: number;
  /** Readiness is only reported after enough completed attempts. */
  readinessAvailable: boolean;
  readinessPercent: number;
  readinessBasis: string;
  statusMessage: string;
  tasksToday: DailyTask[];
  /** Confidence interval for the current level; absent without a completed mock. */
  estimatedRange?: {
    low: number;
    high: number;
    confidence: 'low' | 'medium' | 'high';
    basis: string;
  };
  /** Extrapolated range at the target date; absent without enough history. */
  projectedRange?: {
    low: number;
    high: number;
    target: number;
    onTrack: boolean;
    confidence: 'low' | 'medium' | 'high';
    slopePerDay: number;
    basis: string;
  };
  /** One concrete next task, not a generic recommendation. */
  nextBestAction?: {
    title: string;
    description: string;
    href: string;
    type: string;
    minutes: number;
    reason: string;
  };
}

export interface ContextVariant {
  prompt: string;
  correctAnswer: string;
  explanation?: string;
}

export interface UserErrorItem {
  id: string;
  userId: string;
  questionId?: string;
  type: string;
  skill?: string;
  prompt: string;
  userAnswer: string;
  correctAnswer: string;
  explanation?: string;
  errorCategory?: string;
  errorRule?: string;
  contextVariants?: ContextVariant[];
  consecutiveSuccesses: number;
  attemptsCount: number;
  mastered: boolean;
  intervalDays?: number;
  easinessFactor?: number;
  nextReviewAt?: string;
  lastReviewedAt?: string;
  createdAt: string;
}

export interface SaveErrorRequest {
  type: string;
  prompt: string;
  userAnswer: string;
  correctAnswer: string;
  explanation?: string;
  errorCategory?: string;
  errorRule?: string;
  contextVariants?: ContextVariant[];
}

export interface RecallErrorResponse {
  success: boolean;
  consecutiveSuccesses: number;
  mastered: boolean;
  intervalDays?: number;
  easinessFactor?: number;
  nextReviewAt?: string;
  correctAnswer: string;
  explanation?: string;
  message: string;
  transferPrompt?: string;
  transferHint?: string;
}

export interface RecommendedExercise {
  rank: number;
  questionId: string;
  questionType: string;
  skill: string;
  difficultyBand: string;
  title: string;
  estimatedMinutes: number;
  score: number;
  reason: string;
  topSignals?: string[];
  actionUrl: string;
}

export interface RecommendationResponse {
  recommendationLogId: string;
  mode: 'ml_embedded' | 'ml_http' | 'baseline_cold_start' | 'baseline_ab' | 'baseline_fallback' | 'baseline_requested' | string;
  experimentGroup?: 'treatment_ml' | 'control_baseline' | 'cold_start' | 'manual' | string;
  algorithmVersion: string;
  isColdStart: boolean;
  fallbackReason?: string;
  historyCount: number;
  coldStartThreshold: number;
  generatedAt: string;
  items: RecommendedExercise[];
}

export interface RecommendationLogItem {
  id: string;
  userId: string;
  mode: string;
  experimentGroup?: string;
  algorithmVersion: string;
  fallbackReason?: string;
  featuresSummary?: Record<string, number>;
  recommendedItems: RecommendedExercise[];
  createdAt: string;
}

export interface WeeklyPlanDay {
  date: string;
  weekday: string;
  budgetMinutes: number;
  plannedMinutes: number;
  isRestDay: boolean;
  focusSkill: string;
  dueErrorsCount: number;
  dueSrsCount: number;
  tasks: DailyTask[];
}

export interface WeeklyPlanResponse {
  configured: boolean;
  startDate: string;
  endDate: string;
  timezone: string;
  targetScore: number;
  targetDate: string;
  weeklyBudgetMinutes: number;
  totalPlannedMinutes: number;
  weakestSkill: string;
  days: WeeklyPlanDay[];
}

export interface SRSCardProgress {
  cardId: string;
  intervalDays: number;
  repetitions: number;
  easinessFactor: number;
  dueDate: string; // YYYY-MM-DD
  lastReviewedAt: string;
}

export interface SRSStats {
  streakDays: number;
  lastStudiedDate: string;
  totalReviewed: number;
}

export interface SRSStateResponse {
  stats: SRSStats;
  cards: Record<string, SRSCardProgress>;
  overdueCount: number;
  dueTodayCount: number;
  totalLearned: number;
}

export interface ReviewSRSCardResponse {
  cardId: string;
  intervalDays: number;
  repetitions: number;
  easinessFactor: number;
  dueDate: string;
  streakDays: number;
  totalReviewed: number;
}

export interface ModalityScore {
  score: number;
  cefr: string;
  questionsCount: number;
  status: string;
}

export interface IntegratedSubscores {
  literacy: number;
  comprehension: number;
  production: number;
  conversation: number;
}

export interface SkillAttemptHistory {
  sessionId: string;
  date: string;
  overall: number;
  modalities: Record<string, number>;
  subscores: IntegratedSubscores;
}

export interface SkillAnalyticsResponse {
  hasData: boolean;
  latestOverall: number;
  bestOverall: number;
  modalities: Record<string, ModalityScore>;
  subscores: IntegratedSubscores;
  weakestSkill: string;
  recommendations: string[];
  history: SkillAttemptHistory[];
}

export interface AdBannerData {
  id: string;
  placement: string;
  imageUrl: string;
  targetUrl: string;
  altText: string;
  isActive: boolean;
  impressions?: number;
  clicks?: number;
}

export interface VocabularyEntry {
  id: string;
  word: string;
  ipa?: string;
  pos?: string;
  level: string;
  meaningRu: string;
  definitionEn: string;
  example?: string;
  collocations?: string[];
  source: string;
  sourceUrl?: string;
  status: string;
  version: string;
  reviewedAt: string;
}

export interface Institution {
  id: string;
  name: string;
  country: string;
  city: string;
  state?: string;
  minScore: number;
  minLiteracy?: number;
  minComprehension?: number;
  minProduction?: number;
  minConversation?: number;
  subscoreReqs?: string;
  latitude: number;
  longitude: number;
  websiteUrl: string;
  logoUrl?: string;
  category: string;
  acceptanceRate?: string;
  programs: string[];
  createdAt: string;
  source?: 'duolingo' | 'extended';
  verified?: boolean;
  coordinateSource?: string;
}

export interface AdminStats {
  totalUsers: number;
  totalSessions: number;
  completedSessions: number;
  averageScore: number;
  totalCertificates: number;
  activeBanners: number;
  totalBannerClicks: number;
  totalQuestions: number;
  totalInstitutions: number;
  scoreDistribution: Record<string, number>;
  recentRegistrations: User[];
}

export type AnalyticsRange = '24h' | '7d' | '30d' | '90d';
export type AnalyticsBucket = 'hour' | 'day';
export type AnalyticsMetric = 'users' | 'signups' | 'active' | 'mocks' | 'evaluations' | 'tts';

export interface AnalyticsOverview {
  range: AnalyticsRange;
  from: string;
  to: string;
  generatedAt: string;
  totalUsers: number;
  newUsers: number;
  activeUsers: { dau: number; wau: number; mau: number };
  sessions: number;
  completedMocks: number;
  evaluations: number;
  completedEvaluations: number;
  failedEvaluations: number;
  emptyEvaluations: number;
  insufficientEvaluations: number;
  speakingEvaluations: number;
  writingEvaluations: number;
  ttsCalls: number;
  xpAwarded: number;
  errorCount: number;
  errorBreakdown: {
    deadlineRejections: number;
    stageTimeouts: number;
    securityRejections: number;
    emptyRecognition: number;
    audioTooLong: number;
    speechkitAuth: number;
    audioTooLarge: number;
    corruptAudio: number;
    otherFailed: number;
  };
}

export interface AnalyticsPoint {
  t: string;
  value: number;
}

export interface AnalyticsSeries {
  metric: AnalyticsMetric;
  range: AnalyticsRange;
  bucket: AnalyticsBucket;
  points: AnalyticsPoint[];
  total: number;
  cumulative: boolean;
}

export interface AnalyticsFeature {
  source: 'learning_events' | 'practice_attempts' | 'evaluations';
  key: string;
  count: number;
  users: number;
}

export interface AnalyticsFeatures {
  range: AnalyticsRange;
  items: AnalyticsFeature[];
  pageViewsAvailable: boolean;
  note: string;
}

export interface AnalyticsRetentionCohort {
  cohort: string;
  size: number;
  d1: number | null;
  d7: number | null;
  d30: number | null;
  d1Users: number;
  d7Users: number;
  d30Users: number;
}

export interface AnalyticsRetention {
  range: AnalyticsRange;
  cohorts: AnalyticsRetentionCohort[];
  note: string;
}

export interface RecommenderABGroupMetrics {
  group: string;
  users: number;
  impressions: number;
  clicks: number;
  ctr: number;
  completions: number;
  completionRate: number;
  outcomeSuccessRate: number;
  meanOutcomeScore: number;
  retentionD7Rate: number;
  meanThetaDelta: number;
}

export interface RecommenderABSummary {
  windowDays: number;
  abEnabled: boolean;
  saltVersion: string;
  control: RecommenderABGroupMetrics;
  treatment: RecommenderABGroupMetrics;
  ctrLift: number;
  ctrPValue: number;
  completionLift: number;
  completionPValue: number;
  recommendedMde: number;
  requiredSamplePerArm: number;
  generatedAt: string;
}

export interface ErrorTutorCitation {
  chunkId: string;
  title: string;
  excerpt: string;
}

export interface ErrorTutorDrillStep {
  step: number;
  skill: string;
  title: string;
  action: string;
}

export interface ErrorTutorResponse {
  diagnosis: string;
  focusSkill: string;
  drillPlan: ErrorTutorDrillStep[];
  citations: ErrorTutorCitation[];
  groundingConfidence: number;
  mode: string;
  analyzedErrorsCount: number;
  generatedAt: string;
}

export class ApiError extends Error {
  readonly status: number;
  readonly code?: string;

  constructor(message: string, status: number, code?: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
  }
}

export interface ResearchConsentResponse {
  /** True only when the user opted in and has not revoked the current version. */
  consent: boolean;
  version: string;
}

export interface AdaptivePractice {
  focusType: string;
  focusSlug: string;
  title: string;
  reason: string;
  errorCount: number;
  minutes: number;
  errorIds: string[];
}

export interface PracticeAssignment {
  assignmentId: string;
  questionId: string;
  questionType: string;
  difficultyBand: string;
  contentPayload: Record<string, unknown>;
  timeLimitSec: number;
  cefrLevel?: string;
  createdAt: string;
}

export interface PracticeAttemptResult {
  id: string;
  userId: string;
  questionType: string;
  questionId?: string;
  isCorrect: boolean;
  score: number;
  timeSpentSec: number;
  correctAnswer?: string;
  correctAnswers?: Record<string, unknown>;
  createdAt: string;
}

const REFRESH_LOCK_NAME = 'det-auth-refresh';
const REFRESH_TIMEOUT_MS = 10_000;

/**
 * Serializes refresh across tabs. Each tab has its own single-flight promise,
 * but without a browser-wide lock two tabs can claim the same rotating cookie
 * and revoke each other's session.
 */
async function withCrossTabRefreshLock<T>(task: () => Promise<T>): Promise<T> {
  const lockManager = typeof navigator !== 'undefined' ? navigator.locks : undefined;
  if (lockManager) {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), REFRESH_TIMEOUT_MS);
    try {
      return await lockManager.request(REFRESH_LOCK_NAME, { signal: controller.signal }, () => {
        clearTimeout(timer);
        return task();
      });
    } finally {
      clearTimeout(timer);
    }
  }
  return task();
}

class ApiClient {
  private refreshPromise: Promise<AuthResponse> | null = null;

  private getHeaders(): Record<string, string> {
    const headers: Record<string, string> = {
      'Content-Type': 'application/json',
    };
    const token = getAuthToken();
    if (token) {
      headers['Authorization'] = `Bearer ${token}`;
    }
    const csrf = getCsrfToken();
    if (csrf) {
      headers['X-CSRF-Token'] = csrf;
    }
    const deviceId = getDeviceId();
    if (deviceId) {
      headers['X-Device-Id'] = deviceId;
    }
    return headers;
  }

  private async publicFetch(url: string, init: RequestInit = {}): Promise<Response> {
    const headers: Record<string, string> = {
      ...this.getHeaders(),
      ...((init.headers as Record<string, string> | undefined) || {}),
    };
    if (init.body instanceof FormData) {
      delete headers['Content-Type'];
    }
    return fetch(url, { ...init, headers, credentials: 'include' });
  }

  /**
   * One transport for authenticated requests. A 401 triggers exactly one
   * single-flight refresh; parallel callers share it instead of revoking the
   * whole refresh-token family.
   */
  private async authFetch(url: string, init: RequestInit = {}): Promise<Response> {
    const send = () => {
      const headers: Record<string, string> = {
        ...this.getHeaders(),
        ...((init.headers as Record<string, string> | undefined) || {}),
      };
      if (init.body instanceof FormData) {
        delete headers['Content-Type'];
      }
      return fetch(url, { ...init, headers, credentials: 'include' });
    };

    let res = await send();
    if (res.status === 401) {
      try {
        await this.refreshSession();
      } catch {
        return res;
      }
      res = await send();
      return res;
    }

    if (res.status === 403) {
      const errData = await res.clone().json().catch(() => null);
      if (errData && errData.code === 'csrf_invalid') {
        try {
          await this.refreshSession();
          res = await send();
        } catch {
          return res;
        }
      }
    }
    return res;
  }

  // --- Auth ---

  async register(params: { email: string; password: string; name: string; locale?: string }): Promise<AuthResponse> {
    const res = await this.publicFetch(`${API_BASE_URL}/api/v1/auth/register`, {
      method: 'POST',
      body: JSON.stringify(params),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Registration failed', res.status, data.code);
    }
    const data: AuthResponse = await res.json();
    if (!data?.user) {
      throw new ApiError('Invalid registration response', 500);
    }
    if (!data.verificationRequired && (data.token || data.user.emailVerified)) {
      setAuthUser(data.user.id);
    }
    return data;
  }

  async login(params: { email: string; password: string }): Promise<AuthResponse> {
    const res = await this.publicFetch(`${API_BASE_URL}/api/v1/auth/login`, {
      method: 'POST',
      body: JSON.stringify(params),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Login failed', res.status, data.code);
    }
    const data: AuthResponse = await res.json();
    if (!data?.user) {
      throw new ApiError('Invalid authentication response', 500);
    }
    setAuthUser(data.user.id);
    return data;
  }

  async startOAuth(params: {
    provider: 'google' | 'apple' | 'vk' | 'yandex';
    action?: 'login' | 'link';
    redirectUri: string;
  }): Promise<{ url: string; state: string }> {
    const fetcher = params.action === 'link' ? this.authFetch.bind(this) : this.publicFetch.bind(this);
    const res = await fetcher(`${API_BASE_URL}/api/v1/auth/oauth/start`, {
      method: 'POST',
      body: JSON.stringify(params),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Не удалось начать OAuth-авторизацию', res.status);
    }
    return res.json();
  }

  async oauthLogin(params: {
    provider: 'google' | 'apple' | 'vk' | 'yandex';
    code?: string;
    redirectUri?: string;
    email?: string;
    name?: string;
    avatarUrl?: string;
    deviceId?: string;
    codeVerifier?: string;
    nonce?: string;
    state?: string;
  }): Promise<AuthResponse> {
    const res = await this.publicFetch(`${API_BASE_URL}/api/v1/auth/oauth`, {
      method: 'POST',
      body: JSON.stringify(params),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new Error(data.error || 'OAuth authentication failed');
    }
    const data: AuthResponse = await res.json();
    if (!data?.user) {
      throw new ApiError('Invalid authentication response', 500);
    }
    setAuthUser(data.user.id);
    return data;
  }

  async updateProfile(params: { name?: string; avatarUrl?: string }): Promise<User> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/auth/profile`, {
      method: 'PATCH',
      body: JSON.stringify(params),
      });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new Error(data.error || 'Не удалось обновить профиль');
    }
    return res.json();
  }

  async getMe(): Promise<User> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/auth/me`);
    if (!res.ok) {
      throw new ApiError('Not authenticated', res.status);
    }
    return res.json();
  }

  async refreshSession(): Promise<AuthResponse> {
    if (this.refreshPromise) return this.refreshPromise;
    this.refreshPromise = withCrossTabRefreshLock(async () => {
      const controller = new AbortController();
      const timer = setTimeout(() => controller.abort(), REFRESH_TIMEOUT_MS);
      try {
        const res = await fetch(`${API_BASE_URL}/api/v1/auth/refresh`, {
          method: 'POST',
          headers: this.getHeaders(),
          credentials: 'include',
          signal: controller.signal,
        });
        if (!res.ok) {
          throw new ApiError('Session refresh failed', res.status);
        }
        const data: AuthResponse = await res.json();
        if (!data?.user) {
          throw new ApiError('Invalid authentication response', 500);
        }
        setAuthUser(data.user.id);
        return data;
      } finally {
        clearTimeout(timer);
      }
    });
    try {
      return await this.refreshPromise;
    } finally {
      this.refreshPromise = null;
    }
  }

  async verifyEmail(token: string): Promise<{ status: string; user: User }> {
    const res = await this.publicFetch(`${API_BASE_URL}/api/v1/auth/verify-email`, {
      method: 'POST',
      body: JSON.stringify({ token }),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Ссылка подтверждения недействительна', res.status);
    }
    return res.json();
  }

  async forgotPassword(email: string): Promise<void> {
    const res = await this.publicFetch(`${API_BASE_URL}/api/v1/auth/forgot-password`, {
      method: 'POST',
      body: JSON.stringify({ email }),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Не удалось отправить письмо', res.status);
    }
  }

  async resetPassword(params: { token: string; password: string }): Promise<void> {
    const res = await this.publicFetch(`${API_BASE_URL}/api/v1/auth/reset-password`, {
      method: 'POST',
      body: JSON.stringify(params),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Ссылка сброса недействительна', res.status, data.code);
    }
  }

  async resendVerification(): Promise<void> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/auth/resend-verification`, {
      method: 'POST',
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Не удалось отправить письмо', res.status);
    }
  }

  async resendVerificationByEmail(email: string): Promise<void> {
    const res = await this.publicFetch(`${API_BASE_URL}/api/v1/auth/resend-verification-by-email`, {
      method: 'POST',
      body: JSON.stringify({ email }),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Не удалось отправить письмо', res.status);
    }
  }

  async logout(): Promise<void> {
    try {
      let res = await this.publicFetch(`${API_BASE_URL}/api/v1/auth/logout`, {
        method: 'POST',
      });
      if (res.status === 403) {
        const errData = await res.clone().json().catch(() => null);
        if (errData?.code === 'csrf_invalid') {
          await this.refreshSession().catch(() => null);
          res = await this.publicFetch(`${API_BASE_URL}/api/v1/auth/logout`, {
            method: 'POST',
          });
        }
      }
    } catch {
      // Best-effort server revocation; always clear local session state below.
    } finally {
      clearAuthToken();
    }
  }

  async getLinkedProviders(): Promise<LinkedProvidersResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/auth/providers`);
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new Error(data.error || 'Не удалось загрузить привязанные сервисы');
    }
    return res.json();
  }

  async linkProvider(params: {
    provider: 'google' | 'vk' | 'yandex' | 'apple';
    code?: string;
    token?: string;
    email?: string;
    providerUserId?: string;
    deviceId?: string;
    codeVerifier?: string;
    redirectUri?: string;
    nonce?: string;
    state?: string;
  }): Promise<{ message: string }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/auth/providers/link`, {
      method: 'POST',
      body: JSON.stringify(params),
      });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new Error(data.error || 'Не удалось привязать аккаунт');
    }
    return res.json();
  }

  async unlinkProvider(provider: 'google' | 'vk' | 'yandex' | 'apple'): Promise<{ message: string }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/auth/providers/${encodeURIComponent(provider)}`, {
      method: 'DELETE',
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new Error(data.error || 'Не удалось отвязать аккаунт');
    }
    return res.json();
  }

  async setPassword(params: { oldPassword?: string; newPassword: string }): Promise<{ message: string }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/auth/password`, {
      method: 'POST',
      body: JSON.stringify(params),
      });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new Error(data.error || 'Не удалось обновить пароль');
    }
    return res.json();
  }

  // --- Theory ---

  async getTheoryCatalog(): Promise<TheoryCatalogResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/theory/catalog`);
    if (!res.ok) throw new ApiError('Failed to load theory catalog', res.status);
    return res.json();
  }

  async getTheoryProgress(): Promise<TheoryProgressResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/theory/progress`);
    if (!res.ok) {
      throw new ApiError('Failed to load theory progress', res.status);
    }
    return res.json();
  }

  async toggleTheoryLesson(lessonSlug: string): Promise<TheoryProgressResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/theory/toggle`, {
      method: 'POST',
      body: JSON.stringify({ lessonSlug }),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new Error(data.error || 'Failed to toggle theory progress');
    }
    return res.json();
  }

  async getMyTestSessions(): Promise<{ sessions: BackendTestSession[] }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/test/sessions/me`);
    if (!res.ok) {
      return { sessions: [] };
    }
    return res.json();
  }

  async startTestSession(params: { candidateName?: string; difficultyLevel?: string; mode?: 'full' | 'diagnostic' }): Promise<{
    session: BackendTestSession;
    questions: BackendQuestion[];
  }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/test/sessions`, {
      method: 'POST',
      body: JSON.stringify(params),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(
        data.error || 'Для прохождения симулятора теста требуется регистрация',
        res.status
      );
    }
    return res.json();
  }

  async submitQuestionResponse(sessionId: string, payload: {
    questionId: string;
    userResponse: unknown;
    rawScore: number;
    timeSpentSec: number;
  }): Promise<{ status: string }> {
    let res: Response;
    try {
      res = await this.authFetch(`${API_BASE_URL}/api/v1/test/sessions/${encodeURIComponent(sessionId)}/respond`, {
        method: 'POST',
        body: JSON.stringify(payload),
      });
    } catch {
      throw new ApiError('Не удалось сохранить ответ на сервере', 0);
    }
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Не удалось сохранить ответ на сервере', res.status, data.code);
    }
    const data = await res.json().catch(() => ({ status: 'recorded' }));
    return data as { status: string };
  }

  async completeStage(sessionId: string, payload: {
    stageName: string;
    accuracy: number;
    totalQuestions: number;
    correctQuestions: number;
  }): Promise<{ session: BackendTestSession; nextQuestions?: BackendQuestion[] }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/test/sessions/${encodeURIComponent(sessionId)}/stage-complete`, {
      method: 'POST',
      body: JSON.stringify(payload),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Failed to complete stage on backend', res.status, data.code);
    }
    return res.json();
  }

  async getTestSession(sessionId: string): Promise<SessionDetailsResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/test/sessions/${encodeURIComponent(sessionId)}`);
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Failed to retrieve test session', res.status);
    }
    return res.json();
  }

  async completeTestSession(sessionId: string, scores?: {
    readSelectAccuracy?: number;
    fillBlanksAccuracy?: number;
    cTestAccuracy?: number;
    listenTypeAccuracy?: number;
    interactiveReadingScore?: number;
    interactiveListeningScore?: number;
    writingScore?: number;
    speakingScore?: number;
  }): Promise<SessionCompleteResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/test/sessions/${encodeURIComponent(sessionId)}/complete`, {
      method: 'POST',
      body: JSON.stringify(scores || {}),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      if (res.status === 409 && data.code === 'evaluation_pending') {
        throw new ApiError(
          'Оценка Speaking/Writing ещё идёт. Результат появится после завершения проверки.',
          res.status
        );
      }
      throw new ApiError(data.error || 'Failed to finalize test session on backend', res.status);
    }
    return res.json();
  }

  async uploadSpeakingAudio(sessionId: string, formData: FormData): Promise<{
    asset: MediaAsset;
    url: string;
    evaluation: EvaluationResult;
  }> {
    let res: Response;
    try {
      res = await this.authFetch(`${API_BASE_URL}/api/v1/test/sessions/${encodeURIComponent(sessionId)}/audio`, {
        method: 'POST',
        body: formData,
      });
    } catch {
      throw new ApiError('Не удалось сохранить аудио на сервере', 0, 'network');
    }
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(
        data.error || 'Failed to upload speaking audio',
        res.status,
        data.code
      );
    }
    return res.json();
  }

  async getSessionReview(sessionId: string): Promise<SessionReviewResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/test/sessions/${encodeURIComponent(sessionId)}/review`);
    if (!res.ok) {
      throw new ApiError('Не удалось загрузить разбор попытки', res.status);
    }
    return res.json();
  }

  async getSessionEvaluations(sessionId: string): Promise<{ evaluations: EvaluationResult[] }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/test/sessions/${encodeURIComponent(sessionId)}/evaluations`);
    if (!res.ok) {
      return { evaluations: [] };
    }
    return res.json();
  }






  async getAdminAIUsage(days = 7): Promise<AIUsageSummary> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/ai-usage?days=${days}`);
    if (!res.ok) {
      throw new ApiError('Не удалось загрузить AI-расходы', res.status);
    }
    return res.json();
  }

  async getPlacement(): Promise<PlacementResult> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/placement`);
    if (!res.ok) {
      throw new ApiError('Не удалось загрузить уровень', res.status);
    }
    return res.json();
  }

  async getDailyLimits(): Promise<DailyLimits> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/limits`);
    if (!res.ok) {
      throw new ApiError('Не удалось загрузить дневные лимиты', res.status);
    }
    return res.json();
  }

  async getXPProfile(): Promise<XPProfile> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/xp`);
    if (!res.ok) {
      throw new ApiError('Не удалось загрузить XP', res.status);
    }
    return res.json();
  }

  async getCoachReport(sessionId: string): Promise<CoachReport> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/coach/${encodeURIComponent(sessionId)}`);
    if (!res.ok) {
      throw new ApiError('Не удалось загрузить коучинг', res.status);
    }
    return res.json();
  }

  async saveCoachErrors(sessionId: string): Promise<{ created: number }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/coach/${encodeURIComponent(sessionId)}/errors`, {
      method: 'POST',
    });
    if (!res.ok) {
      throw new ApiError('Не удалось добавить ошибки в тетрадь', res.status);
    }
    return res.json();
  }

  async deleteCoachAudio(sessionId: string): Promise<{ deletedAssets: number; deletedFiles: number }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/coach/${encodeURIComponent(sessionId)}/audio`, {
      method: 'DELETE',
    });
    if (!res.ok) {
      throw new ApiError('Не удалось удалить аудио', res.status);
    }
    return res.json();
  }

  // --- Certificates ---

  async getCertificate(id: string): Promise<BackendCertificate> {
    let res: Response;
    try {
      res = await this.authFetch(`${API_BASE_URL}/api/v1/certificates/${encodeURIComponent(id)}`);
    } catch {
      throw new ApiError('Не удалось связаться с реестром сертификатов', 0);
    }
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      const message =
        res.status === 404
          ? 'Сертификат с указанным идентификатором не найден'
          : data.error || 'Не удалось проверить сертификат';
      throw new ApiError(message, res.status);
    }
    return res.json();
  }

  // --- Banners ---

  async getActiveBanners(placement: 'HEADER' | 'FOOTER'): Promise<AdBannerData[]> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/banners?placement=${placement}`);
    if (!res.ok) {
      return [];
    }
    return res.json();
  }

  async recordBannerClick(id: string): Promise<void> {
    await this.publicFetch(`${API_BASE_URL}/api/v1/banners/${encodeURIComponent(id)}/click`, {
      method: 'POST',
    }).catch(() => {});
  }

  // --- Universities & Institutions ---

  async getVocabulary(
    params?: { search?: string; level?: string; source?: string; limit?: number; offset?: number }
  ): Promise<{ entries: VocabularyEntry[]; total: number }> {
    const query = new URLSearchParams();
    if (params?.search) query.set('search', params.search);
    if (params?.level && params.level !== 'ALL') query.set('level', params.level);
    if (params?.source && params.source !== 'all') query.set('source', params.source);
    if (params?.limit) query.set('limit', String(params.limit));
    if (params?.offset) query.set('offset', String(params.offset));
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/vocabulary?${query.toString()}`);
    if (!res.ok) {
      throw new ApiError('Не удалось загрузить словарь', res.status);
    }
    return res.json();
  }

  async getInstitutions(params?: {
    search?: string;
    country?: string;
    minScore?: number;
    category?: string;
  }): Promise<{ institutions: Institution[]; total: number }> {
    const query = new URLSearchParams();
    if (params?.search) query.append('search', params.search);
    if (params?.country) query.append('country', params.country);
    if (params?.minScore) query.append('min_score', params.minScore.toString());
    if (params?.category) query.append('category', params.category);

    const res = await this.publicFetch(`${API_BASE_URL}/api/v1/institutions?${query.toString()}`);
    if (!res.ok) {
      return { institutions: [], total: 0 };
    }
    return res.json();
  }

  async getInstitutionById(id: string): Promise<Institution> {
    const res = await this.publicFetch(`${API_BASE_URL}/api/v1/institutions/${encodeURIComponent(id)}`);
    if (!res.ok) {
      throw new Error('Institution not found');
    }
    return res.json();
  }

  // --- Admin CRM ---

  async getAdminStats(): Promise<AdminStats> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/stats`);
    if (!res.ok) {
      throw new ApiError('Admin access required', res.status);
    }
    return res.json();
  }

  // --- Admin analytics ---

  async getAdminAnalyticsOverview(
    range: AnalyticsRange,
    signal?: AbortSignal
  ): Promise<AnalyticsOverview> {
    const res = await this.authFetch(
      `${API_BASE_URL}/api/v1/admin/analytics/overview?range=${range}`,
      { signal }
    );
    if (!res.ok) throw new ApiError('Failed to load analytics overview', res.status);
    return res.json();
  }

  async getAdminAnalyticsTimeseries(
    metric: AnalyticsMetric,
    range: AnalyticsRange,
    bucket: AnalyticsBucket,
    signal?: AbortSignal
  ): Promise<AnalyticsSeries> {
    const query = new URLSearchParams({ metric, range, bucket });
    const res = await this.authFetch(
      `${API_BASE_URL}/api/v1/admin/analytics/timeseries?${query.toString()}`,
      { signal }
    );
    if (!res.ok) throw new ApiError('Failed to load analytics series', res.status);
    return res.json();
  }

  async getAdminAnalyticsFeatures(
    range: AnalyticsRange,
    signal?: AbortSignal
  ): Promise<AnalyticsFeatures> {
    const res = await this.authFetch(
      `${API_BASE_URL}/api/v1/admin/analytics/features?range=${range}`,
      { signal }
    );
    if (!res.ok) throw new ApiError('Failed to load analytics features', res.status);
    return res.json();
  }

  async getAdminAnalyticsRetention(
    range: AnalyticsRange,
    signal?: AbortSignal
  ): Promise<AnalyticsRetention> {
    const res = await this.authFetch(
      `${API_BASE_URL}/api/v1/admin/analytics/retention?range=${range}`,
      { signal }
    );
    if (!res.ok) throw new ApiError('Failed to load retention cohorts', res.status);
    return res.json();
  }

  async getAdminRecommenderAB(
    days = 30,
    signal?: AbortSignal
  ): Promise<RecommenderABSummary> {
    const res = await this.authFetch(
      `${API_BASE_URL}/api/v1/admin/analytics/recommender-ab?days=${days}`,
      { signal }
    );
    if (!res.ok) throw new ApiError('Failed to load recommender A/B metrics', res.status);
    return res.json();
  }

  async getAdminUsers(params?: {
    search?: string;
    role?: string;
    page?: number;
    limit?: number;
  }): Promise<{ users: User[]; total: number }> {
    const query = new URLSearchParams();
    if (params?.search) query.append('search', params.search);
    if (params?.role) query.append('role', params.role);
    if (params?.page) query.append('page', params.page.toString());
    if (params?.limit) query.append('limit', params.limit.toString());

    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/users?${query.toString()}`);
    if (!res.ok) {
      throw new ApiError('Failed to load users', res.status);
    }
    return res.json();
  }

  async updateUserRole(id: string, role: string): Promise<void> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/users/${encodeURIComponent(id)}/role`, {
      method: 'PATCH',
      body: JSON.stringify({ role }),
    });
    if (!res.ok) {
      throw new ApiError('Failed to update role', res.status);
    }
  }

  async deleteUser(id: string): Promise<void> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/users/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    });
    if (!res.ok) {
      throw new ApiError('Failed to delete user', res.status);
    }
  }

  async getAdminSessions(): Promise<{ sessions: BackendTestSession[]; total: number }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/sessions`);
    if (!res.ok) {
      throw new ApiError('Failed to load sessions', res.status);
    }
    return res.json();
  }

  async getAdminVocabulary(): Promise<{ entries: VocabularyEntry[]; total: number }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/vocabulary`);
    if (!res.ok) {
      throw new ApiError('Failed to load vocabulary admin list', res.status);
    }
    return res.json();
  }

  async updateVocabularyStatus(id: string, status: string): Promise<void> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/vocabulary/${encodeURIComponent(id)}/status`, {
      method: 'PUT',
      body: JSON.stringify({ status }),
      });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Failed to update vocabulary status', res.status);
    }
  }

  async getAdminBanners(): Promise<{ banners: AdBannerData[]; total: number }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/banners`);
    if (!res.ok) {
      throw new ApiError('Failed to load banners', res.status);
    }
    return res.json();
  }

  async createBanner(data: Partial<AdBannerData>): Promise<AdBannerData> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/banners`, {
      method: 'POST',
      body: JSON.stringify(data),
    });
    if (!res.ok) {
      throw new ApiError('Failed to create banner', res.status);
    }
    return res.json();
  }

  async updateBanner(id: string, data: Partial<AdBannerData>): Promise<AdBannerData> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/banners/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(data),
    });
    if (!res.ok) {
      throw new ApiError('Failed to update banner', res.status);
    }
    return res.json();
  }

  async deleteBanner(id: string): Promise<void> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/banners/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    });
    if (!res.ok) {
      throw new ApiError('Failed to delete banner', res.status);
    }
  }

  async getAdminQuestions(): Promise<{ questions: BackendQuestion[]; total: number }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/questions`);
    if (!res.ok) {
      throw new ApiError('Failed to load questions', res.status);
    }
    return res.json();
  }

  async createQuestion(data: Record<string, unknown>): Promise<BackendQuestion> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/questions`, {
      method: 'POST',
      body: JSON.stringify(data),
    });
    if (!res.ok) {
      throw new ApiError('Failed to create question', res.status);
    }
    return res.json();
  }

  async deleteQuestion(id: string): Promise<void> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/questions/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    });
    if (!res.ok) {
      throw new ApiError('Failed to delete question', res.status);
    }
  }

  async getAdminCalibrationQueue(
    skill: 'speaking' | 'writing' | 'all' = 'all',
    limit = 50
  ): Promise<{ items: CalibrationQueueItem[]; total: number }> {
    const res = await this.authFetch(
      `${API_BASE_URL}/api/v1/admin/calibration/queue?skill=${encodeURIComponent(skill)}&limit=${limit}`
    );
    if (!res.ok) {
      throw new ApiError('Failed to load calibration queue', res.status);
    }
    return res.json();
  }

  async submitAdminCalibrationReview(data: {
    evaluationId: string;
    rubricScore: number;
    notes: string;
    isAdjudication: boolean;
  }): Promise<CalibrationReview> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/calibration/reviews`, {
      method: 'POST',
      body: JSON.stringify(data),
    });
    if (!res.ok) {
      throw new ApiError('Failed to submit calibration review', res.status);
    }
    return res.json();
  }

  async getAdminCalibrationReport(): Promise<CalibrationReportResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/admin/calibration/report`);
    if (!res.ok) {
      throw new ApiError('Failed to load calibration report', res.status);
    }
    return res.json();
  }

  async getActiveSessions(): Promise<{ sessions: ActiveDeviceSession[] }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/sessions`);
    if (!res.ok) {
      throw new ApiError('Failed to load active sessions', res.status);
    }
    return res.json();
  }

  async revokeActiveSession(id: string): Promise<void> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/sessions/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    });
    if (!res.ok) {
      throw new ApiError('Failed to revoke session', res.status);
    }
  }

  async exportMyData(): Promise<Record<string, unknown>> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/export`);
    if (!res.ok) {
      throw new ApiError('Failed to export user data', res.status);
    }
    return res.json();
  }

  async deleteMyAccount(): Promise<void> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/account`, {
      method: 'DELETE',
    });
    if (!res.ok) {
      throw new ApiError('Failed to delete account', res.status);
    }
  }

  async getShortlist(): Promise<ShortlistResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/shortlist`);
    if (!res.ok) {
      throw new ApiError('Failed to load shortlist', res.status);
    }
    return res.json();
  }

  async saveShortlistItem(item: {
    institutionId: string;
    institutionName: string;
    country: string;
    minScore: number;
    requirementSource?: string;
    requirementCheckedAt?: string;
    notes?: string;
  }): Promise<ShortlistItem> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/shortlist`, {
      method: 'PUT',
      body: JSON.stringify(item),
    });
    if (!res.ok) {
      throw new ApiError('Failed to save shortlist item', res.status);
    }
    return res.json();
  }

  async removeShortlistItem(institutionId: string): Promise<void> {
    const res = await this.authFetch(
      `${API_BASE_URL}/api/v1/user/shortlist/${encodeURIComponent(institutionId)}`,
      { method: 'DELETE' }
    );
    if (!res.ok) {
      throw new ApiError('Failed to remove shortlist item', res.status);
    }
  }

  // --- Stage D: Study Plan, SRS, Error Notebook & Skills ---

  async getUserGoals(): Promise<UserGoalsResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/goals`);
    if (!res.ok) {
      throw new ApiError('Failed to get user goals', res.status);
    }
    return res.json();
  }

  async completePlanTask(taskId: string): Promise<void> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/plan/tasks/${encodeURIComponent(taskId)}/complete`, {
      method: 'POST',
    });
    if (!res.ok) {
      throw new ApiError('Failed to complete plan task', res.status);
    }
  }

  async getEmailPreferences(): Promise<EmailPreferences> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/email-preferences`);
    if (!res.ok) throw new ApiError('Failed to load email preferences', res.status);
    return res.json();
  }

  async updateEmailPreferences(
    input: boolean | Partial<EmailPreferences>
  ): Promise<EmailPreferences> {
    const payload: Partial<EmailPreferences> =
      typeof input === 'boolean' ? { digestEnabled: input } : input;
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/email-preferences`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    });
    if (!res.ok) throw new ApiError('Failed to save email preferences', res.status);
    return res.json();
  }

  async listTeacherCohorts(): Promise<CohortSummary[]> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/teacher/cohorts`);
    if (!res.ok) throw new ApiError('Failed to load teacher cohorts', res.status);
    const data = await res.json();
    return data.cohorts ?? [];
  }

  async createCohort(payload: { name: string; description?: string }): Promise<Cohort> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/teacher/cohorts`, {
      method: 'POST',
      body: JSON.stringify(payload),
    });
    if (!res.ok) throw new ApiError('Failed to create cohort', res.status);
    return res.json();
  }

  async getCohortWorkspace(cohortId: string): Promise<CohortWorkspace> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/teacher/cohorts/${encodeURIComponent(cohortId)}`);
    if (!res.ok) throw new ApiError('Failed to load cohort workspace', res.status);
    return res.json();
  }

  async createCohortAssignment(
    cohortId: string,
    payload: { title: string; taskType?: string; dueDate?: string; instructions?: string }
  ): Promise<CohortAssignment> {
    const res = await this.authFetch(
      `${API_BASE_URL}/api/v1/teacher/cohorts/${encodeURIComponent(cohortId)}/assignments`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      }
    );
    if (!res.ok) throw new ApiError('Failed to create assignment', res.status);
    return res.json();
  }

  async reviewCohortEvaluation(
    evaluationId: string,
    payload: { overrideScore?: number | null; comment: string }
  ): Promise<TeacherEvaluationNote> {
    const res = await this.authFetch(
      `${API_BASE_URL}/api/v1/teacher/evaluations/${encodeURIComponent(evaluationId)}/review`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      }
    );
    if (!res.ok) throw new ApiError('Failed to save review', res.status);
    return res.json();
  }

  async listStudentCohorts(): Promise<StudentCohortView[]> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/cohorts`);
    if (!res.ok) throw new ApiError('Failed to load cohorts', res.status);
    const data = await res.json();
    return data.cohorts ?? [];
  }

  async joinCohort(joinCode: string): Promise<Cohort> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/cohorts/join`, {
      method: 'POST',
      body: JSON.stringify({ joinCode }),
    });
    if (!res.ok) throw new ApiError('Failed to join cohort', res.status);
    return res.json();
  }

  async getResearchConsent(): Promise<ResearchConsentResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/research-consent`);
    if (!res.ok) throw new ApiError('Failed to load research consent', res.status);
    return res.json();
  }

  async updateResearchConsent(consent: boolean): Promise<ResearchConsentResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/research-consent`, {
      method: 'PATCH',
      body: JSON.stringify({ consent }),
      });
    if (!res.ok) throw new ApiError('Failed to save research consent', res.status);
    return res.json();
  }

  async getAdaptivePractice(): Promise<AdaptivePractice> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/practice/adaptive`);
    if (!res.ok) throw new ApiError('Failed to build adaptive practice', res.status);
    return res.json();
  }

  async getRecommendations(limit = 10, mode: 'auto' | 'baseline' = 'auto'): Promise<RecommendationResponse> {
    const params = new URLSearchParams({ limit: String(limit), mode });
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/recommendations?${params.toString()}`);
    if (!res.ok) throw new ApiError('Failed to load exercise recommendations', res.status);
    return res.json();
  }

  async getRecommendationHistory(limit = 10): Promise<{ items: RecommendationLogItem[] }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/recommendations/history?limit=${limit}`);
    if (!res.ok) throw new ApiError('Failed to load recommendation history', res.status);
    return res.json();
  }

  async recordRecommendationClick(payload: {
    recommendationLogId: string;
    questionId: string;
    rank: number;
  }): Promise<{ status: string }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/recommendations/click`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
    if (!res.ok) throw new ApiError('Failed to record recommendation click', res.status);
    return res.json();
  }

  async recordRecommendationOutcome(payload: {
    recommendationLogId: string;
    questionId: string;
    isCorrect: boolean;
    score: number;
  }): Promise<{ status: string }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/recommendations/outcome`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
    if (!res.ok) throw new ApiError('Failed to record recommendation outcome', res.status);
    return res.json();
  }

  async getWeeklyStudyPlan(): Promise<WeeklyPlanResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/plan/weekly`);
    if (!res.ok) throw new ApiError('Failed to load weekly study plan', res.status);
    return res.json();
  }

  async getPracticeAssignment(type: string, excludeQuestionId?: string): Promise<PracticeAssignment> {
    const excludeQuery = excludeQuestionId ? `&exclude=${encodeURIComponent(excludeQuestionId)}` : '';
    const res = await this.authFetch(
      `${API_BASE_URL}/api/v1/user/practice/assignment?type=${encodeURIComponent(type)}${excludeQuery}`
    );
    if (!res.ok) {
      throw new ApiError('Failed to get practice assignment', res.status);
    }
    return res.json();
  }

  async recordPracticeAttempt(data: {
    assignmentId?: string;
    questionType: string;
    questionId?: string;
    promptContext?: string;
    userResponse: Record<string, unknown>;
    isCorrect?: boolean;
    score?: number;
    timeSpentSec?: number;
  }): Promise<PracticeAttemptResult> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/practice/attempts`, {
      method: 'POST',
      body: JSON.stringify(data),
      });
    if (!res.ok) {
      throw new ApiError('Failed to record practice attempt', res.status);
    }
    const result: PracticeAttemptResult = await res.json();
    if (typeof window !== 'undefined') {
      const qs = new URLSearchParams(window.location.search);
      const recLogId = qs.get('recLogId');
      const recQuestionId = qs.get('questionId') || data.questionId;
      if (recLogId && recQuestionId) {
        void this.recordRecommendationOutcome({
          recommendationLogId: recLogId,
          questionId: recQuestionId,
          isCorrect: Boolean(result.isCorrect),
          score: typeof result.score === 'number' ? result.score : 0,
        }).catch(() => {});
      }
    }
    return result;
  }

  async recordTypingAttempt(data: {
    wpm: number;
    accuracy: number;
    mode?: string;
    durationSec?: number;
  }): Promise<{ id: string }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/typing/attempts`, {
      method: 'POST',
      body: JSON.stringify(data),
      });
    if (!res.ok) {
      throw new ApiError('Failed to record typing attempt', res.status);
    }
    return res.json();
  }

  async getTypingHistory(): Promise<{ bestWpm: number; attempts: Array<{ id: string; wpm: number; accuracy: number; createdAt: string }> }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/typing/history`);
    if (!res.ok) {
      throw new ApiError('Failed to get typing history', res.status);
    }
    return res.json();
  }

  async getSkillMastery(): Promise<Record<string, { skill: string; masteryScore: number; attemptsCount: number }>> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/mastery`);
    if (!res.ok) {
      throw new ApiError('Failed to get skill mastery', res.status);
    }
    return res.json();
  }

  async updateUserGoals(data: UpdateGoalsRequest): Promise<UserGoal> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/goals`, {
      method: 'PUT',
      body: JSON.stringify(data),
    });
    if (!res.ok) {
      throw new ApiError('Failed to update user goals', res.status);
    }
    return res.json();
  }

  async getUserStudyPlan(): Promise<StudyPlanResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/plan`);
    if (!res.ok) {
      throw new ApiError('Failed to get study plan', res.status);
    }
    return res.json();
  }

  async getUserWeeklyReport(): Promise<WeeklyReport> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/report/weekly`);
    if (!res.ok) {
      throw new ApiError('Failed to get weekly report', res.status);
    }
    return res.json();
  }

  async getUserSkillAnalytics(): Promise<SkillAnalyticsResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/analytics/skills`);
    if (!res.ok) {
      throw new ApiError('Failed to get skill analytics', res.status);
    }
    return res.json();
  }

  async getUserErrors(): Promise<{ errors: UserErrorItem[]; total: number }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/errors`);
    if (!res.ok) {
      throw new ApiError('Failed to load user errors', res.status);
    }
    return res.json();
  }

  async saveUserError(data: SaveErrorRequest): Promise<UserErrorItem> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/errors`, {
      method: 'POST',
      body: JSON.stringify(data),
    });
    if (!res.ok) {
      throw new ApiError('Failed to save error item', res.status);
    }
    return res.json();
  }

  async recallUserError(id: string, answer: string): Promise<RecallErrorResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/errors/${encodeURIComponent(id)}/recall`, {
      method: 'POST',
      body: JSON.stringify({ answer }),
    });
    if (!res.ok) {
      throw new ApiError('Failed to submit recall answer', res.status);
    }
    return res.json();
  }

  async deleteUserError(id: string): Promise<void> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/errors/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    });
    if (!res.ok) {
      throw new ApiError('Failed to delete error item', res.status);
    }
  }

  async generateErrorTutor(payload?: {
    focusSkill?: string;
    focusErrorId?: string;
  }): Promise<ErrorTutorResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/errors/tutor`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload || {}),
    });
    if (!res.ok) {
      throw new ApiError('Failed to generate AI tutor analysis', res.status);
    }
    return res.json();
  }

  async getDashboard(utcOffsetMinutes = 0): Promise<DashboardResponse> {
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 8000);
    try {
      const res = await this.authFetch(
        `${API_BASE_URL}/api/v1/user/dashboard?utc_offset_minutes=${utcOffsetMinutes}`,
        { signal: controller.signal }
      );
      if (!res.ok) {
        const data = await res.json().catch(() => ({}));
        throw new ApiError(data.error || 'Failed to load dashboard', res.status);
      }
      return res.json();
    } finally {
      clearTimeout(timeout);
    }
  }

  async getUserStreak(utcOffsetMinutes = 0): Promise<{ streakDays: number; lastActiveDate: string }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/streak?utc_offset_minutes=${utcOffsetMinutes}`);
    if (!res.ok) {
      throw new ApiError('Failed to get user streak', res.status);
    }
    return res.json();
  }

  async recordUserActivity(
    source: string,
    utcOffsetMinutes = 0
  ): Promise<{ streakDays: number; lastActiveDate: string }> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/activity`, {
      method: 'POST',
      body: JSON.stringify({ source, utcOffsetMinutes }),
      });
    if (!res.ok) {
      throw new ApiError('Failed to record user activity', res.status);
    }
    return res.json();
  }

  async getUserSRSState(): Promise<SRSStateResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/srs`);
    if (!res.ok) {
      throw new ApiError('Failed to get SRS state', res.status);
    }
    return res.json();
  }

  async reviewSRSCard(cardId: string, quality: number): Promise<ReviewSRSCardResponse> {
    const res = await this.authFetch(`${API_BASE_URL}/api/v1/user/srs/review`, {
      method: 'POST',
      body: JSON.stringify({ cardId, quality }),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || 'Failed to review SRS card', res.status, data.code);
    }
    return res.json();
  }

  async getArenaLeaderboard(): Promise<{ leaderboard: ArenaLeaderboardEntry[]; total: number }> {
    const res = await this.publicFetch(`${API_BASE_URL}/api/v1/arena/leaderboard`);
    if (!res.ok) {
      throw new Error('Failed to load arena leaderboard');
    }
    return res.json();
  }
}



export interface XPEvent {
  id: string;
  userId: string;
  eventType: string;
  idempotencyKey: string;
  xp: number;
  createdAt: string;
}




export interface AIUsageRow {
  day: string;
  model: string;
  kind: string;
  calls: number;
  promptTokens: number;
  completionTokens: number;
  cost: number;
}

export interface AIUsageSummary {
  days: number;
  currency: string;
  promptTokens: number;
  completionTokens: number;
  calls: number;
  cost: number;
  rows: AIUsageRow[];
}

export interface PlacementResult {
  available: boolean;
  level?: string;
  overall?: number;
  completedAt?: string;
  sessionId?: string;
}

export interface DailyLimits {
  date: string;
  mockUsed: number;
  mockLimit: number;
  speakingUsed: number;
  speakingLimit: number;
}

export interface XPProfile {
  total: number;
  weekly: number;
  weekStart: string;
  league: string;
  nextLeague?: string;
  nextAt?: number;
  leagueBasis: string;
  history: XPEvent[];
}

export interface CoachEvidence {
  span: string;
  rule: string;
  fix: string;
}

export interface CoachItem {
  questionId: string;
  questionType: string;
  status: 'COMPLETED' | 'FAILED' | 'PENDING' | 'EMPTY' | string;
  score: number;
  cefrLevel: string;
  provider: string;
  evaluatorVersion: string;
  feedback: string;
  transcriptSource?: 'server' | 'client' | 'none' | string;
  recommendations: string[];
  evidence: CoachEvidence[];
  previousScore?: number;
  scoreDelta?: number;
  improvements: string[];
  practiceUrl: string;
}

export interface CoachReport {
  sessionId: string;
  available: boolean;
  items: CoachItem[];
  notice?: string;
}

export interface ArenaLeaderboardEntry {
  rank: number;
  userId: string;
  name: string;
  elo: number;
  league: string;
  winRate: string;
  avatar?: string;
  /** Where the rating comes from. Arena duels are not persisted yet. */
  ratingSource?: string;
  /** Best completed mock score behind the rating. */
  bestScore?: number;
}

export interface CalibrationReview {
  id: string;
  evaluationId: string;
  reviewerId: string;
  skill: 'speaking' | 'writing';
  rubricScore: number;
  notes: string;
  isAdjudication: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface CalibrationQueueItem {
  evaluationId: string;
  sessionId: string;
  questionId: string;
  questionType: string;
  skill: 'speaking' | 'writing';
  promptText: string;
  responseText: string;
  audioUrl?: string;
  modelScore: number;
  modelRubricScore: number;
  provider: string;
  evaluatorVersion: string;
  feedbackStatus: string;
  createdAt: string;
  reviews: CalibrationReview[];
  reviewCount: number;
  adjudicatedScore?: number;
  myScore?: number;
}

export interface CalibrationDriftSlice {
  evaluatorVersion: string;
  provider: string;
  count: number;
  humanModelQwk: number;
  mae: number;
  meanBias: number;
}

export interface CalibrationSkillMetrics {
  skill: string;
  reviewedCount: number;
  adjudicatedCount: number;
  humanModelQwk: number;
  humanHumanQwk: number;
  pearsonR: number;
  mae: number;
  meanBias: number;
  driftAlert: boolean;
  driftSlices: CalibrationDriftSlice[];
}

export interface CalibrationReportResponse {
  overall: CalibrationSkillMetrics;
  speaking: CalibrationSkillMetrics;
  writing: CalibrationSkillMetrics;
  consentPolicyNote: string;
}

export interface ActiveDeviceSession {
  id: string;
  userAgent: string;
  ipPrefix: string;
  createdAt: string;
  expiresAt: string;
  isCurrent: boolean;
}

export interface ShortlistItem {
  userId: string;
  institutionId: string;
  institutionName: string;
  country: string;
  minScore: number;
  requirementSource?: string;
  requirementCheckedAt?: string;
  notes?: string;
  tier?: 'reach' | 'target' | 'safety' | 'unverified' | 'needs_baseline';
  createdAt: string;
}

export interface ShortlistResponse {
  items: ShortlistItem[];
  estimatedRange?: {
    low: number;
    high: number;
    confidence: 'low' | 'medium' | 'high';
    basis: string;
  };
}

export interface EmailPreferences {
  digestEnabled: boolean;
  reminderEnabled: boolean;
  streakAlertEnabled: boolean;
  preferredHour: number;
}

export interface Cohort {
  id: string;
  teacherId: string;
  name: string;
  joinCode: string;
  description: string;
  createdAt: string;
}

export interface CohortSummary extends Cohort {
  studentCount: number;
  activeWeekCount: number;
  assignmentCount: number;
  averageScore?: number;
}

export interface CohortStudentProgress {
  studentId: string;
  name: string;
  email: string;
  joinedAt: string;
  latestScore?: number;
  completedTests: number;
  currentStreak: number;
  daysSinceActive: number;
  atRisk: boolean;
}

export interface CohortAssignment {
  id: string;
  cohortId: string;
  title: string;
  taskType: string;
  dueDate: string;
  instructions: string;
  createdAt: string;
}

export interface TeacherEvaluationNote {
  id: string;
  evaluationId: string;
  teacherId: string;
  overrideScore?: number;
  comment: string;
  createdAt: string;
  updatedAt: string;
}

export interface TeacherReviewItem {
  evaluationId: string;
  sessionId: string;
  studentId: string;
  studentName: string;
  questionId: string;
  questionType: string;
  prompt: string;
  answerText: string;
  aiScore: number;
  feedback: string;
  overrideScore?: number;
  comment: string;
  createdAt: string;
}

export interface CohortWorkspace {
  cohort: CohortSummary;
  students: CohortStudentProgress[];
  assignments: CohortAssignment[];
  reviews: TeacherReviewItem[];
}

export interface StudentCohortView {
  cohort: Cohort;
  teacherName: string;
  assignments: CohortAssignment[];
  feedback: TeacherReviewItem[];
}

export const api = new ApiClient();
