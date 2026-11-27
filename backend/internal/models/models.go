package models

import (
	"encoding/json"
	"time"
)

type User struct {
	ID                         string     `json:"id"`
	Email                      string     `json:"email"`
	PasswordHash               string     `json:"-"`
	Name                       string     `json:"name"`
	Role                       string     `json:"role"` // "student", "editor", "admin", "superadmin"
	AvatarURL                  string     `json:"avatarUrl"`
	Locale                     string     `json:"locale"`
	TokenVersion               int        `json:"-"`
	EmailVerified              bool       `json:"emailVerified"`
	EmailVerificationTokenHash string     `json:"-"`
	EmailVerificationExpires   *time.Time `json:"-"`
	CreatedAt                  time.Time  `json:"createdAt"`
	UpdatedAt                  time.Time  `json:"updatedAt"`
}

type AdminAudit struct {
	ID        string    `json:"id"`
	ActorID   string    `json:"actorId"`
	Action    string    `json:"action"`
	TargetID  string    `json:"targetId"`
	IP        string    `json:"ip"`
	CreatedAt time.Time `json:"createdAt"`
}

type PasswordResetToken struct {
	TokenHash string     `json:"-"`
	UserID    string     `json:"userId"`
	ExpiresAt time.Time  `json:"expiresAt"`
	UsedAt    *time.Time `json:"usedAt,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
}

type CalibrationConsent struct {
	UserID         string     `json:"userId"`
	ConsentVersion string     `json:"consentVersion"`
	GrantedAt      time.Time  `json:"grantedAt"`
	RevokedAt      *time.Time `json:"revokedAt,omitempty"`
}

type TheoryCatalogLesson struct {
	ID              string          `json:"id"`
	Number          int             `json:"number"`
	Slug            string          `json:"slug"`
	TitleRu         string          `json:"title_ru"`
	TitleEn         string          `json:"title_en"`
	Category        string          `json:"category"`
	CategoryLabelRu string          `json:"category_label_ru"`
	CategoryLabelEn string          `json:"category_label_en"`
	Format          string          `json:"format"`
	Scoring         string          `json:"scoring"`
	TimeLimit       string          `json:"time_limit"`
	Rules           json.RawMessage `json:"rules"`
	StrategySteps   json.RawMessage `json:"strategy_steps"`
	Formula         string          `json:"formula"`
	Examples        json.RawMessage `json:"examples"`
	Pitfalls        json.RawMessage `json:"pitfalls"`
	IsTrackable     bool            `json:"is_trackable"`
	PublishStatus   string          `json:"publish_status"`
	Version         string          `json:"version"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

type TheoryCatalogResponse struct {
	Version   string                `json:"version"`
	UpdatedAt time.Time             `json:"updated_at"`
	Status    string                `json:"status"`
	Lessons   []TheoryCatalogLesson `json:"lessons"`
}

type TheoryProgress struct {
	ID          string    `json:"id"`
	UserID      string    `json:"userId"`
	LessonSlug  string    `json:"lessonSlug"`
	IsCompleted bool      `json:"isCompleted"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type Question struct {
	ID             string          `json:"id"`
	Type           string          `json:"type"`           // READ_SELECT, FILL_BLANKS, C_TEST, LISTEN_TYPE, etc.
	DifficultyBand string          `json:"difficultyBand"` // A2, B1, B2, C1, C2
	ContentPayload json.RawMessage `json:"contentPayload"`
	CorrectAnswers json.RawMessage `json:"correctAnswers,omitempty"` // Omitted in student test responses
	TimeLimitSec   int             `json:"timeLimitSec"`
	IsActive       bool            `json:"isActive"`
	IrtB           *float64        `json:"-"`
	IrtA           *float64        `json:"-"`
	ExposureCount  int             `json:"-"`
	CorrectCount   int             `json:"-"`
	CreatedAt      time.Time       `json:"createdAt"`
}

type BlueprintStage struct {
	StageName     string `json:"stageName"`
	DisplayName   string `json:"displayName"`
	SkillCategory string `json:"skillCategory"` // "reading", "listening", "writing", "speaking", "integrated"
	ItemCount     int    `json:"itemCount"`
	TimeLimitSec  int    `json:"timeLimitSec"`
	Description   string `json:"description"`
}

type ExamBlueprint struct {
	Version     string           `json:"version"`     // "2025.1"
	TotalStages int              `json:"totalStages"` // 13
	Stages      []BlueprintStage `json:"stages"`
}

// GetDefaultExamBlueprint returns the official modern DET 13-task structure
func GetDefaultExamBlueprint() ExamBlueprint {
	return ExamBlueprint{
		Version:     "2026.1",
		TotalStages: 13,
		Stages: []BlueprintStage{
			{
				StageName:     "READ_SELECT",
				DisplayName:   "Read and Select",
				SkillCategory: "reading",
				ItemCount:     15,
				TimeLimitSec:  75, // 5s per word
				Description:   "Select real English words from pseudo words",
			},
			{
				StageName:     "FILL_BLANKS",
				DisplayName:   "Fill in the Blanks",
				SkillCategory: "reading",
				ItemCount:     6,
				TimeLimitSec:  120, // 20s per item
				Description:   "Complete the missing word in context",
			},
			{
				StageName:     "C_TEST",
				DisplayName:   "Read and Complete",
				SkillCategory: "reading",
				ItemCount:     1,
				TimeLimitSec:  180, // 3 minutes
				Description:   "Complete missing letters in a passage",
			},
			{
				StageName:     "LISTEN_TYPE",
				DisplayName:   "Listen and Type",
				SkillCategory: "listening",
				ItemCount:     3,
				TimeLimitSec:  180, // 60s per item
				Description:   "Type the statement you hear",
			},
			{
				StageName:     "INTERACTIVE_READING",
				DisplayName:   "Interactive Reading",
				SkillCategory: "reading",
				ItemCount:     2,
				TimeLimitSec:  420, // 7 minutes
				Description:   "Multi-step comprehension of an academic text",
			},
			{
				StageName:     "INTERACTIVE_LISTENING",
				DisplayName:   "Interactive Listening",
				SkillCategory: "listening",
				ItemCount:     2,
				TimeLimitSec:  240, // 4 minutes
				Description:   "Conversational dialogue and passage summary",
			},
			{
				StageName:     "WRITE_PHOTO",
				DisplayName:   "Write About the Photo",
				SkillCategory: "writing",
				ItemCount:     3,
				TimeLimitSec:  180, // 60s per photo
				Description:   "Write one or more complete sentences describing an image",
			},
			{
				StageName:     "INTERACTIVE_WRITING",
				DisplayName:   "Interactive Writing",
				SkillCategory: "writing",
				ItemCount:     2,
				TimeLimitSec:  480, // 5 min prompt + 3 min follow-up
				Description:   "Two-part connected academic writing task",
			},
			{
				StageName:     "SPEAK_PHOTO",
				DisplayName:   "Speak About the Photo",
				SkillCategory: "speaking",
				ItemCount:     1,
				TimeLimitSec:  90,
				Description:   "Speak for 90 seconds describing an image in detail",
			},
			{
				StageName:     "READ_THEN_SPEAK",
				DisplayName:   "Read, Then Speak",
				SkillCategory: "speaking",
				ItemCount:     1,
				TimeLimitSec:  90,
				Description:   "Read a written prompt and speak on the topic for 90 seconds",
			},
			{
				StageName:     "INTERACTIVE_SPEAKING",
				DisplayName:   "Interactive Speaking",
				SkillCategory: "speaking",
				ItemCount:     6,
				TimeLimitSec:  210, // 6 turns x 35s
				Description:   "Sequential multi-turn conversational speaking",
			},
			{
				StageName:     "WRITING_SAMPLE",
				DisplayName:   "Writing Sample",
				SkillCategory: "writing",
				ItemCount:     1,
				TimeLimitSec:  300, // 5 minutes
				Description:   "Extended argument or discussion essay",
			},
			{
				StageName:     "SPEAKING_SAMPLE",
				DisplayName:   "Speaking Sample",
				SkillCategory: "speaking",
				ItemCount:     1,
				TimeLimitSec:  180, // 3 minutes
				Description:   "Extended spoken response on an open topic",
			},
		},
	}
}

type TestSession struct {
	ID                 string          `json:"id"`
	UserID             string          `json:"userId"`
	CandidateName      string          `json:"candidateName"`
	Status             string          `json:"status"` // IN_PROGRESS, COMPLETED, ABANDONED
	CurrentStage       int             `json:"currentStage"`
	StageName          string          `json:"stageName"`
	DifficultyLevel    string          `json:"difficultyLevel"` // A2, B1, B2, C1
	Theta              float64         `json:"theta,omitempty"`
	ThetaSE            float64         `json:"thetaSe,omitempty"`
	Mode               string          `json:"mode"`            // full, diagnostic
	BlueprintVersion   string          `json:"blueprintVersion"`
	ScoringVersion     string          `json:"scoringVersion"`
	ContentSnapshot    json.RawMessage `json:"contentSnapshot,omitempty"`
	OverallScore       *int            `json:"overallScore,omitempty"`
	ReadingScore       *int            `json:"readingScore,omitempty"`
	ListeningScore     *int            `json:"listeningScore,omitempty"`
	WritingScore       *int            `json:"writingScore,omitempty"`
	SpeakingScore      *int            `json:"speakingScore,omitempty"`
	LiteracyScore      *int            `json:"literacyScore,omitempty"`
	ComprehensionScore *int            `json:"comprehensionScore,omitempty"`
	ProductionScore    *int            `json:"productionScore,omitempty"`
	ConversationScore  *int            `json:"conversationScore,omitempty"`
	DeadlineAt         *time.Time      `json:"deadlineAt,omitempty"`
	CreatedAt          time.Time       `json:"createdAt"`
	CompletedAt        *time.Time      `json:"completedAt,omitempty"`
}

type QuestionResponse struct {
	ID           string          `json:"id"`
	SessionID    string          `json:"sessionId"`
	QuestionID   string          `json:"questionId"`
	UserResponse json.RawMessage `json:"userResponse"`
	IsCorrect    *bool           `json:"isCorrect,omitempty"`
	RawScore     float64         `json:"rawScore,omitempty"`
	TimeSpentSec int             `json:"timeSpentSec"`
	CreatedAt    time.Time       `json:"createdAt"`
}

type Certificate struct {
	ID                 string    `json:"id"`
	UserID             string    `json:"userId"`
	TestSessionID      string    `json:"testSessionId"`
	CandidateName      string    `json:"candidateName"`
	OverallScore       int       `json:"overallScore"`
	ReadingScore       int       `json:"readingScore,omitempty"`
	ListeningScore     int       `json:"listeningScore,omitempty"`
	WritingScore       int       `json:"writingScore,omitempty"`
	SpeakingScore      int       `json:"speakingScore,omitempty"`
	LiteracyScore      int       `json:"literacyScore"`
	ComprehensionScore int       `json:"comprehensionScore"`
	ProductionScore    int       `json:"productionScore"`
	ConversationScore  int       `json:"conversationScore"`
	IssuedAt           time.Time `json:"issuedAt"`
	PDFURL             string    `json:"pdfUrl"`
	IsVerified         bool      `json:"isVerified"`
}

type WeeklyReport struct {
	WeekStart       string   `json:"weekStart"`
	WeekEnd         string   `json:"weekEnd"`
	StudyDays       int      `json:"studyDays"`
	Sessions        int      `json:"sessions"`
	MockTests       int      `json:"mockTests"`
	SRSReviews      int      `json:"srsReviews"`
	ErrorsAdded     int      `json:"errorsAdded"`
	ErrorsMastered  int      `json:"errorsMastered"`
	CurrentEstimate int      `json:"currentEstimate"`
	RangeLow        int      `json:"rangeLow"`
	RangeHigh       int      `json:"rangeHigh"`
	WeakestSkill    string   `json:"weakestSkill"`
	Recommendations []string `json:"recommendations"`
}

type AdBanner struct {
	ID          string    `json:"id"`
	Placement   string    `json:"placement"` // HEADER, FOOTER
	ImageURL    string    `json:"imageUrl"`
	TargetURL   string    `json:"targetUrl"`
	AltText     string    `json:"altText"`
	IsActive    bool      `json:"isActive"`
	Impressions int       `json:"impressions"`
	Clicks      int       `json:"clicks"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Institution represents a university or college accepting Duolingo English Test
type Institution struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Country        string    `json:"country"`
	City           string    `json:"city"`
	State          string    `json:"state,omitempty"`
	MinScore       int       `json:"minScore"` // e.g. 105, 115, 120, 125, 130
	SubscoreReqs   string    `json:"subscoreReqs,omitempty"`
	Latitude       float64   `json:"latitude"`
	Longitude      float64   `json:"longitude"`
	WebsiteURL     string    `json:"websiteUrl"`
	LogoURL        string    `json:"logoUrl,omitempty"`
	Category       string    `json:"category"` // "Ivy League", "Top Global", "Public Ivy", "Canadian Top", "Russell Group", "STEM", "Europe"
	AcceptanceRate string    `json:"acceptanceRate,omitempty"`
	Programs       []string  `json:"programs"` // e.g. ["Undergraduate", "Graduate"]
	CreatedAt      time.Time `json:"createdAt"`
}

// Request and Response DTOs

type RegisterRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
	Locale   string `json:"locale,omitempty"`
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type OAuthLoginRequest struct {
	Provider     string `json:"provider"`              // "google", "apple", "vk", "yandex"
	Code         string `json:"code"`                  // OAuth authorization code or token
	RedirectURI  string `json:"redirectUri,omitempty"` // redirect URI used in auth flow
	Email        string `json:"email,omitempty"`
	Name         string `json:"name,omitempty"`
	AvatarURL    string `json:"avatarUrl,omitempty"`
	DeviceID     string `json:"deviceId,omitempty"`     // VK ID device_id
	CodeVerifier string `json:"codeVerifier,omitempty"` // PKCE code_verifier
	Nonce        string `json:"nonce,omitempty"`        // OIDC nonce for Google/Apple
	State        string `json:"state,omitempty"`        // server-issued OAuth transaction state
}

type UpdateProfileRequest struct {
	Name      string `json:"name,omitempty"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

type OAuthTransaction struct {
	ID           string     `json:"id"`
	StateHash    string     `json:"-"`
	Nonce        string     `json:"-"`
	PKCEVerifier string     `json:"-"`
	Provider     string     `json:"provider"`
	Action       string     `json:"action"`
	RedirectURI  string     `json:"redirectUri"`
	UserID       string     `json:"userId,omitempty"`
	ExpiresAt    time.Time  `json:"expiresAt"`
	ConsumedAt   *time.Time `json:"consumedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
}

type OAuthStartRequest struct {
	Provider    string `json:"provider"`
	Action      string `json:"action"`
	RedirectURI string `json:"redirectUri"`
}

type OAuthStartResponse struct {
	URL   string `json:"url"`
	State string `json:"state"`
}

type OAuthURLResponse struct {
	Provider string `json:"provider"`
	URL      string `json:"url"`
}

type AuthResponse struct {
	Token                string `json:"token,omitempty"`
	User                 User   `json:"user"`
	VerificationRequired bool   `json:"verificationRequired,omitempty"`
}

type ToggleTheoryRequest struct {
	LessonSlug string `json:"lessonSlug"`
}

type TheoryProgressResponse struct {
	CompletedLessons []string `json:"completedLessons"`
	TotalLessons     int      `json:"totalLessons"`
	ProgressPercent  int      `json:"progressPercent"`
	IsAllCompleted   bool     `json:"isAllCompleted"`
}

// DashboardResponse is the single payload used by the authenticated dashboard.
// It deliberately omits heavy session internals such as content snapshots.
type DashboardResponse struct {
	Streak          UserStreak             `json:"streak"`
	Theory          TheoryProgressResponse `json:"theory"`
	Sessions        []TestSession          `json:"sessions"`
	StudyPlan       *StudyPlanResponse     `json:"studyPlan"`
	GoalsConfigured bool                   `json:"goalsConfigured"`
	BestWpm         int                    `json:"bestWpm"`
	Errors          []UserErrorItem        `json:"errors"`
}

type StartSessionRequest struct {
	CandidateName   string `json:"candidateName,omitempty"`
	DifficultyLevel string `json:"difficultyLevel,omitempty"` // Default B1
	Mode            string `json:"mode,omitempty"`            // full, diagnostic
}

type SubmitResponseRequest struct {
	QuestionID   string          `json:"questionId"`
	UserResponse json.RawMessage `json:"userResponse"`
	RawScore     float64         `json:"rawScore"` // 0.0 - 1.0
	TimeSpentSec int             `json:"timeSpentSec"`
}

type StageCompleteRequest struct {
	StageName        string  `json:"stageName"`
	Accuracy         float64 `json:"accuracy"` // 0.0 - 1.0
	TotalQuestions   int     `json:"totalQuestions"`
	CorrectQuestions int     `json:"correctQuestions"`
}

type CompleteSessionRequest struct {
	ReadSelectAccuracy        float64 `json:"readSelectAccuracy,omitempty"`
	FillBlanksAccuracy        float64 `json:"fillBlanksAccuracy,omitempty"`
	CTestAccuracy             float64 `json:"cTestAccuracy,omitempty"`
	ListenTypeAccuracy        float64 `json:"listenTypeAccuracy,omitempty"`
	InteractiveReadingScore   float64 `json:"interactiveReadingScore,omitempty"`
	InteractiveListeningScore float64 `json:"interactiveListeningScore,omitempty"`
	WritingScore              float64 `json:"writingScore,omitempty"`
	SpeakingScore             float64 `json:"speakingScore,omitempty"`
}

type CalculatedScores struct {
	Overall       int `json:"overall"`
	Reading       int `json:"reading"`
	Listening     int `json:"listening"`
	Writing       int `json:"writing"`
	Speaking      int `json:"speaking"`
	Literacy      int `json:"literacy"`
	Comprehension int `json:"comprehension"`
	Production    int `json:"production"`
	Conversation  int `json:"conversation"`

	// Honesty metadata. A skill without recorded server-verified responses is
	// reported as not measured instead of borrowing a score from another skill.
	Completeness      float64  `json:"completeness"`
	Confidence        string   `json:"confidence"`
	RangeLow          int      `json:"rangeLow"`
	RangeHigh         int      `json:"rangeHigh"`
	NotMeasured       []string `json:"notMeasured,omitempty"`
	AnsweredQuestions int      `json:"answeredQuestions"`
	TimeoutEvents     int      `json:"timeoutEvents"`
	AnswerCoverage    float64  `json:"answerCoverage"`
}

type SessionDetailsResponse struct {
	Session   TestSession        `json:"session"`
	Questions []Question         `json:"questions"`
	Responses []QuestionResponse `json:"responses"`
	Blueprint ExamBlueprint      `json:"blueprint"`
}

type SessionCompleteResponse struct {
	Session             TestSession      `json:"session"`
	Scores              CalculatedScores `json:"scores"`
	CertificateEligible bool             `json:"certificateEligible"`
	Certificate         *Certificate     `json:"certificate,omitempty"`
}

type ReviewItem struct {
	QuestionID    string  `json:"questionId"`
	QuestionType  string  `json:"questionType"`
	StageName     string  `json:"stageName"`
	Prompt        string  `json:"prompt"`
	UserAnswer    string  `json:"userAnswer"`
	CorrectAnswer string  `json:"correctAnswer,omitempty"`
	IsCorrect     bool    `json:"isCorrect"`
	RawScore      float64 `json:"rawScore"`
	TimeSpentSec  int     `json:"timeSpentSec"`
}

type ReviewSkill struct {
	Name     string  `json:"name"`
	Score    int     `json:"score"`
	Correct  int     `json:"correct"`
	Total    int     `json:"total"`
	Accuracy float64 `json:"accuracy"`
}

type ReviewPlanItem struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Href        string `json:"href"`
	Minutes     int    `json:"minutes"`
	Reason      string `json:"reason"`
}

