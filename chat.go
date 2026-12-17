package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
)

type Message struct {
	Role    string `json:"role"` // "system" or "user"
	Content string `json:"content"`
}

type Chatter interface {
	Chat(ctx context.Context, msgs []Message) iter.Seq2[string, error]
}

var _ Chatter = (*Ollama)(nil)

func (o *Ollama) Chat(ctx context.Context, msgs []Message) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		resp, err := o.post(ctx, "/api/chat", map[string]any{
			"model":    o.ChatModel,
			"messages": msgs,
			"think":    false,
			"options":  map[string]any{"temperature": 0, "num_ctx": 4096},
		})
		if err != nil {
			yield("", err)
			return
		}

		dec := json.NewDecoder(resp.Body)
		for {
			var ev struct {
				Message Message `json:"message"`
				Done    bool    `json:"done"`
				Error   string  `json:"error"`
			}
			if err := dec.Decode(&ev); err != nil {
				yield("", fmt.Errorf("read answer: %w", err))
				return
			}
			if ev.Error != "" {
				yield("", errors.New(ev.Error))
				return
			}
			if !yield(ev.Message.Content, nil) || ev.Done {
				return
			}
		}
	}
}
