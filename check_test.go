package main

import (
	"context"
	"testing"
)

func TestCheckOutputDecision(t *testing.T) {
	hits := []Hit{{Chunk: Chunk{Text: "x"}}}
	tests := []struct{ answer, want string }{
		{"I don't know.", "idk"}, // model refusing must not count as allow
		{"X is a thing [1]", "allow"},
		{"X is a thing", ""}, // no citation: router decides retry or idk
	}
	for _, tt := range tests {
		s := &State{Answer: tt.answer, Hits: hits}
		if err := (&RAG{Policy: &Policy{}}).checkOutput(context.Background(), s); err != nil {
			t.Fatal(err)
		}
		if s.Decision != tt.want {
			t.Errorf("%q: decision %q, want %q", tt.answer, s.Decision, tt.want)
		}
	}
}

func TestUngrounded(t *testing.T) {
	hits := []Hit{{Chunk: Chunk{Heading: "Experience", Text: "Cut AWS spend by 40% at Scope using Go."}}}
	tests := []struct {
		answer string
		want   int // how many ungrounded facts
	}{
		{"The capital of Peru is Lima [1].", 2},            // Peru, Lima: not in context
		{"Spend fell by 40% at Scope on AWS [1].", 0},      // all in context
		{"* Based on the context, spend fell 25% [1].", 1}, // 25 made up; "Based" starts a bullet
		{"It was done in Go and Rust [1].", 1},             // Rust made up
		{"It is listed in **Section 1** [1].", 0},          // "Section" is on the ignore list
	}
	for _, tt := range tests {
		if got := ungrounded(tt.answer, "how did I cut costs?", hits, []string{"section"}); len(got) != tt.want {
			t.Errorf("%q: got %v, want %d ungrounded", tt.answer, got, tt.want)
		}
	}
}