type SessionReviewResponse struct {
	SessionID  string           `json:"sessionId"`
	Items      []ReviewItem     `json:"items"`
	Skills     []ReviewSkill    `json:"skills"`
	WeeklyPlan []ReviewPlanItem `json:"weeklyPlan"`
	NextAction string           `json:"nextAction"`
}

type SessionQuestion struct {
	SessionID        string          `json:"sessionId"`
	QuestionID       string          `json:"questionId"`
	StageName        string          `json:"stageName"`
	Position         int             `json:"position"`
	IssuedAt         time.Time       `json:"issuedAt"`
	DeadlineAt       time.Time       `json:"deadlineAt"`
	QuestionSnapshot json.RawMessage `json:"questionSnapshot,omitempty"`
}

type SessionEvent struct {
	ID         string          `json:"id"`
	SessionID  string          `json:"sessionId"`
	EventType  string          `json:"eventType"`
	StageName  string          `json:"stageName"`
	QuestionID string          `json:"questionId,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	CreatedAt  time.Time       `json:"createdAt"`
}

type VocabularyEntry struct {
	ID           string    `json:"id"`
	Word         string    `json:"word"`
	IPA          string    `json:"ipa,omitempty"`
	PartOfSpeech string    `json:"pos,omitempty"`
	Level        string    `json:"level"`
	MeaningRu    string    `json:"meaningRu"`
	DefinitionEn string    `json:"definitionEn"`
	Example      string    `json:"example,omitempty"`
	Collocations []string  `json:"collocations,omitempty"`
	Source       string    `json:"source"`
	SourceURL    string    `json:"sourceUrl,omitempty"`
	Status       string    `json:"status"`
	Version      string    `json:"version"`
	ReviewedAt   time.Time `json:"reviewedAt"`
}

// Admin & CRM DTOs

type AdminStats struct {
	TotalUsers          int            `json:"totalUsers"`
	TotalSessions       int            `json:"totalSessions"`
	CompletedSessions   int            `json:"completedSessions"`
	AverageScore        float64        `json:"averageScore"`
	TotalCertificates   int            `json:"totalCertificates"`
	ActiveBanners       int            `json:"activeBanners"`
	TotalBannerClicks   int            `json:"totalBannerClicks"`
	TotalQuestions      int            `json:"totalQuestions"`
	TotalInstitutions   int            `json:"totalInstitutions"`
	ScoreDistribution   map[string]int `json:"scoreDistribution"`
	RecentRegistrations []User         `json:"recentRegistrations"`
}

type UpdateUserRoleRequest struct {
	Role string `json:"role"`
}

type CreateBannerRequest struct {
	Placement string `json:"placement"`
	ImageURL  string `json:"imageUrl"`
	TargetURL string `json:"targetUrl"`
	AltText   string `json:"altText"`
	IsActive  bool   `json:"isActive"`
}

type CreateQuestionRequest struct {
	Type           string          `json:"type"`
	DifficultyBand string          `json:"difficultyBand"`
	ContentPayload json.RawMessage `json:"contentPayload"`
	CorrectAnswers json.RawMessage `json:"correctAnswers"`
	TimeLimitSec   int             `json:"timeLimitSec"`
	IsActive       bool            `json:"isActive"`
}

type CreateInstitutionRequest struct {
	Name           string   `json:"name"`
	Country        string   `json:"country"`
	City           string   `json:"city"`
	State          string   `json:"state,omitempty"`
	MinScore       int      `json:"minScore"`
	SubscoreReqs   string   `json:"subscoreReqs,omitempty"`
	Latitude       float64  `json:"latitude"`
	Longitude      float64  `json:"longitude"`
	WebsiteURL     string   `json:"websiteUrl"`
	LogoURL        string   `json:"logoUrl,omitempty"`
	Category       string   `json:"category"`
	AcceptanceRate string   `json:"acceptanceRate,omitempty"`
	Programs       []string `json:"programs"`
}

// Social Accounts & Identity Linking DTOs

type RefreshToken struct {
	ID        string     `json:"id"`
	UserID    string     `json:"userId"`
	TokenHash string     `json:"-"`
	UserAgent string     `json:"userAgent,omitempty"`
	IPPrefix  string     `json:"ipPrefix,omitempty"`
	ExpiresAt time.Time  `json:"expiresAt"`
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
}

type ActiveDeviceSession struct {
	ID        string    `json:"id"`
	UserAgent string    `json:"userAgent"`
	IPPrefix  string    `json:"ipPrefix"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	IsCurrent bool      `json:"isCurrent"`
}

