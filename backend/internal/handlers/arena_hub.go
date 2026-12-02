package handlers

import (
	"context"
	"det-academy-backend/internal/config"
	"det-academy-backend/internal/repository"
	"encoding/json"
	"math"
	"math/rand"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: allowedWebSocketOrigin,
}

const (
	arenaReadLimit  = 16 << 10
	arenaPongWait   = 70 * time.Second
	arenaPingPeriod = 30 * time.Second
	arenaWriteWait  = 10 * time.Second
)

var (
	wsOriginsMu   sync.RWMutex
	wsOriginSet   map[string]bool
	wsOriginsInit bool
	wsIsProdMode  bool
)

// ConfigureWebSocketOrigins configures exact normalized origins accepted during WebSocket upgrades.
func ConfigureWebSocketOrigins(origins []string, isProduction bool) {
	allowed := make(map[string]bool, len(origins))
	for _, raw := range origins {
		if norm, ok := config.NormalizeOrigin(raw); ok {
			allowed[norm] = true
		}
	}
	wsOriginsMu.Lock()
	wsOriginSet = allowed
	wsOriginsInit = true
	wsIsProdMode = isProduction
	wsOriginsMu.Unlock()
}

func allowedWebSocketOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // CLI/health probes do not send Origin.
	}
	norm, ok := config.NormalizeOrigin(origin)
	if !ok {
		return false
	}

	wsOriginsMu.RLock()
	initialized := wsOriginsInit
	configured := wsOriginSet
	isProd := wsIsProdMode
	wsOriginsMu.RUnlock()

	if !initialized {
		isProd = config.IsProductionEnv()
		parsedOrigins := config.ParseAllowedOrigins(os.Getenv("ALLOWED_ORIGIN"), isProd)
		configured = make(map[string]bool, len(parsedOrigins))
		for _, allowed := range parsedOrigins {
			configured[allowed] = true
		}
	}
	_ = isProd
	return configured[norm]
}

type ArenaMessage struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type JoinQueuePayload struct {
	PlayerName string `json:"playerName"`
	PlayerELO  int    `json:"playerElo"`
}

type ProgressPayload struct {
	ProgressPct int     `json:"progressPct"`
	CurrentWPM  int     `json:"currentWpm"`
	Accuracy    float64 `json:"accuracy"`
}

type FinishPayload struct {
	Answers      []string `json:"answers,omitempty"`
	TimeTakenSec float64  `json:"timeTakenSec"`
	Accuracy     float64  `json:"accuracy"`
	WordsCorrect int      `json:"wordsCorrect"`
}

type DuelChallengePublic struct {
	Title        string `json:"title"`
	Passage      string `json:"passage"`
	BlanksCount  int    `json:"blanksCount"`
	BlankLengths []int  `json:"blankLengths"`
	DurationSec  int    `json:"durationSec"`
}

type DuelChallenge struct {
	Title       string   `json:"title"`
	Passage     string   `json:"passage"`
	Blanks      []string `json:"blanks"`
	DurationSec int      `json:"durationSec"`
}

func (c DuelChallenge) Public() DuelChallengePublic {
	lengths := make([]int, len(c.Blanks))
	for i, blank := range c.Blanks {
		lengths[i] = len([]rune(blank))
	}
	return DuelChallengePublic{
		Title:        c.Title,
		Passage:      c.Passage,
		BlanksCount:  len(c.Blanks),
		BlankLengths: lengths,
		DurationSec:  c.DurationSec,
	}
}

