package repository

import (
	"context"
	"time"

	"github.com/brycesharrits/fam-cal-insta/internal/domain"
)

type UserRepository interface {
	Create(ctx context.Context, user *domain.User) error
	FindByID(ctx context.Context, id string) (*domain.User, error)
	FindByProviderID(ctx context.Context, provider, providerUserID string) (*domain.User, error)
	UpdateTokenBalance(ctx context.Context, userID string, delta int) error
}

type ProjectRepository interface {
	Create(ctx context.Context, p *domain.CalendarProject) error
	FindByID(ctx context.Context, id string) (*domain.CalendarProject, error)
	FindByUserID(ctx context.Context, userID string) ([]*domain.CalendarProject, error)
	Update(ctx context.Context, p *domain.CalendarProject) error
	Delete(ctx context.Context, id string) error
	// BumpProgressStage raises progress_stage to at least minStage (never lowers).
	BumpProgressStage(ctx context.Context, projectID string, minStage int) error
}

type MonthRepository interface {
	Upsert(ctx context.Context, m *domain.CalendarMonth) error
	FindByProjectID(ctx context.Context, projectID string) ([]*domain.CalendarMonth, error)
	FindByID(ctx context.Context, id string) (*domain.CalendarMonth, error)
	// UpdateGeneratedImage writes the image URL, creation link, and status
	// in one write. Pass empty strings to clear either field.
	UpdateGeneratedImage(ctx context.Context, id, imageURL, creationID string, status domain.MonthStatus) error
	UpdatePromptAndRef(ctx context.Context, id, prompt, refImageURL string) error
	// SetCreation links (or unlinks) a Creation to a month slot. Used by the
	// library-driven swap endpoint (PATCH /months/:id).
	SetCreation(ctx context.Context, monthID, creationID string) error
	// IsUsingCreation returns true when any month references the given creation.
	IsUsingCreation(ctx context.Context, creationID string) (bool, error)
}

type GenerationJobRepository interface {
	Create(ctx context.Context, job *domain.GenerationJob) error
	FindByID(ctx context.Context, id string) (*domain.GenerationJob, error)
	FindByProviderJobID(ctx context.Context, provider, providerJobID string) (*domain.GenerationJob, error)
	FindByCalendarID(ctx context.Context, calendarID string) ([]*domain.GenerationJob, error)
	UpdateStatus(ctx context.Context, id string, status domain.JobStatus, resultURL, errMsg string) error
	UpdateProviderJobID(ctx context.Context, id, provider, providerJobID string) error
}

type TokenRepository interface {
	RecordTransaction(ctx context.Context, tx *domain.TokenTransaction) error
	GetBalance(ctx context.Context, userID string) (int, error)
	FindByUserID(ctx context.Context, userID string) ([]*domain.TokenTransaction, error)
	// DeductAtomic checks balance, deducts amount, and records transaction in one DB transaction.
	// Returns error if balance is insufficient.
	DeductAtomic(ctx context.Context, userID string, amount int, description string) error
}

type OrderRepository interface {
	Create(ctx context.Context, o *domain.Order) error
	FindByID(ctx context.Context, id string) (*domain.Order, error)
	FindByUserID(ctx context.Context, userID string) ([]*domain.Order, error)
	UpdateStatus(ctx context.Context, id, status, partnerOrderID, trackingURL string) error
}

// CreationRepository backs the cross-medium Creations library. Every image
// generation (playground, calendar batch draft, per-month regen) persists here.
type CreationRepository interface {
	Create(ctx context.Context, c *domain.Creation) error
	FindByID(ctx context.Context, id string) (*domain.Creation, error)
	// ListByUser returns creations ordered by created_at DESC. cursor is
	// exclusive — pass the created_at of the last item in the previous page
	// (nil for the first page). theme/provider are optional filters.
	ListByUser(ctx context.Context, userID string, limit int, cursor *time.Time, theme, provider string) ([]*domain.Creation, error)
	Delete(ctx context.Context, id string) error
}
