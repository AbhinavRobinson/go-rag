package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
)

const (
	indexPath   = "index.gob"
	docPrefix   = "search_document: "
	queryPrefix = "search_query: "
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New(`usage: rag index <file.md> | rag ask "<question>"`)
	}
	client := &Ollama{
		BaseURL:    "http://localhost:11434",
		EmbedModel: "nomic-embed-text",
		ChatModel:  "qwen3.5:0.8b",
		HTTP:       &http.Client{},
	}
	switch args[0] {
	case "index":
		return index(ctx, client, args[1])
	case "ask":
		return ask(ctx, client, args[1])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func index(ctx context.Context, client *Ollama, file string) error {
	// file -> chunks
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	chunks, err := Chunks(f, 1500)
	if err != nil {
		return err
	}

	// chunks -> vectors
	texts := make([]string, len(chunks))
	for i, c := range chunks {
		texts[i] = c.Heading + "\n" + c.Text
	}

	docs := &OllamaEmbedder{Client: client, Prefix: docPrefix}
	vecs, err := docs.Embed(ctx, texts)
	if err != nil {
		return err
	}

	// store/save/load
	store := &Store{Model: client.EmbedModel}
	if err := store.Add(chunks, vecs); err != nil {
		return err
	}
	if err := store.Save("index.gob"); err != nil {
		return err
	}
	store, err = LoadStore("index.gob", client.EmbedModel)
	if err != nil {
		return err
	}
	fmt.Printf("indexed %d chunks\n", len(chunks))
	return nil
}

func ask(ctx context.Context, client *Ollama, question string) error {
	store, err := LoadStore(indexPath, client.EmbedModel)
	if err != nil {
		return fmt.Errorf("load index (did you run index first?): %w", err)
	}

	queries := &OllamaEmbedder{Client: client, Prefix: "search_query: "}
	// question -> best chunks
	qv, err := queries.Embed(ctx, []string{question})
	if err != nil {
		return err
	}
	hits, err := store.Search(qv[0], 4)
	if err != nil {
		return err
	}

	for token, err := range client.Chat(ctx, buildPrompt(question, hits)) {
		if err != nil {
			return err
		}
		fmt.Print(token)
	}

	fmt.Print("\n\nSources:\n")
	for i, h := range hits {
		fmt.Printf("[%d] %.3f %s\n", i+1, h.Score, h.Chunk.Heading)
	}
	return nil
}