var ArenaChallenges = []DuelChallenge{
	{
		Title:       "Academic Research & Marine Ecosystems (C-Test)",
		Passage:     "Marine biolog___ have discov___ that coral re___ are adapt___ to ris___ ocean temperat___ faster than previou___ estimated by laborat___ models.",
		Blanks:      []string{"ists", "ered", "efs", "ing", "ing", "ures", "sly", "ory"},
		DurationSec: 60,
	},
	{
		Title:       "Artificial Intelligence in Healthcare (C-Test)",
		Passage:     "Modern algori___ are capab___ of analyz___ complex biomedi___ data to predic___ patient diagnos___ with unprecede___ accuracy.",
		Blanks:      []string{"thms", "le", "ing", "cal", "t", "es", "nted"},
		DurationSec: 60,
	},
	{
		Title:       "Urban Transportation Architecture (C-Test)",
		Passage:     "Metropoli___ planners are prioriti___ sustainable elect___ transit netwo___ to mitig___ atmospheric emissi___ in peripheral distri___.",
		Blanks:      []string{"tan", "zing", "ric", "rks", "ate", "ons", "cts"},
		DurationSec: 60,
	},
}

type ArenaClient struct {
	ID         string
	Name       string
	ELO        int
	Conn       *websocket.Conn
	Room       *ArenaRoom
	Send       chan []byte
	Done       chan struct{}
	closeOnce  sync.Once
	mu         sync.RWMutex
	IsFinished bool
	Result     *FinishPayload
}

func (c *ArenaClient) getRoom() *ArenaRoom {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Room
}

func (c *ArenaClient) setRoom(room *ArenaRoom) {
	c.mu.Lock()
	c.Room = room
	c.IsFinished = false
	c.Result = nil
	c.mu.Unlock()
}

func (c *ArenaClient) getELO() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ELO
}

func (c *ArenaClient) setELO(elo int) {
	c.mu.Lock()
	c.ELO = elo
	c.mu.Unlock()
}

func (c *ArenaClient) close() {
	if c == nil {
		return
	}
	c.closeOnce.Do(func() {
		if c.Done != nil {
			close(c.Done)
		}
	})
}

// send never blocks the hub and never panics after a disconnect.
func (c *ArenaClient) send(message []byte) bool {
	if c == nil || c.Send == nil {
		return false
	}
	if c.Done != nil {
		select {
		case <-c.Done:
			return false
		default:
		}
	}
	select {
	case c.Send <- message:
		return true
	case <-c.Done:
		return false
	default:
		return false
	}
}

type ArenaRoom struct {
	ID        string
	Player1   *ArenaClient
	Player2   *ArenaClient
	IsBot     bool
	Challenge DuelChallenge
	StartedAt time.Time
	mu        sync.Mutex
	Closed    bool
	stopCh    chan struct{}
	stopOnce  sync.Once
}

func (r *ArenaRoom) signalStop() {
	r.stopOnce.Do(func() {
		if r.stopCh != nil {
			close(r.stopCh)
		}
	})
}

type ArenaHub struct {
	clients    map[*ArenaClient]bool
	waiting    []*ArenaClient
	rooms      map[string]*ArenaRoom
	register   chan *ArenaClient
	unregister chan *ArenaClient
	done       chan struct{}
	mu         sync.Mutex
}

func NewArenaHub() *ArenaHub {
	return &ArenaHub{
		clients:    make(map[*ArenaClient]bool),
		waiting:    make([]*ArenaClient, 0),
		rooms:      make(map[string]*ArenaRoom),
		register:   make(chan *ArenaClient),
		unregister: make(chan *ArenaClient),
		done:       make(chan struct{}),
	}
}

func (h *ArenaHub) Run() {
	h.RunWithContext(context.Background())
}

