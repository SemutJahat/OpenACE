package agbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"openace/internal/tools/image"
)

const (
	// DefaultImageModel answers an image request that names no model.
	DefaultImageModel = "gemini-4-neon"

	flashImageModel = "gemini-3.1-flash-image"
	maxImageEvent   = 32 << 20
	maxImages       = 4

	imageInstruction = "You are an image generator. Create one high-quality image that matches the user's description."
)

var imageHarmCategories = []string{
	"HARM_CATEGORY_HARASSMENT",
	"HARM_CATEGORY_HATE_SPEECH",
	"HARM_CATEGORY_SEXUALLY_EXPLICIT",
	"HARM_CATEGORY_DANGEROUS_CONTENT",
	"HARM_CATEGORY_CIVIC_INTEGRITY",
}

type imagesRequest struct {
	Prompt      string `json:"prompt"`
	Model       string `json:"model"`
	Size        string `json:"size"`
	AspectRatio string `json:"aspect_ratio"`
	N           *int   `json:"n"`
}

type generatedImage struct {
	B64  string `json:"b64_json"`
	Mime string `json:"mime_type"`
}

// handleImages serves POST /v1/images/generations: one Cloud Code image
// request, failing over between accounts, answered once with every image
// (nothing is streamed to the client).
func (b *Bridge) handleImages(w http.ResponseWriter, r *http.Request) {
	bad := func(msg string) {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "invalid_request_error", msg, 0)
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody+1))
	if err != nil || len(raw) > maxRequestBody {
		bad("The request body is unreadable or too large.")
		return
	}
	var req imagesRequest
	if json.Unmarshal(raw, &req) != nil {
		bad("The request body is not valid JSON.")
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		bad("prompt is required")
		return
	}
	n := 1
	if req.N != nil {
		n = *req.N
	}
	if n < 1 || n > maxImages {
		bad(fmt.Sprintf("n must be between 1 and %d", maxImages))
		return
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = DefaultImageModel
	}
	// Models() hides image-only models, so they pass by name.
	if !b.mayOffer(model) && !imageOnly(model) && model != DefaultImageModel {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "model_not_found", "No Google account can use "+model+".", 0)
		return
	}
	if b.ctx.Err() != nil {
		writeError(w, http.StatusServiceUnavailable, "server_error", "server_error", "The bridge is shutting down.", 0)
		return
	}
	ratio := strings.TrimSpace(req.AspectRatio)
	if ratio == "" && strings.TrimSpace(req.Size) != "" {
		ratio = image.AspectRatio(req.Size)
	}
	key := imageKey(model)
	var images []generatedImage
	rf := b.rotate(r.Context(), key, model, sleepCtx(r.Context()), func(l lease) (bool, error) {
		body := imageEnvelope(model, l.project, req.Prompt, ratio, n)
		got, err := b.fetchImages(r.Context(), l.token, body)
		if err != nil {
			return false, err
		}
		b.report(l, key, nil)
		images = got
		return true, nil
	})
	if rf != nil {
		writeError(w, rf.status, rf.typ, rf.code, rf.msg, rf.resetsAt)
		return
	}
	if r.Context().Err() != nil {
		return
	}
	if len(images) == 0 {
		msg := model + " returned no image. Try again or change the prompt."
		if model != flashImageModel {
			msg = model + " returned no image. Set the Antigravity bridge engine's model to " + flashImageModel + " and try again."
		}
		writeError(w, http.StatusBadGateway, "server_error", "no_image", msg, 0)
		return
	}
	out, _ := json.Marshal(map[string]any{"created": time.Now().Unix(), "model": model, "data": images})
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}

// sleepCtx waits d; it returns false when ctx ends first.
func sleepCtx(ctx context.Context) func(time.Duration) bool {
	return func(d time.Duration) bool {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
			return true
		case <-ctx.Done():
			return false
		}
	}
}

// imageEnvelope is the image request (notes §14): deliberately no tools,
// thinking, labels, session or identity text, or the backend answers as an
// agent instead of returning image bytes.
func imageEnvelope(model, project, prompt, ratio string, n int) []byte {
	gen := map[string]any{"responseModalities": []string{"IMAGE"}, "candidateCount": n}
	if ratio != "" {
		gen["imageConfig"] = map[string]any{"aspectRatio": ratio}
	}
	safety := make([]map[string]string, len(imageHarmCategories))
	for i, c := range imageHarmCategories {
		safety[i] = map[string]string{"category": c, "threshold": "BLOCK_ONLY_HIGH"}
	}
	env := map[string]any{
		"model":       wireModel(model),
		"requestType": "agent",
		"userAgent":   "antigravity",
		"requestId":   fmt.Sprintf("agent-%d-%s", time.Now().UnixMilli(), randHex(5)[:9]),
		"request": map[string]any{
			"contents":          []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": prompt}}}},
			"systemInstruction": map[string]any{"role": "user", "parts": []any{map[string]any{"text": imageInstruction}}},
			"generationConfig":  gen,
			"safetySettings":    safety,
		},
	}
	if project != "" {
		env["project"] = project
	}
	b, _ := json.Marshal(env)
	return b
}

// fetchImages posts one image request and collects every inline image of
// the stream. A stream with no event at all is errEmptyStream; one that
// ended in an error before any image gives that error. Zero images with
// events seen is not an error here: the caller answers no_image. A stream
// silent for longer than the text limits gives errStalled unless images
// already arrived.
func (b *Bridge) fetchImages(ctx context.Context, token string, body []byte) ([]generatedImage, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stalled atomic.Bool
	stall := time.AfterFunc(b.firstChunkLimit(), func() {
		stalled.Store(true)
		cancel()
	})
	defer stall.Stop()
	images, err := b.readImages(ctx, token, body, func() { stall.Reset(b.chunkIdleLimit()) })
	if stalled.Load() && len(images) == 0 {
		return nil, errStalled
	}
	return images, err
}

// readImages is fetchImages without the stall limit; onChunk runs for every
// chunk.
func (b *Bridge) readImages(ctx context.Context, token string, body []byte, onChunk func()) ([]generatedImage, error) {
	resp, err := b.cloud.stream(ctx, token, body, "text/event-stream")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var images []generatedImage
	seen := false
	var failure error
	err = readChunks(resp.Body, maxImageEvent, func(c chunk) error {
		onChunk()
		seen = true
		if c.Err != nil {
			failure = c.Err
			return errStopStream
		}
		for _, im := range c.Images {
			images = append(images, generatedImage{B64: im.Data, Mime: im.Mime})
		}
		return nil
	})
	if errors.Is(err, errStopStream) {
		err = failure
	}
	switch {
	case len(images) > 0:
		return images, nil // keep what arrived, even if the stream broke after it
	case err != nil:
		return nil, err
	case !seen:
		return nil, errEmptyStream
	}
	return nil, nil
}

var errStopStream = errors.New("agbridge: stop stream")
