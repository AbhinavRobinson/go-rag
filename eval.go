package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

type evalCase struct {
	Question     string   `json:"question"`
	Roles        []string `json:"roles"`
	WantHeading  string   `json:"want_heading"`  // chunk that must be retrieved; "" for questions with no answer
	WantDecision string   `json:"want_decision"` // checked with -full: allow | idk | deny
}

func loadEvals(path string) ([]evalCase, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	dec := json.NewDecoder(f) // decodes one JSON value after another, so JSONL works as is
	dec.DisallowUnknownFields()
	var cases []evalCase
	for {
		var c evalCase
		err := dec.Decode(&c)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s case %d: %w", path, len(cases)+1, err)
		}
		cases = append(cases, c)
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("%s: no eval cases", path)
	}
	return cases, nil
}

func runEval(ctx context.Context, r *RAG, cases []evalCase, k int, full bool, minRecall float64) error {
	var found, retrievalCases, decisionOK, decisionCases int
	var rrSum float64 // sum of 1/rank, for MRR

	for _, c := range cases {
		roles := append(c.Roles, "public")

		if c.WantHeading != "" { // retrieval only: fast, no LLM
			retrievalCases++
			qv, err := r.Embed.Embed(ctx, []string{c.Question})
			if err != nil {
				return err
			}
			hits, err := r.Store.Search(qv[0], k, roles)
			if err != nil {
				return err
			}
			rank := 0
			for i, h := range hits {
				if h.Chunk.Heading == c.WantHeading {
					rank = i + 1
					break
				}
			}
			if rank > 0 {
				found++
				rrSum += 1 / float64(rank)
			} else {
				fmt.Printf("MISS   %q\n       want %q\n", c.Question, c.WantHeading)
				if len(hits) > 0 {
					fmt.Printf("       got  %q (%.3f)\n", hits[0].Chunk.Heading, hits[0].Score)
				}
			}
		}

		if full && c.WantDecision != "" { // whole graph: slow, uses the LLM
			decisionCases++
			s := &State{User: User{ID: "eval", Roles: roles}, Question: c.Question}
			if err := r.Graph().Run(ctx, s, r.Policy.MaxSteps); err != nil {
				return err
			}
			if s.Decision == c.WantDecision {
				decisionOK++
			} else {
				fmt.Printf("WRONG  %q\n       want %s, got %s (%s)\n", c.Question, c.WantDecision, s.Decision, s.Reason)
			}
		}
	}

	recall := ratio(found, retrievalCases)
	fmt.Printf("\nrecall@%d  %.2f  (%d/%d)\n", k, recall, found, retrievalCases)
	fmt.Printf("MRR       %.2f\n", rrSum/float64(max(retrievalCases, 1)))
	if full {
		fmt.Printf("decisions %.2f  (%d/%d)\n", ratio(decisionOK, decisionCases), decisionOK, decisionCases)
	}
	if recall < minRecall {
		return fmt.Errorf("recall@%d %.2f is below -min-recall %.2f", k, recall, minRecall)
	}
	return nil
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}
