package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	apimiddleware "github.com/brycesharrits/fam-cal-insta/internal/api/middleware"
	"github.com/brycesharrits/fam-cal-insta/internal/domain"
	"github.com/brycesharrits/fam-cal-insta/internal/imagegen"
	"github.com/brycesharrits/fam-cal-insta/internal/repository"
	"github.com/brycesharrits/fam-cal-insta/internal/storage"
)

type CreationHandler struct {
	creationRepo repository.CreationRepository
	monthRepo    repository.MonthRepository
	tokenRepo    repository.TokenRepository
	provider     imagegen.ImageGenerationProvider
	storage      storage.ObjectStorage
	tokenCost    int
	httpClient   *http.Client
}

func NewCreationHandler(
	creationRepo repository.CreationRepository,
	monthRepo repository.MonthRepository,
	tokenRepo repository.TokenRepository,
	provider imagegen.ImageGenerationProvider,
	storage storage.ObjectStorage,
	tokenCost int,
) *CreationHandler {
	return &CreationHandler{
		creationRepo: creationRepo,
		monthRepo:    monthRepo,
		tokenRepo:    tokenRepo,
		provider:     provider,
		storage:      storage,
		tokenCost:    tokenCost,
		httpClient:   &http.Client{Timeout: 60 * time.Second},
	}
}

type createCreationRequest struct {
	Prompt            string          `json:"prompt"`
	Theme             string          `json:"theme,omitempty"`
	ReferenceImageURL string          `json:"reference_image_url,omitempty"`
	SourcePhotoRefs   json.RawMessage `json:"source_photo_refs,omitempty"`
	Metadata          json.RawMessage `json:"metadata,omitempty"`
}

type creationResponse struct {
	ID                string          `json:"id"`
	ImageURL          string          `json:"image_url"`
	ThumbnailURL      string          `json:"thumbnail_url,omitempty"`
	ReferenceImageURL string          `json:"reference_image_url,omitempty"`
	Prompt            string          `json:"prompt"`
	Provider          string          `json:"provider"`
	Theme             string          `json:"theme,omitempty"`
	SourcePhotoRefs   json.RawMessage `json:"source_photo_refs,omitempty"`
	Metadata          json.RawMessage `json:"metadata,omitempty"`
	CreatedAt         string          `json:"created_at"`
}

type creationListResponse struct {
	Creations  []creationResponse `json:"creations"`
	NextCursor string             `json:"next_cursor,omitempty"`
}

