package web

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/yujinping/cdx/internal/kernel"
)

func costErrorStatus(code string) int {
	switch code {
	case "bad_request":
		return http.StatusBadRequest
	default:
		return http.StatusBadGateway
	}
}

func (s *Server) handleCostConfig(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res, err := s.k.CostConfig(ctx, s.k.Store())
	if err != nil {
		fail(w, costErrorStatus(kernel.ErrorCode(err)), err.Error())
		return
	}
	sendJSON(w, 200, res)
}

func (s *Server) handleCostApply(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONBody(r, 64<<10)
	if err != nil {
		fail(w, statusOf(err), err.Error())
		return
	}
	var keys []string
	if raw, ok := body["keys"]; ok {
		_ = json.Unmarshal(raw, &keys)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
	defer cancel()
	res, err := s.k.CostApply(ctx, s.k.Store(), keys)
	if err != nil {
		fail(w, costErrorStatus(kernel.ErrorCode(err)), err.Error())
		return
	}
	sendJSON(w, 200, res)
}