type SocialAccount struct {
	ID             string    `json:"id"`
	UserID         string    `json:"userId"`
	Provider       string    `json:"provider"` // "google", "vk", "yandex", "apple"
	ProviderUserID string    `json:"providerUserId"`
	Email          string    `json:"email"`
	CreatedAt      time.Time `json:"createdAt"`
}

type LinkedProvidersResponse struct {
	Providers   []SocialAccount `json:"providers"`
	HasPassword bool            `json:"hasPassword"`
	Email       string          `json:"email"`
}

type SetPasswordRequest struct {
	OldPassword string `json:"oldPassword,omitempty"`
	NewPassword string `json:"newPassword"`
}

type LinkProviderRequest struct {
	Provider       string `json:"provider"`
	Code           string `json:"code,omitempty"`
	Token          string `json:"token,omitempty"`
	Email          string `json:"email,omitempty"`
	ProviderUserID string `json:"providerUserId,omitempty"`
	DeviceID       string `json:"deviceId,omitempty"`
	CodeVerifier   string `json:"codeVerifier,omitempty"`
	RedirectURI    string `json:"redirectUri,omitempty"`
	Nonce          string `json:"nonce,omitempty"`
	State          string `json:"state,omitempty"`
}

// Media Asset models

type MediaAsset struct {
	ID          string    `json:"id"`
	UserID      string    `json:"userId"`
	SessionID   string    `json:"sessionId,omitempty"`
	QuestionID  string    `json:"questionId,omitempty"`
	FileType    string    `json:"fileType"`
	FilePath    string    `json:"-"`
	URL         string    `json:"url"`
	FileSize    int64     `json:"fileSize"`
	DurationSec float64   `json:"durationSec"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Rubric & NLP Evaluation Models

type EvidenceSpan struct {
	Start      int    `json:"start"`
	End        int    `json:"end"`
	Text       string `json:"text"`
	Label      string `json:"label"`
	Suggestion string `json:"suggestion,omitempty"`
}

type EvaluationResult struct {
	ID                     string        `json:"id"`
	ResponseID             string        `json:"responseId,omitempty"`
	SessionID              string        `json:"sessionId"`
	QuestionID             string        `json:"questionId"`
	QuestionType           string        `json:"questionType"`
	Status                 string        `json:"status"` // "COMPLETED", "EMPTY", "INSUFFICIENT", "FAILED"
	Score                  float64       `json:"score"`  // 0.0 - 1.0 calibrated ratio
	WordCount              int           `json:"wordCount"`
	UniqueWords            int           `json:"uniqueWords"`
	LexicalDiversity       float64       `json:"lexicalDiversity"` // TTR
	AcademicWords          []string      `json:"academicWords"`
	Connectors             []string      `json:"connectors"`
	RelevanceScore         float64       `json:"relevanceScore"`
	CEFRLevel              string        `json:"cefrLevel"` // "A1", "A2", "B1", "B2", "C1", "C2"
	SpeakingDuration       float64       `json:"speakingDuration,omitempty"`
	WPM                    float64       `json:"wpm,omitempty"`
	SpeechRate             float64       `json:"speechRate,omitempty"`
	PauseRatio             float64       `json:"pauseRatio,omitempty"`
	PauseCount             int           `json:"pauseCount,omitempty"`
	FillerCount            int           `json:"fillerCount,omitempty"`
	PronunciationStability float64       `json:"pronunciationStability,omitempty"`
	Pauses                 []SpeechPause `json:"pauses,omitempty"`
	// Pronunciation is word-level clarity feedback computed in the browser.
	// It is display-only: it never contributes to Score. See PronunciationReport.
	Pronunciation    *PronunciationReport `json:"pronunciation,omitempty"`
	Recommendations  []string             `json:"recommendations"`
	AudioURL         string               `json:"audioUrl,omitempty"`
	Transcript       string               `json:"transcript,omitempty"`
	TranscriptSource string               `json:"transcriptSource,omitempty"`
	Provider         string               `json:"provider,omitempty"`
	EvaluatorVersion string               `json:"evaluatorVersion,omitempty"`
	FeedbackStatus   string               `json:"feedbackStatus,omitempty"`
	Feedback         string               `json:"feedback,omitempty"`
	EvidenceSpans    []EvidenceSpan       `json:"evidenceSpans,omitempty"`
	Rubric           []RubricCriterion    `json:"rubric,omitempty"`
	NextAction       string               `json:"nextAction,omitempty"`
	RetryCount       int                  `json:"retryCount,omitempty"`
	LastError        string               `json:"lastError,omitempty"`
	CreatedAt        time.Time            `json:"createdAt"`
}

type RubricCriterion struct {
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Score      float64 `json:"score"`
	Band       string  `json:"band"`
	Evidence   string  `json:"evidence"`
	Suggestion string  `json:"suggestion"`
}

type SpeechPause struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// PronunciationWord is one measured word of a speaking answer.
//
// Score is a clarity index (0..1) derived from measured voicing, loudness and
// articulation, relative to the same speaker's median word. It is NOT phoneme
// accuracy: the project has no forced aligner or phoneme acoustic model.
type PronunciationWord struct {
	Word          string  `json:"word"`
	Start         float64 `json:"start"`
	End           float64 `json:"end"`
	Score         float64 `json:"score"`
	Issue         string  `json:"issue,omitempty"`
	Confidence    float64 `json:"confidence,omitempty"`
	ReferenceWord string  `json:"referenceWord,omitempty"`
	// ReferencePhonemes and SpokenPhonemes are G2P sequences derived from the
	// expected and recognised text. They are not acoustic posteriors.
	ReferencePhonemes []string `json:"referencePhonemes,omitempty"`
	SpokenPhonemes    []string `json:"spokenPhonemes,omitempty"`
	PhonemeDistance   int      `json:"phonemeDistance,omitempty"`
	PhonemeScore      float64  `json:"phonemeScore,omitempty"`
}

// PronunciationReport is the client-computed word-level clarity panel.
// Method is always "clarity-proxy"; anything claiming phoneme accuracy is
// rejected while parsing.
type PronunciationReport struct {
	Version       int                 `json:"version"`
	Method        string              `json:"method"`
	OverallScore  float64             `json:"overallScore"`
	Words         []PronunciationWord `json:"words"`
	TimingSource  string              `json:"timingSource"`
	DurationSec   float64             `json:"durationSec"`
	MeasuredWords int                 `json:"measuredWords"`
	ReferenceText string              `json:"referenceText,omitempty"`
	// ReferencePlaybackText is the task prompt offered for reference playback.
	// It is never used for alignment.
	ReferencePlaybackText string  `json:"referencePlaybackText,omitempty"`
	ReferenceMatchRate    float64 `json:"referenceMatchRate,omitempty"`
	// PhonemeScore is the mean G2P alignment score over compared word pairs.
	// It is display-only feedback, never a grading input.
	PhonemeScore         float64  `json:"phonemeScore,omitempty"`
	PhonemeMeasuredWords int      `json:"phonemeMeasuredWords,omitempty"`
	PhonemeModel         string   `json:"phonemeModel,omitempty"`
	Notes                []string `json:"notes,omitempty"`
}

// AIUsageEvent is one billable provider call.
type AIUsageEvent struct {
	ID               string    `json:"id"`
	Kind             string    `json:"kind"`
	Model            string    `json:"model"`
	PromptTokens     int       `json:"promptTokens"`
	CompletionTokens int       `json:"completionTokens"`
	CreatedAt        time.Time `json:"createdAt"`
}

// AIUsageRow is an aggregated bucket for the admin dashboard.
type AIUsageRow struct {
	Day              string  `json:"day"`
	Model            string  `json:"model"`
	Kind             string  `json:"kind"`
	Calls            int     `json:"calls"`
	PromptTokens     int     `json:"promptTokens"`
	CompletionTokens int     `json:"completionTokens"`
	Cost             float64 `json:"cost"`
}

// AIUsageSummary is the admin view of provider spending.
type AIUsageSummary struct {
	Days             int          `json:"days"`
	Currency         string       `json:"currency"`
	PromptTokens     int          `json:"promptTokens"`
	CompletionTokens int          `json:"completionTokens"`
	Calls            int          `json:"calls"`
	Cost             float64      `json:"cost"`
	Rows             []AIUsageRow `json:"rows"`
}

// PlacementResult is the estimated level from the onboarding diagnostic.
type PlacementResult struct {
	Available   bool   `json:"available"`
	Level       string `json:"level,omitempty"`
	Overall     int    `json:"overall,omitempty"`
	CompletedAt string `json:"completedAt,omitempty"`
	SessionID   string `json:"sessionId,omitempty"`
}

// DailyLimits is the remaining daily allowance for the expensive actions.
type DailyLimits struct {
	Date          string `json:"date"`
	MockUsed      int    `json:"mockUsed"`
	MockLimit     int    `json:"mockLimit"`
	SpeakingUsed  int    `json:"speakingUsed"`
	SpeakingLimit int    `json:"speakingLimit"`
}

// XPEvent is one immutable reward in the server-side ledger.
type XPEvent struct {
	ID             string          `json:"id"`
	UserID         string          `json:"userId"`
	EventType      string          `json:"eventType"`
	IdempotencyKey string          `json:"idempotencyKey"`
	XP             int             `json:"xp"`
	Metadata       json.RawMessage `json:"metadata,omitempty"`
	CreatedAt      time.Time       `json:"createdAt"`
}

// XPProfile is the retention view derived from the ledger.
type XPProfile struct {
	Total int `json:"total"`
	// Weekly is the XP of the current week (Monday 00:00 UTC).
	Weekly      int       `json:"weekly"`
	WeekStart   string    `json:"weekStart"`
	League      string    `json:"league"`
	NextLeague  string    `json:"nextLeague,omitempty"`
	NextAt      int       `json:"nextAt,omitempty"`
	LeagueBasis string    `json:"leagueBasis"`
	History     []XPEvent `json:"history"`
}

// LearningEvent is an immutable domain event representing a learning action.
type LearningEvent struct {
	ID             string          `json:"id"`
	UserID         string          `json:"userId"`
	EventType      string          `json:"eventType"`
	Payload        json.RawMessage `json:"payload"`
	IdempotencyKey string          `json:"idempotencyKey"`
	CreatedAt      time.Time       `json:"createdAt"`
}

// PracticeAttempt records one exercise submission in the Practice Hub.
type PracticeAttempt struct {
	ID             string          `json:"id"`
	AssignmentID   string          `json:"assignmentId,omitempty"`
	UserID         string          `json:"userId"`
	QuestionType   string          `json:"questionType"`
	QuestionID     string          `json:"questionId,omitempty"`
	PromptContext  string          `json:"promptContext"`
	UserResponse   json.RawMessage `json:"userResponse"`
	IsCorrect      bool            `json:"isCorrect"`
	Score          float64         `json:"score"`
	TimeSpentSec   int             `json:"timeSpentSec"`
	CorrectAnswer  string          `json:"correctAnswer,omitempty"`
	CorrectAnswers json.RawMessage `json:"correctAnswers,omitempty"`
	CreatedAt      time.Time       `json:"createdAt"`
}

// PracticeAssignment is a server-issued drill assignment without private answers.
type PracticeAssignment struct {
	AssignmentID   string          `json:"assignmentId"`
	UserID         string          `json:"-"`
	QuestionID     string          `json:"questionId"`
	QuestionType   string          `json:"questionType"`
	DifficultyBand string          `json:"difficultyBand"`
	ContentPayload json.RawMessage `json:"contentPayload"`
	// CorrectAnswers is the immutable answer snapshot used for grading. It is
	// never serialized to the client.
	CorrectAnswers json.RawMessage `json:"-"`
	TimeLimitSec   int             `json:"timeLimitSec"`
	CreatedAt      time.Time       `json:"createdAt"`
	ConsumedAt     *time.Time      `json:"-"`
	AttemptID      string          `json:"-"`
}

// PracticeGradingResponse is the confirmed server evaluation of a practice assignment.
type PracticeGradingResponse struct {
	AttemptID      string          `json:"attemptId"`
	QuestionID     string          `json:"questionId"`
	QuestionType   string          `json:"questionType"`
	IsCorrect      bool            `json:"isCorrect"`
	Score          float64         `json:"score"`
	ServerGraded   bool            `json:"serverGraded"`
	XPAwarded      int             `json:"xpAwarded"`
	CorrectAnswers json.RawMessage `json:"correctAnswers,omitempty"`
	Feedback       string          `json:"feedback,omitempty"`
}

// TypingAttempt records one completed typing test.
type TypingAttempt struct {
	ID          string    `json:"id"`
	UserID      string    `json:"userId"`
	WPM         int       `json:"wpm"`
	Accuracy    float64   `json:"accuracy"`
	Mode        string    `json:"mode"`
	DurationSec int       `json:"durationSec"`
	CreatedAt   time.Time `json:"createdAt"`
}

// UserSkillMastery tracks mastery levels across specific skill dimensions.
type UserSkillMastery struct {
	UserID        string    `json:"userId"`
	Skill         string    `json:"skill"`
	MasteryScore  float64   `json:"masteryScore"`
	AttemptsCount int       `json:"attemptsCount"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// CoachEvidence is one actionable observation from an evaluation:
// the quoted span, the rule it violates and the concrete fix.
type CoachEvidence struct {
	Span string `json:"span"`
	Rule string `json:"rule"`
	Fix  string `json:"fix"`
}

// CoachItem is the coaching view of one speaking or writing answer.
type CoachItem struct {
	QuestionID       string  `json:"questionId"`
	QuestionType     string  `json:"questionType"`
	Status           string  `json:"status"` // COMPLETED, FAILED, PENDING, EMPTY
	Score            float64 `json:"score"`
	CEFRLevel        string  `json:"cefrLevel"`
	Provider         string  `json:"provider"`
	EvaluatorVersion string  `json:"evaluatorVersion"`
	Feedback         string  `json:"feedback"`
	// TranscriptSource is "server", "client" or "none". A client transcript is
	// produced by the browser and makes the score practice-grade.
	TranscriptSource string          `json:"transcriptSource,omitempty"`
	Recommendations  []string        `json:"recommendations"`
	Evidence         []CoachEvidence `json:"evidence"`
	// PreviousScore and ScoreDelta compare the answer with the previous attempt
	// at the same task type, when one exists.
	PreviousScore *float64 `json:"previousScore,omitempty"`
	ScoreDelta    *float64 `json:"scoreDelta,omitempty"`
	Improvements  []string `json:"improvements"`
	// PracticeURL lets the student rewrite or record the same task again.
	PracticeURL string `json:"practiceUrl"`
}

// CoachReport is the speaking/writing coaching summary of an attempt.
type CoachReport struct {
	SessionID string      `json:"sessionId"`
	Available bool        `json:"available"`
	Items     []CoachItem `json:"items"`
	// Notice explains why coaching is unavailable (for example when the
	// provider failed) instead of showing a zero skill.
	Notice string `json:"notice,omitempty"`
}

type EvaluationQueueStats struct {
	Queued                 int   `json:"queued"`
	Processing             int   `json:"processing"`
	RetryableFailed        int   `json:"retryableFailed"`
	PermanentlyFailed      int   `json:"permanentlyFailed"`
	OldestProcessingAgeSec int64 `json:"oldestProcessingAgeSec"`
}

type EvaluationJob struct {
	ID               string    `json:"id"`
	SessionID        string    `json:"sessionId"`
	QuestionID       string    `json:"questionId"`
	EvaluationID     string    `json:"evaluationId"`
	AudioPath        string    `json:"-"`
	AudioMIME        string    `json:"audioMime,omitempty"`
	ClientTranscript string    `json:"-"`
	Mode             string    `json:"mode"`
	Status           string    `json:"status"`
	Attempts         int       `json:"attempts"`
	MaxAttempts      int       `json:"maxAttempts"`
	NextAttemptAt    time.Time `json:"nextAttemptAt"`
	LastError        string    `json:"lastError,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// Stage D: User Goals, Personalized Study Plan, SRS, and Error Notebook

type UserGoal struct {
	UserID             string         `json:"userId"`
	TargetScore        int            `json:"targetScore"`
	TargetDate         string         `json:"targetDate"` // YYYY-MM-DD
	DailyMinutes       int            `json:"dailyMinutes"`
	TargetUniversityID string         `json:"targetUniversityId,omitempty"`
	Timezone           string         `json:"timezone,omitempty"`
	WeekdayMinutes     map[string]int `json:"weekdayMinutes,omitempty"`
	UpdatedAt          time.Time      `json:"updatedAt"`
}

type UpdateGoalsRequest struct {
	TargetScore        int            `json:"targetScore"`
	TargetDate         string         `json:"targetDate"` // YYYY-MM-DD
	DailyMinutes       int            `json:"dailyMinutes"`
	TargetUniversityID string         `json:"targetUniversityId,omitempty"`
	Timezone           string         `json:"timezone,omitempty"`
	WeekdayMinutes     map[string]int `json:"weekdayMinutes,omitempty"`
}

type DailyTask struct {
	ID          string `json:"id"`
	Type        string `json:"type"` // "srs", "error_recall", "theory", "practice_drill", "mock_test"
	Title       string `json:"title"`
	Description string `json:"description"`
	ActionURL   string `json:"actionUrl"`
	Count       int    `json:"count,omitempty"`
	Priority    string `json:"priority"` // "HIGH", "MEDIUM", "LOW"
	// EstimatedMinutes is the planning cost of the task, so the plan can fit
	// the time the student actually has.
	EstimatedMinutes int `json:"estimatedMinutes"`
	// Reason explains why this task was assigned.
	Reason      string `json:"reason"`
	Completed   bool   `json:"completed"`
	CompletedAt string `json:"completedAt,omitempty"`
}

type StudyPlanResponse struct {
	// Configured is false until the student has chosen a target.
	Configured        bool    `json:"configured"`
	TargetScore        int            `json:"targetScore"`
	TargetDate         string         `json:"targetDate"`
	DaysRemaining      int            `json:"daysRemaining"`
	DailyMinutes       int            `json:"dailyMinutes"`
	TodayBudgetMinutes int            `json:"todayBudgetMinutes,omitempty"`
	Timezone           string         `json:"timezone,omitempty"`
	WeekdayMinutes     map[string]int `json:"weekdayMinutes,omitempty"`
	CurrentEstimate    int            `json:"currentEstimate"`
	WeakestSkill      string  `json:"weakestSkill"`
	WeeklyHoursNeeded float64 `json:"weeklyHoursNeeded"`
	// ReadinessAvailable is false until there is enough evidence. A single
	// attempt never produces a readiness percentage.
	ReadinessAvailable bool        `json:"readinessAvailable"`
	ReadinessPercent   int         `json:"readinessPercent"`
	ReadinessBasis     string      `json:"readinessBasis"`
	StatusMessage      string      `json:"statusMessage"`
	TasksToday         []DailyTask `json:"tasksToday"`
	// EstimatedRange is an honest confidence interval for the current level.
	EstimatedRange *ScoreRange `json:"estimatedRange,omitempty"`
	// NextBestAction is one concrete task, not a generic recommendation.
	NextBestAction *NextBestAction `json:"nextBestAction,omitempty"`
	// ProjectedRange is the trajectory at the target date. It is absent when
	// there is not enough history to estimate a trend.
	ProjectedRange *ProjectedRange `json:"projectedRange,omitempty"`
}

type ScoreRange struct {
	Low        int    `json:"low"`
	High       int    `json:"high"`
	Confidence string `json:"confidence"` // low | medium | high
	Basis      string `json:"basis"`
}

type ProjectedRange struct {
	Low         int     `json:"low"`
	High        int     `json:"high"`
	Target      int     `json:"target"`
	OnTrack     bool    `json:"onTrack"`
	Confidence  string  `json:"confidence"`
	SlopePerDay float64 `json:"slopePerDay"`
	Basis       string  `json:"basis"`
}

type NextBestAction struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Href        string `json:"href"`
	Type        string `json:"type"`
	Minutes     int    `json:"minutes"`
	Reason      string `json:"reason"`
}

// ContextVariant represents an alternative sentence or context for error practice
type ContextVariant struct {
	Prompt        string `json:"prompt"`
	CorrectAnswer string `json:"correctAnswer"`
	Explanation   string `json:"explanation,omitempty"`
}

type UserErrorItem struct {
	ID                   string           `json:"id"`
	UserID               string           `json:"userId"`
	QuestionID           string           `json:"questionId,omitempty"`
	QuestionType         string           `json:"type"`
	Skill                string           `json:"skill,omitempty"`
	Prompt               string           `json:"prompt"`
	UserAnswer           string           `json:"userAnswer"`
	CorrectAnswer        string           `json:"correctAnswer"`
	Explanation          string           `json:"explanation,omitempty"`
	ErrorCategory        string           `json:"errorCategory"` // morpheme, connector, collocation, grammar, vocabulary
	ErrorRule            string           `json:"errorRule"`
	ContextVariants      []ContextVariant `json:"contextVariants,omitempty"`
	ConsecutiveSuccesses int              `json:"consecutiveSuccesses"`
	AttemptsCount        int              `json:"attemptsCount"`
	Mastered             bool             `json:"mastered"`
	IntervalDays         int              `json:"intervalDays"`
	EasinessFactor       float64          `json:"easinessFactor"`
	NextReviewAt         *time.Time       `json:"nextReviewAt,omitempty"`
	LastReviewedAt       *time.Time       `json:"lastReviewedAt,omitempty"`
	CreatedAt            time.Time        `json:"createdAt"`
}

// AdaptivePractice is the error-driven practice plan shown on the dashboard.
type AdaptivePractice struct {
	FocusType  string   `json:"focusType"`
	FocusSlug  string   `json:"focusSlug"`
	Title      string   `json:"title"`
	Reason     string   `json:"reason"`
	ErrorCount int      `json:"errorCount"`
	Minutes    int      `json:"minutes"`
	ErrorIDs   []string `json:"errorIds"`
}

type SaveErrorRequest struct {
	QuestionID      string           `json:"questionId,omitempty"`
	QuestionType    string           `json:"type"`
	Skill           string           `json:"skill,omitempty"`
	Prompt          string           `json:"prompt"`
	UserAnswer      string           `json:"userAnswer"`
	CorrectAnswer   string           `json:"correctAnswer"`
	Explanation     string           `json:"explanation,omitempty"`
	ErrorCategory   string           `json:"errorCategory,omitempty"`
	ErrorRule       string           `json:"errorRule,omitempty"`
	ContextVariants []ContextVariant `json:"contextVariants,omitempty"`
}

type RecallErrorRequest struct {
	Answer string `json:"answer"`
}

type RecallErrorResponse struct {
	Success              bool       `json:"success"`
	ConsecutiveSuccesses int        `json:"consecutiveSuccesses"`
	Mastered             bool       `json:"mastered"`
	IntervalDays         int        `json:"intervalDays,omitempty"`
	EasinessFactor       float64    `json:"easinessFactor,omitempty"`
	NextReviewAt         *time.Time `json:"nextReviewAt,omitempty"`
	CorrectAnswer        string     `json:"correctAnswer"`
	Explanation          string     `json:"explanation,omitempty"`
	Message              string     `json:"message"`
	TransferPrompt       string     `json:"transferPrompt,omitempty"`
	TransferHint         string     `json:"transferHint,omitempty"`
}

type SRSCardProgress struct {
	CardID         string    `json:"cardId"`
	IntervalDays   int       `json:"intervalDays"`
	Repetitions    int       `json:"repetitions"`
	EasinessFactor float64   `json:"easinessFactor"`
	DueDate        string    `json:"dueDate"` // YYYY-MM-DD
	LastReviewedAt time.Time `json:"lastReviewedAt"`
}

type UserStreak struct {
	StreakDays     int    `json:"streakDays"`
	LastActiveDate string `json:"lastActiveDate"`
}

type RecordActivityRequest struct {
	Source           string `json:"source"`
	UTCOffsetMinutes int    `json:"utcOffsetMinutes"`
}

type SRSStats struct {
	StreakDays      int    `json:"streakDays"`
	LastStudiedDate string `json:"lastStudiedDate"` // YYYY-MM-DD
	TotalReviewed   int    `json:"totalReviewed"`
}

type SRSStateResponse struct {
	Stats         SRSStats                   `json:"stats"`
	Cards         map[string]SRSCardProgress `json:"cards"`
	OverdueCount  int                        `json:"overdueCount"`
	DueTodayCount int                        `json:"dueTodayCount"`
	TotalLearned  int                        `json:"totalLearned"`
}

type ReviewSRSCardRequest struct {
	CardID  string `json:"cardId"`
	Quality int    `json:"quality"` // 1 (Forgot), 3 (Hard), 4 (Good), 5 (Easy)
}

type ReviewSRSCardResponse struct {
	CardID         string  `json:"cardId"`
	IntervalDays   int     `json:"intervalDays"`
	Repetitions    int     `json:"repetitions"`
	EasinessFactor float64 `json:"easinessFactor"`
	DueDate        string  `json:"dueDate"`
	StreakDays     int     `json:"streakDays"`
	TotalReviewed  int     `json:"totalReviewed"`
}

type ModalityScore struct {
	Score          int    `json:"score"`
	CEFR           string `json:"cefr"`
	QuestionsCount int    `json:"questionsCount"`
	Status         string `json:"status"` // "VERIFIED", "NO_DATA"
}

type IntegratedSubscores struct {
	Literacy      int `json:"literacy"`
	Comprehension int `json:"comprehension"`
	Production    int `json:"production"`
	Conversation  int `json:"conversation"`
}

type SkillAttemptHistory struct {
	SessionID  string              `json:"sessionId"`
	Date       string              `json:"date"`
	Overall    int                 `json:"overall"`
	Modalities map[string]int      `json:"modalities"` // reading, listening, writing, speaking
	Subscores  IntegratedSubscores `json:"subscores"`
}

type SkillAnalyticsResponse struct {
	HasData         bool                     `json:"hasData"`
	LatestOverall   int                      `json:"latestOverall"`
	BestOverall     int                      `json:"bestOverall"`
	Modalities      map[string]ModalityScore `json:"modalities"` // "reading", "listening", "writing", "speaking"
	Subscores       IntegratedSubscores      `json:"subscores"`
	WeakestSkill    string                   `json:"weakestSkill"`
	Recommendations []string                 `json:"recommendations"`
	History         []SkillAttemptHistory    `json:"history"`
}

type ShortlistItem struct {
	UserID               string    `json:"userId"`
	InstitutionID        string    `json:"institutionId"`
	InstitutionName      string    `json:"institutionName"`
	Country              string    `json:"country"`
	MinScore             int       `json:"minScore"`
	RequirementSource    string    `json:"requirementSource,omitempty"`
	RequirementCheckedAt string    `json:"requirementCheckedAt,omitempty"`
	Notes                string    `json:"notes,omitempty"`
	Tier                 string    `json:"tier,omitempty"` // reach | target | safety | unverified | needs_baseline
	CreatedAt            time.Time `json:"createdAt"`
}

type SaveShortlistRequest struct {
	InstitutionID        string `json:"institutionId"`
	InstitutionName      string `json:"institutionName"`
	Country              string `json:"country"`
	MinScore             int    `json:"minScore"`
	RequirementSource    string `json:"requirementSource"`
	RequirementCheckedAt string `json:"requirementCheckedAt"`
	Notes                string `json:"notes"`
}

type ShortlistResponse struct {
	Items          []ShortlistItem `json:"items"`
	EstimatedRange *ScoreRange     `json:"estimatedRange,omitempty"`
}
