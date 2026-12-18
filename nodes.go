package main

import (
	"context"
	"iter"
	"strings"
)

type RAG struct {
	Chat   Chatter
	Embed  Embedder
	Store  *Store
	Policy *Policy
}

func (r *RAG) Graph() *Graph {
	g := NewGraph("guard_input")

	g.AddNode("guard_input", r.guardInput)
	g.AddConditionalEdges("guard_input", func(s *State) string {
		if s.Decision == "deny" {
			return "refuse"
		}
		return "retrieve"
	})

	g.AddNode("retrieve", r.retrieve)
	g.AddEdge("retrieve", "grade")

	g.AddNode("grade", r.grade)
	g.AddConditionalEdges("grade", r.afterGrade)

	g.AddNode("rewrite", r.rewrite)
	g.AddEdge("rewrite", "retrieve") // loop back

	g.AddNode("generate", r.generate)
	g.AddEdge("generate", "check_output")

	g.AddNode("check_output", r.checkOutput)
	g.AddConditionalEdges("check_output", r.afterCheck)

	g.AddNode("refuse", refuse)
	g.AddEdge("refuse", End)

	g.AddNode("idk", idk)
	g.AddEdge("idk", End)

	return g
}

func (r *RAG) guardInput(_ context.Context, s *State) error {
	s.Query = s.Question
	if reason := r.Policy.CheckInput(s.Question); reason != "" {
		s.Decision, s.Reason = "deny", reason
	}
	return nil
}

func (r *RAG) retrieve(ctx context.Context, s *State) error {
	qv, err := r.Embed.Embed(ctx, []string{s.Query})
	if err != nil {
		return err
	}
	s.Hits, err = r.Store.Search(qv[0], r.Policy.TopK, s.User.Roles)
	return err
}

func (r *RAG) grade(_ context.Context, s *State) error {
	kept := s.Hits[:0]
	for _, h := range s.Hits {
		if h.Score >= r.Policy.MinScore {
			kept = append(kept, h)
		}
	}
	s.Hits = kept
	s.Relevant = len(kept) > 0
	return nil
}

const rewritePrompt = `Rewrite the search query so it better matches technical documentation.
Reply with only the new query, nothing else.`

func (r *RAG) rewrite(ctx context.Context, s *State) error {
	q, err := collect(r.Chat.Chat(ctx, []Message{
		{Role: "system", Content: rewritePrompt},
		{Role: "user", Content: s.Query},
	}))
	if err != nil {
		return err
	}
	s.Attempts++
	if q != "" && len(q) <= r.Policy.MaxQuestionChars {
		s.Query = q
	}
	return nil
}

func (r *RAG) generate(ctx context.Context, s *State) error {
	msgs := buildPrompt(s.Question, s.Hits)
	if s.Generations > 0 {
		fix := `Your answer had no valid citations. Answer again citing sources like [1], or say "I don't know".`
		if len(s.Ungrounded) > 0 {
			fix = "Your answer mentioned " + strings.Join(s.Ungrounded, ", ") +
				`, which the context does not contain. Answer again using only the context, citing sources like [1], or say "I don't know".`
		}
		msgs = append(msgs,
			Message{Role: "assistant", Content: s.Answer},
			Message{Role: "user", Content: fix})
	}
	ans, err := collect(r.Chat.Chat(ctx, msgs))
	if err != nil {
		return err
	}
	s.Answer = ans
	s.Generations++
	return nil
}

func (r *RAG) checkOutput(_ context.Context, s *State) error {
	s.Answer = redact(s.Answer)
	s.Cited = cited(s.Answer, len(s.Hits))
	s.Ungrounded = nil
	if s.Cited && !saysIDK(s.Answer) {
		s.Ungrounded = ungrounded(s.Answer, s.Question, s.Hits, r.Policy.GroundingIgnore)
	}
	switch {
	case !s.Cited, len(s.Ungrounded) > 0: // afterCheck retries or goes to idk
	case saysIDK(s.Answer):
		s.Decision, s.Reason = "idk", "model found no answer in context"
	default:
		s.Decision = "allow"
	}
	return nil
}

func refuse(_ context.Context, s *State) error {
	s.Answer = "Request refused: " + s.Reason
	return nil
}

func idk(_ context.Context, s *State) error {
	s.Decision = "idk"
	s.Answer = "I don't know."
	switch {
	case !s.Relevant:
		s.Reason = "no context above min_score"
	case len(s.Ungrounded) > 0:
		s.Reason = "answer not grounded in context: " + strings.Join(s.Ungrounded, ", ")
	default:
		s.Reason = "answer failed citation check"
	}
	return nil
}

func (r *RAG) afterGrade(s *State) string {
	switch {
	case s.Relevant:
		return "generate"
	case s.Attempts < r.Policy.MaxRewrites:
		return "rewrite"
	default:
		return "idk"
	}
}

func (r *RAG) afterCheck(s *State) string {
	switch {
	case s.Decision != "": // check_output reached allow or idk
		return End
	case s.Generations < r.Policy.MaxGenerations:
		return "generate"
	default:
		return "idk"
	}
}

func collect(seq iter.Seq2[string, error]) (string, error) {
	var b strings.Builder
	for tok, err := range seq {
		if err != nil {
			return "", err
		}
		b.WriteString(tok)
	}
	return strings.TrimSpace(b.String()), nil
}