func (h *ArenaHub) RunWithContext(ctx context.Context) {
	defer close(h.done)
	// Background queue checker for bot matchmaker if no human opponent joins
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.checkWaitingBots()
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			h.mu.Lock()
			for _, room := range h.rooms {
				room.signalStop()
			}
			for client := range h.clients {
				client.close()
			}
			h.clients = make(map[*ArenaClient]bool)
			h.waiting = nil
			h.rooms = make(map[string]*ArenaRoom)
			h.mu.Unlock()
			return

		case client := <-h.register:
			h.mu.Lock()
			h.clients[client] = true
			if client.getRoom() == nil {
				alreadyWaiting := false
				for _, c := range h.waiting {
					if c == client {
						alreadyWaiting = true
						break
					}
				}
				if !alreadyWaiting {
					h.waiting = append(h.waiting, client)
				}
			}
			h.mu.Unlock()
			h.tryMatch()

		case client := <-h.unregister:
			h.mu.Lock()
			delete(h.clients, client)
			// Remove from waiting queue
			for i, c := range h.waiting {
				if c == client {
					h.waiting = append(h.waiting[:i], h.waiting[i+1:]...)
					break
				}
			}
			room := client.getRoom()
			if room != nil {
				delete(h.rooms, room.ID)
			}
			h.mu.Unlock()
			if room != nil {
				h.closeRoomOnDisconnect(room, client)
			}
			client.close()
		}
	}
}

func (h *ArenaHub) tryMatch() {
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.waiting) >= 2 {
		p1 := h.waiting[0]
		p2 := h.waiting[1]
		h.waiting = h.waiting[2:]

		h.createMatch(p1, p2, false)
	}
}

func (h *ArenaHub) checkWaitingBots() {
	h.mu.Lock()
	defer h.mu.Unlock()

	if len(h.waiting) == 1 {
		p1 := h.waiting[0]
		h.waiting = h.waiting[1:]

		// Create simulated competitive rival
		botNames := []string{"Alex (Oxford)", "Sophie (Toronto)", "Marcus (Stanford)", "Elena (Melbourne)", "Liam (MIT)"}
		botName := botNames[rand.Intn(len(botNames))]
		botElo := p1.getELO() + rand.Intn(60) - 30
		if botElo < 1000 {
			botElo = 1050
		}

		bot := &ArenaClient{
			ID:   "bot-" + uuid.New().String()[:8],
			Name: botName,
			ELO:  botElo,
			Send: make(chan []byte, 10),
			Done: make(chan struct{}),
		}

		h.createMatch(p1, bot, true)
	}
}

func (h *ArenaHub) createMatch(p1, p2 *ArenaClient, isBot bool) {
	roomID := "room-" + uuid.New().String()[:8]
	challenge := ArenaChallenges[rand.Intn(len(ArenaChallenges))]
	publicChallenge := challenge.Public()

	room := &ArenaRoom{
		ID:        roomID,
		Player1:   p1,
		Player2:   p2,
		IsBot:     isBot,
		Challenge: challenge,
		StartedAt: time.Now(),
		stopCh:    make(chan struct{}),
	}

	p1.setRoom(room)
	p2.setRoom(room)
	h.rooms[roomID] = room

	// Send match_found to player 1 (answers stripped from wire payload)
	p1MatchMsg, _ := json.Marshal(map[string]interface{}{
		"type": "match_found",
		"payload": map[string]interface{}{
			"roomId":       roomID,
			"opponentName": p2.Name,
			"opponentElo":  p2.getELO(),
			"isBot":        isBot,
			"challenge":    publicChallenge,
		},
	})
	p1.send(p1MatchMsg)

	if !isBot && p2.Conn != nil {
		p2MatchMsg, _ := json.Marshal(map[string]interface{}{
			"type": "match_found",
			"payload": map[string]interface{}{
				"roomId":       roomID,
				"opponentName": p1.Name,
				"opponentElo":  p1.getELO(),
				"isBot":        false,
				"challenge":    publicChallenge,
			},
		})
		p2.send(p2MatchMsg)
	}

	// If playing with a bot, simulate realistic typing progression
	if isBot {
		go h.runBotSimulator(room, p1, p2)
	}
}

