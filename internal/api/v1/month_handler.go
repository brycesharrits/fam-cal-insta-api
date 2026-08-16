package v1

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	apimiddleware "github.com/brycesharrits/fam-cal-insta/internal/api/middleware"
	"github.com/brycesharrits/fam-cal-insta/internal/repository"
)

// MonthHandler owns month-level operations that aren't tied to the
// generation lifecycle — currently just library-driven slot swaps.
type MonthHandler struct {
	monthRepo    repository.MonthRepository
	projectRepo  repository.ProjectRepository
	creationRepo repository.CreationRepository
}

func NewMonthHandler(
	monthRepo repository.MonthRepository,
	projectRepo repository.ProjectRepository,
	creationRepo repository.CreationRepository,
) *MonthHandler {
	return &MonthHandler{
		monthRepo:    monthRepo,
		projectRepo:  projectRepo,
		creationRepo: creationRepo,
	}
}

type patchMonthRequest struct {
	// CreationID is a pointer so `null` (unlink) is distinguishable from
	// "field omitted" (no change). Currently the only supported patch is
	// setting/clearing the creation link.
	CreationID *string `json:"creation_id"`
}

// PATCH /api/v1/months/:id
// Currently supports one operation: link/unlink a Creation from the library.
// The month's generated_image_url is denormalized from the creation for
// backwards compat until iOS phase 2 lands.
func (h *MonthHandler) Patch(w http.ResponseWriter, r *http.Request) {
	userID, ok := apimiddleware.GetUserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	monthID := chi.URLParam(r, "id")
	month, err := h.monthRepo.FindByID(r.Context(), monthID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load month")
		return
	}
	if month == nil {
		writeError(w, http.StatusNotFound, "month not found")
		return
	}

	// Ownership: verify the month's project belongs to the caller.
	project, err := h.projectRepo.FindByID(r.Context(), month.ProjectID)
	if err != nil || project == nil || project.UserID != userID {
		writeError(w, http.StatusNotFound, "month not found")
		return
	}

	var req patchMonthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.CreationID == nil {
		writeError(w, http.StatusBadRequest, "creation_id is required (use null to unlink)")
		return
	}

	// If linking (non-null), verify the caller owns the creation.
	newCreationID := *req.CreationID
	if newCreationID != "" {
		creation, err := h.creationRepo.FindByID(r.Context(), newCreationID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load creation")
			return
		}
		if creation == nil || creation.UserID != userID {
			writeError(w, http.StatusNotFound, "creation not found")
			return
		}
	}

	if err := h.monthRepo.SetCreation(r.Context(), monthID, newCreationID); err != nil {
		slog.Error("set creation on month failed", "user_id", userID, "month_id", monthID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update month")
		return
	}

	updated, err := h.monthRepo.FindByID(r.Context(), monthID)
	if err != nil || updated == nil {
		writeError(w, http.StatusInternalServerError, "failed to reload month")
		return
	}
	writeJSON(w, http.StatusOK, monthResponseFromDomain(updated))
}
