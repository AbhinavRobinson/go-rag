package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Policy struct {
	MaxQuestionChars int      `json:"max_question_chars"`
	MinScore         float32  `json:"min_score"` // retrieval quality gate
	TopK             int      `json:"top_k"`
	MaxRewrites      int      `json:"max_rewrites"`    // corrective-RAG loop limit
	MaxGenerations   int      `json:"max_generations"` // answer retries for missing citations
	MaxSteps         int      `json:"max_steps"`       // graph recursion limit
	DenyPhrases      []string `json:"deny_phrases"`
	GroundingIgnore  []string `json:"grounding_ignore"` // capitalized filler words models use, e.g. "Section", "Notes"    // prompt-injection phrases
}

func LoadPolicy(path string) (*Policy, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var p Policy
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("policy %s: %w", path, err)
	}
	switch {
	case p.MaxQuestionChars <= 0, p.TopK <= 0, p.MaxSteps <= 0, p.MaxGenerations <= 0:
		return nil, fmt.Errorf("policy %s: max_question_chars, top_k, max_steps, max_generations must be > 0", path)
	case p.MaxRewrites < 0, p.MinScore < 0, p.MinScore > 1:
		return nil, fmt.Errorf("policy %s: max_rewrites must be >= 0 and min_score in [0,1]", path)
	}
	return &p, nil
}

func (p *Policy) CheckInput(q string) string {
	q = strings.TrimSpace(q)
	switch {
	case q == "":
		return "empty question"
	case len(q) > p.MaxQuestionChars:
		return "question too long"
	}
	lower := strings.ToLower(q)
	for _, phrase := range p.DenyPhrases {
		if strings.Contains(lower, strings.ToLower(phrase)) {
			return "blocked phrase: " + phrase
		}
	}
	if kind := findPII(q); kind != "" {
		return "question contains " + kind
	}
	return ""
}

var (
	emailRe = regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+`)
	cardRe  = regexp.MustCompile(`\b(?:\d[ -]?){12,18}\d\b`) // 13–19 digits, spaces or dashes allowed
	citeRe  = regexp.MustCompile(`\[(\d+)\]`)
)

func luhn(s string) bool {
	sum, double := 0, false
	for i := len(s) - 1; i >= 0; i-- { // walk right to left
		c := s[i]
		if c < '0' || c > '9' {
			continue // skip spaces and dashes
		}
		d := int(c - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

func findPII(text string) string {
	if emailRe.MatchString(text) {
		return "email address"
	}
	for _, m := range cardRe.FindAllString(text, -1) {
		if luhn(m) {
			return "card number"
		}
	}
	return ""
}

func redact(text string) string {
	text = emailRe.ReplaceAllString(text, "[REDACTED]")
	return cardRe.ReplaceAllStringFunc(text, func(m string) string {
		if luhn(m) {
			return "[REDACTED]"
		}
		return m
	})
}

func saysIDK(answer string) bool {
	lower := strings.ToLower(answer)
	return strings.Contains(lower, "i don't know") || strings.Contains(lower, "i don’t know")
}

func cited(answer string, nHits int) bool {
	if saysIDK(answer) {
		return true
	}
	matches := citeRe.FindAllStringSubmatch(answer, -1)
	if len(matches) == 0 {
		return false
	}
	for _, m := range matches {
		n, _ := strconv.Atoi(m[1]) // regex guarantees digits
		if n < 1 || n > nHits {
			return false // the model invented a source
		}
	}
	return true
}

// factRe finds the parts of an answer a model is most likely to make up: names and numbers.
var factRe = regexp.MustCompile(`\p{Lu}[\p{L}\p{N}'’-]*|\d[\d.,]*`)

// ungrounded returns the capitalized words and numbers in the answer that appear
// nowhere in the question or the retrieved chunks. "Lima [1]" fails when no chunk says Lima.
// shortcut: lexical check only, it misses wrong claims built from words in the context; upgrade to an NLI/LLM grader on a bigger model.
func ungrounded(answer, question string, hits []Hit, ignore []string) []string {
	var b strings.Builder
	b.WriteString(question)
	for _, h := range hits {
		b.WriteString("\n" + h.Chunk.Heading + "\n" + h.Chunk.Text)
	}
	known := strings.ToLower(b.String())

	text := citeRe.ReplaceAllString(answer, "") // [1] is not a fact
	var missing []string
	for _, loc := range factRe.FindAllStringIndex(text, -1) {
		word := strings.TrimRight(text[loc[0]:loc[1]], ".,'’-")
		first, _ := utf8.DecodeRuneInString(word)
		switch {
		case utf8.RuneCountInString(word) < 2: // "I", "A", single digits
			continue
		case unicode.IsUpper(first) && startsSentence(text[:loc[0]]): // "The", "Based", bullet starts
			continue
		}
		lower := strings.ToLower(word)
		if slices.ContainsFunc(ignore, func(w string) bool { return strings.EqualFold(w, lower) }) {
			continue
		}
		if !strings.Contains(known, lower) && !slices.Contains(missing, word) {
			missing = append(missing, word)
		}
	}
	return missing
}

// startsSentence: nothing but Markdown or quotes between the last sentence end and here.
func startsSentence(before string) bool {
	before = strings.TrimRight(before, " \t*_#>-\"'“‘(`")
	return before == "" || strings.ContainsAny(before[len(before)-1:], ".!?:\n")
}
