package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/yujinping/cdx/internal/modelgw"
)

const defaultMaxBodyBytes int64 = 32 << 20

type Limits struct {
	MaxBodyBytes int64
}

type handler struct {
	gateway *modelgw.Gateway
	token   [sha256.Size]byte
	limits  Limits
}

func New(gateway *modelgw.Gateway, token string, limits Limits) http.Handler {
	if limits.MaxBodyBytes <= 0 {
		limits.MaxBodyBytes = defaultMaxBodyBytes
	}
	return &handler{gateway: gateway, token: sha256.Sum256([]byte(token)), limits: limits}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(r.Header.Get("Authorization")) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "invalid local gateway token")
		return
	}

	if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
		h.listModels(w, r.Context(), "")
		return
	}
	instance, action, ok := parseProviderPath(r.URL.EscapedPath())
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "unknown endpoint")
		return
	}
	if r.Method == http.MethodGet && action == "models" {
		h.listModels(w, r.Context(), instance)
		return
	}
	if r.Method != http.MethodPost || action != "responses" {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "endpoint does not support this method")
		return
	}
	h.responses(w, r, instance)
}

func (h *handler) authorized(value string) bool {
	const prefix = "Bearer "
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	provided := sha256.Sum256([]byte(strings.TrimPrefix(value, prefix)))
	return subtle.ConstantTimeCompare(provided[:], h.token[:]) == 1
}

func parseProviderPath(escaped string) (modelgw.InstanceID, string, bool) {
	const prefix = "/providers/"
	if !strings.HasPrefix(escaped, prefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(escaped, prefix)
	parts := strings.Split(rest, "/")
	if len(parts) != 3 || parts[1] != "v1" || (parts[2] != "responses" && parts[2] != "models") {
		return "", "", false
	}
	instance, err := url.PathUnescape(parts[0])
	if err != nil || instance == "" {
		return "", "", false
	}
	return modelgw.InstanceID(instance), parts[2], true
}

func (h *handler) listModels(w http.ResponseWriter, ctx context.Context, filter modelgw.InstanceID) {
	catalog := h.gateway.ListModels(ctx)
	if ctx.Err() != nil {
		writeError(w, http.StatusServiceUnavailable, "request_cancelled", "local model gateway request was cancelled")
		return
	}
	data := make([]map[string]any, 0, len(catalog.Models))
	for _, model := range catalog.Models {
		if filter != "" && model.Key.Instance != filter {
			continue
		}
		data = append(data, map[string]any{
			"id":             model.Key.Model,
			"object":         "model",
			"owned_by":       model.Key.Instance,
			"context_window": model.ContextWindow,
			"capabilities": map[string]any{
				"vision":         model.Capabilities.Vision.State,
				"function_tools": model.Capabilities.Tools.Function,
				"custom_tools":   model.Capabilities.Tools.Custom,
			},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
}

func (h *handler) responses(w http.ResponseWriter, r *http.Request, instance modelgw.InstanceID) {
	request, stream, err := decodeRequest(w, r, h.limits.MaxBodyBytes, instance)
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	turn, err := h.gateway.Run(r.Context(), request)
	if err != nil {
		writeGatewayError(w, err)
		return
	}
	defer turn.Close()

	codec := newResponsesCodec(newPublicID("resp"), string(request.Model.Model))
	if stream {
		serveSSE(w, r, turn, codec)
		return
	}
	serveNonStream(w, r, turn, codec)
}

func serveSSE(w http.ResponseWriter, r *http.Request, turn modelgw.TurnStream, codec *responsesCodec) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "stream_unavailable", "response writer cannot stream")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	for _, event := range codec.start() {
		if err := writeSSE(w, event); err != nil {
			return
		}
		flusher.Flush()
	}

	for {
		event, err := turn.Next(r.Context())
		if err != nil {
			failed := codec.failed()
			if writeSSE(w, failed) == nil {
				flusher.Flush()
			}
			return
		}
		encoded, completed, err := codec.apply(event)
		if err != nil {
			failed := codec.failed()
			if writeSSE(w, failed) == nil {
				flusher.Flush()
			}
			return
		}
		for _, item := range encoded {
			if err := writeSSE(w, item); err != nil {
				return
			}
			flusher.Flush()
		}
		if completed {
			return
		}
	}
}

func serveNonStream(w http.ResponseWriter, r *http.Request, turn modelgw.TurnStream, codec *responsesCodec) {
	for {
		event, err := turn.Next(r.Context())
		if err != nil {
			writeGatewayError(w, err)
			return
		}
		_, completed, err := codec.apply(event)
		if err != nil {
			writeGatewayError(w, err)
			return
		}
		if completed {
			writeJSON(w, http.StatusOK, codec.completedResponse())
			return
		}
	}
}

func writeSSE(w io.Writer, event sseResponseEvent) error {
	payload, err := json.Marshal(event.data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event.kind, payload)
	return err
}

func writeDecodeError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "request_too_large", "request body exceeds the local limit")
		return
	}
	writeError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
}

func writeGatewayError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, modelgw.ErrUnsupported):
		writeError(w, http.StatusBadRequest, "unsupported_capability", safeErrorMessage(err, "model does not support the request"))
	case errors.Is(err, modelgw.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, "invalid_request_error", safeErrorMessage(err, "invalid model request"))
	case errors.Is(err, modelgw.ErrInstanceNotFound), errors.Is(err, modelgw.ErrModelNotFound):
		writeError(w, http.StatusNotFound, "model_not_found", "selected model or provider is not available")
	case errors.Is(err, modelgw.ErrStreamTruncated):
		writeError(w, http.StatusBadGateway, "incomplete_response", "model response ended before completion")
	default:
		writeError(w, http.StatusBadGateway, "upstream_error", "model provider request failed")
	}
}

func safeErrorMessage(err error, fallback string) string {
	message := err.Error()
	if strings.Contains(message, "://") || strings.Contains(message, "token") || strings.Contains(message, "secret") {
		return fallback
	}
	return message
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]any{
			"type":    "invalid_request_error",
			"code":    code,
			"message": message,
		},
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
