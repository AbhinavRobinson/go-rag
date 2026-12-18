package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type AuditRecord struct {
	Time       time.Time `json:"time"`
	User       string    `json:"user"`
	Roles      []string  `json:"roles"`
	Question   string    `json:"question"`
	Query      string    `json:"query"`
	Decision   string    `json:"decision"`
	Reason     string    `json:"reason,omitempty"`
	Answer     string    `json:"answer"`
	Sources    []string  `json:"sources,omitempty"`
	Scores     []float32 `json:"scores,omitempty"`
	Rewrites   int       `json:"rewrites"`
	ChatModel  string    `json:"chat_model"`
	EmbedModel string    `json:"embed_model"`
	Trace      []Step    `json:"trace"`
	Error      string    `json:"error,omitempty"`
}

func newAuditRecord(s *State, client *Ollama, runErr error) AuditRecord {
	rec := AuditRecord{
		Time:       time.Now().UTC(),
		User:       s.User.ID,
		Roles:      s.User.Roles,
		Question:   redact(s.Question), // a question blocked for PII must not leak it here
		Query:      redact(s.Query),
		Decision:   s.Decision,
		Reason:     s.Reason,
		Answer:     redact(s.Answer),
		Rewrites:   s.Attempts,
		ChatModel:  client.ChatModel,
		EmbedModel: client.EmbedModel,
		Trace:      s.Trace,
	}
	for _, h := range s.Hits {
		rec.Sources = append(rec.Sources, fmt.Sprintf("%s#%d", h.Chunk.Source, h.Chunk.ID))
		rec.Scores = append(rec.Scores, h.Score)
	}
	if runErr != nil {
		rec.Decision, rec.Error = "error", runErr.Error()
	}
	return rec
}

func appendAudit(path string, rec AuditRecord) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(f).Encode(rec); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
