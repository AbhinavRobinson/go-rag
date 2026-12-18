package main

import (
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
)

const (
	indexPath   = "index.gob"
	auditPath   = "audit.jsonl"
	docPrefix   = "search_document: "
	queryPrefix = "search_query: "
)

const usage = `usage:
  rag index [-roles public,hr] <file.md>
  rag ask [-user alice] [-roles hr] [-policy policy.json] "<question>"`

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
		ChatModel:  "qwen3.5:0.8b",
		HTTP:       &http.Client{},
	}
	switch args[0] {
	case "index":
		fs := flag.NewFlagSet("index", flag.ContinueOnError)
		roles := fs.String("roles", "public", "comma-separated roles allowed to read this file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New(usage)
		}
		return index(ctx, client, fs.Arg(0), splitRoles(*roles))

	case "ask":
		fs := flag.NewFlagSet("ask", flag.ContinueOnError)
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

func ask(ctx context.Context, client *Ollama, u User, policyPath, question string) error {
	p, err := LoadPolicy(policyPath)
	if err != nil {
		return err
	}
	store, err := LoadStore(indexPath, client.EmbedModel)
	if err != nil {
		return fmt.Errorf("load index (did you run index first?): %w", err)
	}

	r := &RAG{
		Chat:   client,
		Embed:  &OllamaEmbedder{Client: client, Prefix: queryPrefix},
		Store:  store,
		Policy: p,
	}
	g := r.Graph()
	if err := g.Validate(); err != nil {
		return err
	}

	s := &State{User: u, Question: question}
	runErr := g.Run(ctx, s, p.MaxSteps)

	if err := appendAudit(auditPath, newAuditRecord(s, client, runErr)); err != nil {
		return errors.Join(runErr, fmt.Errorf("write audit: %w", err))
	}
	if runErr != nil {
		return runErr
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