func (h *ArenaHub) closeRoomOnDisconnect(room *ArenaRoom, disconnected *ArenaClient) {
	room.mu.Lock()
	if room.Closed {
		room.mu.Unlock()
		return
	}
	room.Closed = true
	room.signalStop()
	opp := room.Player1
	if opp == disconnected {
		opp = room.Player2
	}
	isBot := room.IsBot
	disconnectedElo := disconnected.getELO()
	room.mu.Unlock()

	disconnected.setRoom(nil)
	if opp != nil {
		opp.setRoom(nil)
		if !isBot && opp.Conn != nil {
			res, _ := json.Marshal(map[string]interface{}{
				"type": "match_result",
				"payload": map[string]interface{}{
					"won":         true,
					"ranked":      false,
					"yourElo":     opp.getELO(),
					"deltaElo":    0,
					"opponentElo": disconnectedElo,
					"yourTime":    time.Since(room.StartedAt).Seconds(),
					"oppTime":     0.0,
					"forfeit":     true,
				},
			})
			opp.send(res)
		}
	}
}

func (h *ArenaHub) runBotSimulator(room *ArenaRoom, human, bot *ArenaClient) {
	totalSteps := 12
	baseWpm := 45 + rand.Intn(15)

	for step := 1; step <= totalSteps; step++ {
		timer := time.NewTimer(time.Duration(3500+rand.Intn(1800)) * time.Millisecond)
		select {
		case <-timer.C:
		case <-room.stopCh:
			timer.Stop()
			return
		case <-human.Done:
			timer.Stop()
			return
		}

		room.mu.Lock()
		closed := room.Closed
		room.mu.Unlock()
		if closed {
			return
		}

		progressPct := int(float64(step) / float64(totalSteps) * 100)
		jitterWpm := baseWpm + rand.Intn(8) - 4

		msg, _ := json.Marshal(map[string]interface{}{
			"type": "opponent_progress",
			"payload": map[string]interface{}{
				"progressPct": progressPct,
				"currentWpm":  jitterWpm,
				"accuracy":    0.85 + (float64(rand.Intn(15)) / 100.0),
			},
		})

		human.send(msg)
	}

	room.mu.Lock()
	if room.Closed {
		room.mu.Unlock()
		return
	}
	botResult := &FinishPayload{
		TimeTakenSec: 48.0 + float64(rand.Intn(8)),
		Accuracy:     0.90,
		WordsCorrect: len(room.Challenge.Blanks),
	}
	bot.mu.Lock()
	bot.Result = botResult
	bot.IsFinished = true
	bot.mu.Unlock()
	room.mu.Unlock()

	h.evaluateMatch(room)
}

func (h *ArenaHub) evaluateMatch(room *ArenaRoom) {
	room.mu.Lock()

	p1 := room.Player1
	p2 := room.Player2
	p1.mu.RLock()
	p1Res := p1.Result
	p1.mu.RUnlock()
	p2.mu.RLock()
	p2Res := p2.Result
	p2.mu.RUnlock()

	if room.Closed || p1Res == nil || p2Res == nil {
		room.mu.Unlock()
		return
	}
	room.Closed = true
	room.signalStop()
	room.mu.Unlock()

	h.mu.Lock()
	delete(h.rooms, room.ID)
	h.mu.Unlock()

	p1.setRoom(nil)
	p2.setRoom(nil)

	// Calculate winner: based on accuracy & time
	p1Score := p1Res.Accuracy*100.0 - p1Res.TimeTakenSec*0.5
	p2Score := p2Res.Accuracy*100.0 - p2Res.TimeTakenSec*0.5

	p1Won := p1Score >= p2Score

	p1Elo := p1.getELO()
	p2Elo := p2.getELO()

	// ELO calculation: standard logistic curve
	expectedP1 := 1.0 / (1.0 + math.Pow(10, float64(p2Elo-p1Elo)/400.0))
	kFactor := 32.0

	var actualScoreP1 float64
	if p1Won {
		actualScoreP1 = 1.0
	} else {
		actualScoreP1 = 0.0
	}

	deltaEloP1 := int(math.Round(kFactor * (actualScoreP1 - expectedP1)))
	if deltaEloP1 == 0 && p1Won {
		deltaEloP1 = 8
	} else if deltaEloP1 == 0 && !p1Won {
		deltaEloP1 = -8
	}

	p1NewElo := p1Elo + deltaEloP1
	p2NewElo := p2Elo - deltaEloP1

	// A duel against the matchmaking bot is a practice round: it never changes
	// the rating and it is reported as unranked.
	ranked := !room.IsBot
	if !ranked {
		deltaEloP1 = 0
		p1NewElo = p1Elo
		p2NewElo = p2Elo
	}

	// Send result to P1
	res1, _ := json.Marshal(map[string]interface{}{
		"type": "match_result",
		"payload": map[string]interface{}{
			"won":         p1Won,
			"ranked":      ranked,
			"yourElo":     p1NewElo,
			"deltaElo":    deltaEloP1,
			"opponentElo": p2NewElo,
			"yourTime":    p1Res.TimeTakenSec,
			"oppTime":     p2Res.TimeTakenSec,
		},
	})
	p1.send(res1)

	// Send result to P2 if not bot
	if !room.IsBot && p2.Conn != nil {
		res2, _ := json.Marshal(map[string]interface{}{
			"type": "match_result",
			"payload": map[string]interface{}{
				"won":         !p1Won,
				"ranked":      ranked,
				"yourElo":     p2NewElo,
				"deltaElo":    -deltaEloP1,
				"opponentElo": p1NewElo,
				"yourTime":    p2Res.TimeTakenSec,
				"oppTime":     p1Res.TimeTakenSec,
			},
		})
		p2.send(res2)
	}
}

