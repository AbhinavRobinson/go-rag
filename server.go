package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"
)

type askRequest struct {
	Question string `json:"question"`
}

type askResponse struct {
	Answer   string   `json:"answer"`
	Decision string   `json:"decision"`
	Reason   string   `json:"reason,omitempty"`
	Sources  []string `json:"sources,omitempty"`
}

type server struct {
	rag       *RAG
	client    *Ollama // only for model names in the audit log
	secret    []byte
	busy      chan struct{}    // one slot per request allowed to use the LLM at once
	now       func() time.Time // swappable in tests
	auditPath string
}

func (sv *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /ask", sv.handleAsk)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	return mux
}

func (sv *server) handleAsk(w http.ResponseWriter, req *http.Request) {
	tok, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	if !ok {
		http.Error(w, "missing bearer token", http.StatusUnauthorized)
		return
	}
	u, err := sv.verify(tok)
	if err != nil {
		http.Error(w, "invalid token", http.StatusUnauthorized) // don't tell an attacker which check failed
		return
	}
	u.Roles = append(u.Roles, "public")

	req.Body = http.MaxBytesReader(w, req.Body, 8<<10) // 8 KiB is plenty for one question
	var in askRequest
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		http.Error(w, "body must be JSON: {\"question\": \"...\"}", http.StatusBadRequest)
		return
	}

	select {
	case sv.busy <- struct{}{}:
		defer func() { <-sv.busy }()
	default:
		w.Header().Set("Retry-After", "5")
		http.Error(w, "server busy, retry later", http.StatusServiceUnavailable)
		return
	}

	ctx, cancel := context.WithTimeout(req.Context(), 90*time.Second)
	defer cancel()
	s, err := answer(ctx, sv.rag, sv.client, sv.auditPath, u, in.Question)
	if err != nil {
		log.Printf("ask user=%s: %v", u.ID, err) // details go to the log, not the caller
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	out := askResponse{Answer: s.Answer, Decision: s.Decision, Reason: s.Reason}
	if s.Decision == "allow" {
		for _, h := range s.Hits {
			out.Sources = append(out.Sources, h.Chunk.Source+" > "+h.Chunk.Heading)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func (sv *server) verify(tok string) (User, error) {
	return verifyToken(sv.secret, tok, sv.now())
}

func serve(ctx context.Context, addr string, sv *server) error {
	srv := &http.Server{Addr: addr, Handler: sv.routes(), ReadHeaderTimeout: 5 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Printf("listening on http://%s", addr)

	select {
	case err := <-errc:
		return err // e.g. port already in use
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