// POST /api/v1/creations
func (h *CreationHandler) Create(w http.ResponseWriter, r *http.Request) {
	userID, ok := apimiddleware.GetUserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req createCreationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeError(w, http.StatusBadRequest, "prompt is required")
		return
	}

	if err := h.tokenRepo.DeductAtomic(r.Context(), userID, h.tokenCost,
		"playground creation"); err != nil {
		writeError(w, http.StatusPaymentRequired, err.Error())
		return
	}

	// If the client passed an S3 key (from /uploads/presign), we need two URLs:
	// (1) a short-lived signed URL for the provider to fetch during generation,
	// (2) a stable public URL to persist on the creation row for display later.
	// If they passed a full URL, use it for both.
	refURL := req.ReferenceImageURL
	persistedRefURL := req.ReferenceImageURL
	if refURL != "" && !strings.HasPrefix(refURL, "http://") && !strings.HasPrefix(refURL, "https://") {
		signed, err := h.storage.GetPresignedDownloadURL(r.Context(), refURL, time.Hour)
		if err != nil {
			slog.Error("presign reference url failed", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to prepare reference image")
			return
		}
		persistedRefURL = h.storage.PublicURL(refURL)
		refURL = signed
	}

	result, err := h.provider.Generate(r.Context(), imagegen.GenerationRequest{
		Prompt:            req.Prompt,
		ReferenceImageURL: refURL,
	})
	if err != nil {
		slog.Error("provider generate failed", "user_id", userID, "error", err)
		writeError(w, http.StatusBadGateway, fmt.Sprintf("provider failed: %v", err))
		return
	}

	// Providers return either raw bytes (OpenAI) or a URL (Flux/Replicate).
	// In either case, the final canonical image lives in our S3.
	s3URL, err := h.persistResult(r.Context(), result, userID)
	if err != nil {
		slog.Error("persist image failed", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to store generated image")
		return
	}

	creation := &domain.Creation{
		UserID:            userID,
		ImageURL:          s3URL,
		ReferenceImageURL: persistedRefURL,
		Prompt:            req.Prompt,
		Provider:          result.Provider,
		Theme:             req.Theme,
		SourcePhotoRefs:   req.SourcePhotoRefs,
		Metadata:          req.Metadata,
	}
	if err := h.creationRepo.Create(r.Context(), creation); err != nil {
		slog.Error("persist creation failed", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save creation")
		return
	}

	writeJSON(w, http.StatusCreated, toCreationResponse(creation))
}

// GET /api/v1/creations
func (h *CreationHandler) List(w http.ResponseWriter, r *http.Request) {
	userID, ok := apimiddleware.GetUserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	q := r.URL.Query()
	limit := 50
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n <= 200 {
		limit = n
	}
	var cursor *time.Time
	if raw := q.Get("cursor"); raw != "" {
		t, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "cursor must be RFC3339 timestamp")
			return
		}
		cursor = &t
	}

	items, err := h.creationRepo.ListByUser(r.Context(), userID, limit, cursor,
		q.Get("theme"), q.Get("provider"))
	if err != nil {
		slog.Error("list creations failed", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to list creations")
		return
	}

	resp := creationListResponse{Creations: make([]creationResponse, 0, len(items))}
	for _, c := range items {
		resp.Creations = append(resp.Creations, toCreationResponse(c))
	}
	if len(items) == limit {
		resp.NextCursor = items[len(items)-1].CreatedAt.Format(time.RFC3339Nano)
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /api/v1/creations/:id
func (h *CreationHandler) Get(w http.ResponseWriter, r *http.Request) {
	userID, ok := apimiddleware.GetUserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := chi.URLParam(r, "id")
	c, err := h.creationRepo.FindByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load creation")
		return
	}
	if c == nil || c.UserID != userID {
		writeError(w, http.StatusNotFound, "creation not found")
		return
	}
	writeJSON(w, http.StatusOK, toCreationResponse(c))
}

// DELETE /api/v1/creations/:id
func (h *CreationHandler) Delete(w http.ResponseWriter, r *http.Request) {
	userID, ok := apimiddleware.GetUserID(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := chi.URLParam(r, "id")
	c, err := h.creationRepo.FindByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load creation")
		return
	}
	if c == nil || c.UserID != userID {
		writeError(w, http.StatusNotFound, "creation not found")
		return
	}

	inUse, err := h.monthRepo.IsUsingCreation(r.Context(), id)
	if err != nil {
		slog.Error("check creation in-use failed", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to check references")
		return
	}
	if inUse {
		writeError(w, http.StatusConflict, "creation is in use by a calendar month; unlink it first")
		return
	}

	if err := h.creationRepo.Delete(r.Context(), id); err != nil {
		slog.Error("delete creation failed", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete creation")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// persistResult writes the generated image to storage and returns the final URL.
// Providers that return raw Bytes (OpenAI) skip the extra HTTP fetch; providers
// that return an ImageURL (Flux/Replicate CDN, which expires) are downloaded first.
func (h *CreationHandler) persistResult(ctx context.Context, result *imagegen.GenerationResult, userID string) (string, error) {
	if len(result.Bytes) > 0 {
		contentType := result.MimeType
		if contentType == "" {
			contentType = "image/png"
		}
		ext := extFromContentType(contentType)
		key := fmt.Sprintf("creations/%s/%d%s", userID, time.Now().UnixNano(), ext)
		return h.storage.PutObject(ctx, key, bytes.NewReader(result.Bytes), contentType)
	}

	resp, err := h.httpClient.Get(result.ImageURL)
	if err != nil {
		return "", fmt.Errorf("downloading image: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reading image: %w", err)
	}

	key := fmt.Sprintf("creations/%s/%d.jpg", userID, time.Now().UnixNano())
	return h.storage.PutObject(ctx, key, bytes.NewReader(data), "image/jpeg")
}

func extFromContentType(ct string) string {
	switch strings.ToLower(ct) {
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	default:
		return ".jpg"
	}
}

func toCreationResponse(c *domain.Creation) creationResponse {
	return creationResponse{
		ID:                c.ID,
		ImageURL:          c.ImageURL,
		ThumbnailURL:      c.ThumbnailURL,
		ReferenceImageURL: c.ReferenceImageURL,
		Prompt:            c.Prompt,
		Provider:          c.Provider,
		Theme:             c.Theme,
		SourcePhotoRefs:   c.SourcePhotoRefs,
		Metadata:          c.Metadata,
		CreatedAt:         c.CreatedAt.Format(time.RFC3339Nano),
	}
}