type LeaderboardEntry struct {
	Rank    int    `json:"rank"`
	UserID  string `json:"userId"`
	Name    string `json:"name"`
	Elo     int    `json:"elo"`
	League  string `json:"league"`
	WinRate string `json:"winRate"`
	Avatar  string `json:"avatar,omitempty"`
	// RatingSource explains where the rating comes from. Arena matches are not
	// persisted yet, so the rating is derived from the best completed mock test
	// and the board never invents win rates or opponents.
	RatingSource string `json:"ratingSource"`
	// BestScore is the best completed mock score behind the rating.
	BestScore int `json:"bestScore"`
}

type ArenaHandler struct {
	hub            *ArenaHub
	userRepo       repository.UserRepository
	sessionRepo    repository.TestSessionRepository
	lbMu           sync.RWMutex
	lbCache        []LeaderboardEntry
	lbCacheExpires time.Time
}

func NewArenaHandler(hub *ArenaHub, userRepo repository.UserRepository, sessionRepo repository.TestSessionRepository) *ArenaHandler {
	return &ArenaHandler{
		hub:         hub,
		userRepo:    userRepo,
		sessionRepo: sessionRepo,
	}
}

func (h *ArenaHandler) GetLeaderboard(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	h.lbMu.RLock()
	if h.lbCache != nil && now.Before(h.lbCacheExpires) {
		cached := h.lbCache
		h.lbMu.RUnlock()
		RespondJSON(w, http.StatusOK, map[string]interface{}{
			"leaderboard": cached,
			"total":       len(cached),
		})
		return
	}
	h.lbMu.RUnlock()

	entries := []LeaderboardEntry{}

	buildEntry := func(userID, name, avatarURL string, bestScore int) LeaderboardEntry {
		// Rating is derived from the best completed mock test. It is
		// not a match rating: duels are not persisted yet, so no win
		// rate is reported for anyone.
		elo := 1200 + (bestScore-95)*16
		if elo < 1000 {
			elo = 1000
		}

		league := "Silver"
		if elo >= 2050 {
			league = "Grandmaster"
		} else if elo >= 1900 {
			league = "Master"
		} else if elo >= 1750 {
			league = "Diamond"
		} else if elo >= 1600 {
			league = "Platinum"
		} else if elo >= 1400 {
			league = "Gold"
		}

		return LeaderboardEntry{
			UserID:       userID,
			Name:         name,
			Elo:          elo,
			League:       league,
			WinRate:      "",
			Avatar:       avatarURL,
			RatingSource: "practice",
			BestScore:    bestScore,
		}
	}

	var queryErr error
	if fastRepo, ok := h.sessionRepo.(repository.LeaderboardQueryRepository); ok {
		rows, err := fastRepo.TopMockLeaderboard(r.Context(), 50)
		if err != nil {
			queryErr = err
		} else {
			for _, row := range rows {
				entries = append(entries, buildEntry(row.UserID, row.Name, row.AvatarURL, row.BestScore))
			}
		}
	} else if h.userRepo != nil {
		users, _, err := h.userRepo.ListAll(r.Context(), 1, 50, "", "")
		if err != nil {
			queryErr = err
		} else {
			for _, u := range users {
				bestScore := 0
				if h.sessionRepo != nil {
					sessions, _ := h.sessionRepo.GetUserSessions(r.Context(), u.ID)
					for _, s := range sessions {
						if s.Status == "COMPLETED" && s.OverallScore != nil && *s.OverallScore > bestScore {
							bestScore = *s.OverallScore
						}
					}
				}
				entries = append(entries, buildEntry(u.ID, u.Name, u.AvatarURL, bestScore))
			}
		}
	}

	if queryErr != nil {
		// Never overwrite the cache with an empty slice on transient DB failure.
		h.lbMu.RLock()
		stale := h.lbCache
		h.lbMu.RUnlock()
		if len(stale) > 0 {
			RespondJSON(w, http.StatusOK, map[string]interface{}{
				"leaderboard": stale,
				"total":       len(stale),
			})
			return
		}
		RespondError(w, http.StatusInternalServerError, "failed to load leaderboard")
		return
	}

	// Sort by Elo descending
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Elo > entries[j].Elo
	})

	for i := range entries {
		entries[i].Rank = i + 1
	}

	h.lbMu.Lock()
	h.lbCache = entries
	h.lbCacheExpires = time.Now().Add(30 * time.Second)
	h.lbMu.Unlock()

	RespondJSON(w, http.StatusOK, map[string]interface{}{
		"leaderboard": entries,
		"total":       len(entries),
	})
}

