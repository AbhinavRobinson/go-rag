package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
)

const (
	indexPath   = "index.gob"
	auditPath   = "audit.jsonl"
	docPrefix   = "search_document: "
	queryPrefix = "search_query: "
)

const usage = `usage:
  rag index [-roles public,hr] <file.md>
  rag ask   [-user alice] [-roles hr] [-policy policy.json] "<question>"   local dev only: roles are not verified
  rag token -user alice [-roles hr] [-ttl 1h]                              needs RAG_SECRET
  rag serve [-addr 127.0.0.1:8080] [-policy policy.json] [-concurrency 2]  needs RAG_SECRET
  rag eval  [-file evals.jsonl] [-k 4] [-full] [-min-recall 0.8]`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) < 1 {
		return errors.New(usage)
	}
	client := &Ollama{
		BaseURL:    "http://localhost:11434",
		EmbedModel: "nomic-embed-text",
		ChatModel:  cmp.Or(os.Getenv("RAG_CHAT_MODEL"), "qwen3.5:0.8b"), // override to compare models
		HTTP:       &http.Client{},
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)

	switch args[0] {
	case "index":
		roles := fs.String("roles", "public", "comma-separated roles allowed to read this file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New(usage)
		}
		return index(ctx, client, fs.Arg(0), splitRoles(*roles))

	case "ask":
		user := fs.String("user", "anonymous", "who is asking (for the audit log)")
		roles := fs.String("roles", "", "comma-separated roles of the user")
		policy := fs.String("policy", "policy.json", "policy file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New(usage)
		}
		u := User{ID: *user, Roles: append(splitRoles(*roles), "public")}
		return ask(ctx, client, u, *policy, fs.Arg(0))

	case "token":
		user := fs.String("user", "", "user id to put in the token")
		roles := fs.String("roles", "", "comma-separated roles")
		ttl := fs.Duration("ttl", time.Hour, "how long the token is valid")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *user == "" {
			return errors.New("token: -user is required")
		}
		secret, err := loadSecret()
		if err != nil {
			return err
		}
		tok, err := mintToken(secret, *user, splitRoles(*roles), *ttl, time.Now())
		if err != nil {
			return err
		}
		fmt.Println(tok)
		return nil

	case "serve":
		addr := fs.String("addr", "127.0.0.1:8080", "listen address (loopback only by default)")
		policy := fs.String("policy", "policy.json", "policy file")
		concurrency := fs.Int("concurrency", 2, "requests allowed to use the LLM at once")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *concurrency < 1 {
			return errors.New("serve: -concurrency must be at least 1")
		}
		secret, err := loadSecret()
		if err != nil {
			return err
		}
		r, err := newRAG(client, *policy)
		if err != nil {
			return err
		}
		return serve(ctx, *addr, &server{
			rag: r, client: client, secret: secret,
			busy: make(chan struct{}, *concurrency), now: time.Now, auditPath: auditPath,
		})

	case "eval":
		file := fs.String("file", "evals.jsonl", "eval cases, one JSON object per line")
		k := fs.Int("k", 4, "how many chunks to retrieve")
		full := fs.Bool("full", false, "also run the whole graph and check decisions (slow: calls the LLM)")
		minRecall := fs.Float64("min-recall", 0, "fail if recall@k is below this (use as a CI gate)")
		policy := fs.String("policy", "policy.json", "policy file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		r, err := newRAG(client, *policy)
		if err != nil {
			return err
		}
		cases, err := loadEvals(*file)
		if err != nil {
			return err
		}
		return runEval(ctx, r, cases, *k, *full, *minRecall)

	default:
		return fmt.Errorf("unknown command %q\n%s", args[0], usage)
	}
}

func splitRoles(s string) []string {
	var out []string
	for r := range strings.SplitSeq(s, ",") {
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, r)
		}
	}
	return out
}

func index(ctx context.Context, client *Ollama, file string, roles []string) error {
	if len(roles) == 0 {
		return errors.New("index: -roles must name at least one role, or nobody can read the file")
	}
	file = filepath.Clean(file)

	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	chunks, err := Chunks(f, 1500)
	if err != nil {
		return err
	}

	texts := make([]string, len(chunks))
	for i := range chunks {
		chunks[i].Source = file
		chunks[i].Roles = roles
		texts[i] = chunks[i].Heading + "\n" + chunks[i].Text
	}

	docs := &OllamaEmbedder{Client: client, Prefix: docPrefix}
	vecs, err := embedAll(ctx, docs, texts, 32, 4)
	if err != nil {
		return err
	}

	store, err := LoadStore(indexPath, client.EmbedModel)
	if errors.Is(err, os.ErrNotExist) {
		store = &Store{Model: client.EmbedModel}
	} else if err != nil {
		return err
	}
	store.Remove(file)
	if err := store.Add(chunks, vecs); err != nil {
		return err
	}
	if err := store.Save(indexPath); err != nil {
		return err
	}
	fmt.Printf("indexed %d chunks from %s for roles %v\n", len(chunks), file, roles)
	return nil
}

// newRAG loads the policy and index once; ask, serve and eval share it.
func newRAG(client *Ollama, policyPath string) (*RAG, error) {
	p, err := LoadPolicy(policyPath)
	if err != nil {
		return nil, err
	}
	store, err := LoadStore(indexPath, client.EmbedModel)
	if err != nil {
		return nil, fmt.Errorf("load index (did you run index first?): %w", err)
	}
	r := &RAG{
		Chat:   client,
		Embed:  &OllamaEmbedder{Client: client, Prefix: queryPrefix},
		Store:  store,
		Policy: p,
	}
	if err := r.Graph().Validate(); err != nil { // fail at startup, not on the first request
		return nil, err
	}
	return r, nil
}

// answer runs the graph and writes the audit record. The CLI and the HTTP server both use it.
func answer(ctx context.Context, r *RAG, client *Ollama, auditFile string, u User, question string) (*State, error) {
	s := &State{User: u, Question: question}
	runErr := r.Graph().Run(ctx, s, r.Policy.MaxSteps)
	// no audit, no answer
	if err := appendAudit(auditFile, newAuditRecord(s, client, runErr)); err != nil {
		return nil, errors.Join(runErr, fmt.Errorf("write audit: %w", err))
	}
	return s, runErr
}

func ask(ctx context.Context, client *Ollama, u User, policyPath, question string) error {
	r, err := newRAG(client, policyPath)
	if err != nil {
		return err
	}
	s, err := answer(ctx, r, client, auditPath, u, question)
	if err != nil {
		return err
	}
	fmt.Println(s.Answer)
	if s.Decision == "allow" {
		fmt.Print("\nSources:\n")
		for i, h := range s.Hits {
			fmt.Printf("[%d] %.3f %s > %s\n", i+1, h.Score, h.Chunk.Source, h.Chunk.Heading)
		}
	}
	return nil
}
