package service

import (
	"context"
	"det-academy-backend/internal/models"
	"det-academy-backend/internal/repository"
	"errors"
	"fmt"
	"time"
)

type CertificateService struct {
	certRepo    repository.CertificateRepository
	sessionRepo repository.TestSessionRepository
	theoryRepo  repository.TheoryRepository
}

func NewCertificateService(
	certRepo repository.CertificateRepository,
	sessionRepo repository.TestSessionRepository,
	theoryRepo repository.TheoryRepository,
) *CertificateService {
	return &CertificateService{
		certRepo:    certRepo,
		sessionRepo: sessionRepo,
		theoryRepo:  theoryRepo,
	}
}

func (s *CertificateService) GetByID(ctx context.Context, id string) (*models.Certificate, error) {
	cert, err := s.certRepo.GetByID(ctx, id)
	if err != nil {
		return nil, errors.New("certificate not found")
	}
	cert.IsVerified = true
	return cert, nil
}

func (s *CertificateService) GetByUserID(ctx context.Context, userID string) ([]models.Certificate, error) {
	return s.certRepo.GetByUserID(ctx, userID)
}

func (s *CertificateService) IssueCertificate(ctx context.Context, sessionID, userID string) (*models.Certificate, error) {
	var cert *models.Certificate
	var opErr error
	lockErr := s.sessionRepo.WithSessionLock(ctx, sessionID, func(ctx context.Context) error {
		session, err := s.sessionRepo.GetByID(ctx, sessionID)
		if err != nil {
			opErr = errors.New("session not found")
			return opErr
		}

		if session.UserID != userID {
			opErr = errors.New("access denied: cannot issue certificate for another user's session")
			return opErr
		}

		if eligible, reason := CheckCertificateEligibility(ctx, s.sessionRepo, s.theoryRepo, session); !eligible {
			opErr = errors.New(reason)
			return opErr
		}

		// Check if already issued
		existing, err := s.certRepo.GetBySessionID(ctx, sessionID)
		if err == nil && existing != nil {
			cert = existing
			return nil
		}

		if session.ReadingScore == nil || session.ListeningScore == nil || session.WritingScore == nil || session.SpeakingScore == nil ||
			session.LiteracyScore == nil || session.ComprehensionScore == nil || session.ProductionScore == nil || session.ConversationScore == nil {
			opErr = errors.New("cannot issue certificate: session is missing one or more skill scores")
			return opErr
		}
		certID := newCertificateID()
		created := &models.Certificate{
			ID:                 certID,
			UserID:             session.UserID,
			TestSessionID:      session.ID,
			CandidateName:      session.CandidateName,
			OverallScore:       *session.OverallScore,
			ReadingScore:       *session.ReadingScore,
			ListeningScore:     *session.ListeningScore,
			WritingScore:       *session.WritingScore,
			SpeakingScore:      *session.SpeakingScore,
			LiteracyScore:      *session.LiteracyScore,
			ComprehensionScore: *session.ComprehensionScore,
			ProductionScore:    *session.ProductionScore,
			ConversationScore:  *session.ConversationScore,
			IssuedAt:           time.Now(),
			PDFURL:             fmt.Sprintf("/api/v1/certificates/%s/pdf", certID),
			IsVerified:         true,
		}

		if err := s.certRepo.Create(ctx, created); err != nil {
			if existing, getErr := s.certRepo.GetBySessionID(ctx, sessionID); getErr == nil && existing != nil {
				cert = existing
				return nil
			}
			opErr = err
			return opErr
		}

		cert = created
		return nil
	})
	if lockErr != nil && opErr == nil {
		return nil, lockErr
	}
	if opErr != nil {
		return nil, opErr
	}
	return cert, nil
}
