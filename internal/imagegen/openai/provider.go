// Package openai implements ImageGenerationProvider against OpenAI's
// gpt-image-1 endpoints. Supports text-to-image (POST /v1/images/generations)
// and reference-image edit (POST /v1/images/edits) via ReferenceImageURL.
// Sync only — async is not supported by the OpenAI image API.
package openai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"

	"github.com/brycesharrits/fam-cal-insta/internal/imagegen"
)

const (
	generationsURL = "https://api.openai.com/v1/images/generations"
	editsURL       = "https://api.openai.com/v1/images/edits"
	model          = "gpt-image-1"
	defaultSize    = "1024x1024"
	defaultQuality = "medium"
	providerName   = "openai/gpt-image-1"
)

type Provider struct {
	apiKey     string
	httpClient *http.Client
}

func NewProvider(apiKey string) *Provider {
	return &Provider{
		apiKey:     apiKey,
		httpClient: &http.Client{Timeout: 5 * time.Minute},
	}
}

func (p *Provider) ProviderName() string { return providerName }

func (p *Provider) Generate(ctx context.Context, req imagegen.GenerationRequest) (*imagegen.GenerationResult, error) {
	var (
		imgBytes []byte
		mime     string
		err      error
	)
	if req.ReferenceImageURL != "" {
		imgBytes, mime, err = p.edit(ctx, req)
	} else {
		imgBytes, mime, err = p.textToImage(ctx, req)
	}
	if err != nil {
		return nil, err
	}
	return &imagegen.GenerationResult{
		Bytes:     imgBytes,
		MimeType:  mime,
		Provider:  providerName,
		ModelID:   model,
		CreatedAt: time.Now(),
	}, nil
}

// GenerateAsync / PollStatus — OpenAI's image API is synchronous, so async
// isn't meaningful. The playground uses Generate; the calendar worker uses
// a different provider (Flux/Replicate) that supports async natively.
func (p *Provider) GenerateAsync(ctx context.Context, req imagegen.GenerationRequest) (string, error) {
	return "", fmt.Errorf("openai provider does not support async generation")
}

func (p *Provider) PollStatus(ctx context.Context, predictionID string) (*imagegen.GenerationResult, bool, error) {
	return nil, false, fmt.Errorf("openai provider does not support async polling")
}

func (p *Provider) textToImage(ctx context.Context, req imagegen.GenerationRequest) ([]byte, string, error) {
	body, err := json.Marshal(map[string]any{
		"model":         model,
		"prompt":        req.Prompt,
		"n":             1,
		"size":          defaultSize,
		"quality":       defaultQuality,
		"output_format": "png",
	})
	if err != nil {
		return nil, "", fmt.Errorf("marshal: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, generationsURL, bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	return p.do(httpReq, "image/png")
}

// edit fetches the reference image bytes from the given URL and POSTs them
// along with the prompt to /v1/images/edits. input_fidelity=low means the
// photo informs mood/style rather than preserving exact structure — matches
// the product's Option A.
func (p *Provider) edit(ctx context.Context, req imagegen.GenerationRequest) ([]byte, string, error) {
	refBytes, refMime, err := p.downloadReference(ctx, req.ReferenceImageURL)
	if err != nil {
		return nil, "", fmt.Errorf("fetch reference: %w", err)
	}

	ext := extFromMime(refMime)
	if ext == "" {
		return nil, "", fmt.Errorf("unsupported reference image mime type %q (need image/jpeg, image/png, or image/webp)", refMime)
	}

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("model", model)
	_ = w.WriteField("prompt", req.Prompt)
	_ = w.WriteField("n", "1")
	_ = w.WriteField("size", defaultSize)
	_ = w.WriteField("quality", defaultQuality)
	_ = w.WriteField("input_fidelity", "low")
	_ = w.WriteField("output_format", "png")

	// CreateFormFile hardcodes application/octet-stream, which OpenAI rejects.
	// Build the part header manually with the real image MIME type.
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="image"; filename=%q`, "input"+ext))
	h.Set("Content-Type", refMime)
	part, err := w.CreatePart(h)
	if err != nil {
		return nil, "", fmt.Errorf("create form part: %w", err)
	}
	if _, err := part.Write(refBytes); err != nil {
		return nil, "", fmt.Errorf("write reference bytes: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, editsURL, &body)
	if err != nil {
		return nil, "", err
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpReq.Header.Set("Content-Type", w.FormDataContentType())

	return p.do(httpReq, "image/png")
}

func (p *Provider) downloadReference(ctx context.Context, url string) ([]byte, string, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("reference fetch %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	mime := resp.Header.Get("Content-Type")
	if mime == "" {
		mime = "image/jpeg"
	}
	return data, mime, nil
}

func (p *Provider) do(req *http.Request, outMime string) ([]byte, string, error) {
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("http: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("read body: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		var apiErr apiError
		_ = json.Unmarshal(raw, &apiErr)
		if apiErr.Error.Message != "" {
			return nil, "", fmt.Errorf("openai %d: %s (%s)", resp.StatusCode, apiErr.Error.Message, apiErr.Error.Code)
		}
		return nil, "", fmt.Errorf("openai %d: %s", resp.StatusCode, string(raw))
	}

	var out imageResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, "", fmt.Errorf("decode response: %w", err)
	}
	if len(out.Data) == 0 || out.Data[0].B64JSON == "" {
		return nil, "", fmt.Errorf("openai returned no image data")
	}
	img, err := base64.StdEncoding.DecodeString(out.Data[0].B64JSON)
	if err != nil {
		return nil, "", fmt.Errorf("decode base64: %w", err)
	}
	return img, outMime, nil
}

type imageResponse struct {
	Data []struct {
		B64JSON string `json:"b64_json"`
	} `json:"data"`
}

type apiError struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	} `json:"error"`
}

func extFromMime(m string) string {
	switch strings.ToLower(m) {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	default:
		return ""
	}
}