func (h *ArenaHandler) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == "" {
		RespondError(w, http.StatusUnauthorized, "authorization required")
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(arenaReadLimit)
	_ = conn.SetReadDeadline(time.Now().Add(arenaPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(arenaPongWait))
	})

	client := &ArenaClient{
		ID:   userID,
		Name: "Candidate",
		ELO:  1200,
		Conn: conn,
		Send: make(chan []byte, 256),
		Done: make(chan struct{}),
	}
	if h.userRepo != nil {
		dbCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		user, userErr := h.userRepo.GetByID(dbCtx, userID)
		cancel()
		if userErr == nil && user != nil {
			client.Name = user.Name
		}
	}

	// Writer pump: a bounded write deadline plus a ping keeps half-open
	// connections from pinning a goroutine and a file descriptor forever.
	go func() {
		ticker := time.NewTicker(arenaPingPeriod)
		defer func() {
			ticker.Stop()
			_ = conn.Close()
		}()
		for {
			select {
			case message := <-client.Send:
				_ = conn.SetWriteDeadline(time.Now().Add(arenaWriteWait))
				if err := conn.WriteMessage(websocket.TextMessage, message); err != nil {
					return
				}
			case <-ticker.C:
				_ = conn.SetWriteDeadline(time.Now().Add(arenaWriteWait))
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					return
				}
			case <-client.Done:
				return
			case <-h.hub.done:
				return
			}
		}
	}()

	// Reader pump
	defer func() {
		select {
		case h.hub.unregister <- client:
		case <-h.hub.done:
			client.close()
		}
		_ = conn.Close()
	}()

	var lastJoinQueueAt time.Time
	for {
		_, message, err := conn.ReadMessage()
		if err != nil {
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(arenaPongWait))

		var msg ArenaMessage
		if err := json.Unmarshal(message, &msg); err != nil {
			continue
		}

		switch msg.Type {
		case "join_queue":
			if client.getRoom() != nil || time.Since(lastJoinQueueAt) < 2*time.Second {
				continue
			}
			lastJoinQueueAt = time.Now()
			var p JoinQueuePayload
			_ = json.Unmarshal(msg.Payload, &p)
			// Derive ELO from server-owned mock sessions when available instead of trusting arbitrary client values.
			derivedELO := 0
			if h.sessionRepo != nil {
				dbCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
				sessions, sErr := h.sessionRepo.GetUserSessions(dbCtx, userID)
				cancel()
				if sErr == nil {
					bestScore := 0
					for _, s := range sessions {
						if s.Status == "COMPLETED" && s.OverallScore != nil && *s.OverallScore > bestScore {
							bestScore = *s.OverallScore
						}
					}
					if bestScore > 0 {
						derivedELO = 1200 + (bestScore-95)*16
						if derivedELO < 1000 {
							derivedELO = 1000
						} else if derivedELO > 2400 {
							derivedELO = 2400
						}
					}
				}
			}
			if derivedELO > 0 {
				client.setELO(derivedELO)
			} else if p.PlayerELO >= 1000 && p.PlayerELO <= 2200 {
				client.setELO(p.PlayerELO)
			}
			if client.getRoom() == nil {
				select {
				case h.hub.register <- client:
				case <-h.hub.done:
					return
				}
			}

		case "player_progress":
			room := client.getRoom()
			if room != nil {
				var p ProgressPayload
				if err := json.Unmarshal(msg.Payload, &p); err != nil {
					continue
				}
				if p.ProgressPct < 0 {
					p.ProgressPct = 0
				} else if p.ProgressPct > 100 {
					p.ProgressPct = 100
				}
				if p.CurrentWPM < 0 {
					p.CurrentWPM = 0
				} else if p.CurrentWPM > 300 {
					p.CurrentWPM = 300
				}
				if math.IsNaN(p.Accuracy) || math.IsInf(p.Accuracy, 0) || p.Accuracy < 0 {
					p.Accuracy = 0
				} else if p.Accuracy > 1 {
					p.Accuracy = 1
				}

				oppMsg, _ := json.Marshal(map[string]interface{}{
					"type":    "opponent_progress",
					"payload": p,
				})

				room.mu.Lock()
				opp := room.Player1
				if opp == client {
					opp = room.Player2
				}
				closed := room.Closed
				isBot := room.IsBot
				room.mu.Unlock()

				if !closed && opp != nil && !isBot {
					opp.send(oppMsg)
				}
			}

		case "player_finished":
			room := client.getRoom()
			if room != nil {
				var f FinishPayload
				_ = json.Unmarshal(msg.Payload, &f)

				room.mu.Lock()
				if !room.Closed {
					correct, accuracy := gradeArenaAnswers(room.Challenge.Blanks, f.Answers)
					elapsed := time.Since(room.StartedAt).Seconds()
					maxTime := float64(room.Challenge.DurationSec) + 5.0
					if elapsed < 0.5 {
						elapsed = 0.5
					} else if maxTime > 0 && elapsed > maxTime {
						elapsed = maxTime
					}

					client.mu.Lock()
					if !client.IsFinished {
						client.Result = &FinishPayload{
							TimeTakenSec: math.Round(elapsed*100) / 100,
							Accuracy:     accuracy,
							WordsCorrect: correct,
						}
						client.IsFinished = true
					}
					client.mu.Unlock()
				}
				room.mu.Unlock()

				h.hub.evaluateMatch(room)
			}
		}
	}
}

func gradeArenaAnswers(blanks, answers []string) (int, float64) {
	if len(blanks) == 0 {
		return 0, 0
	}
	correct := 0
	for i, expected := range blanks {
		if i < len(answers) && strings.EqualFold(strings.TrimSpace(answers[i]), strings.TrimSpace(expected)) {
			correct++
		}
	}
	return correct, float64(correct) / float64(len(blanks))
}
