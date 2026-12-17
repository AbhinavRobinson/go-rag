package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
)

func dot(a, b []float32) float32 {
	var sum float32
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}

func main() {
	if len(os.Args) != 3 {
		log.Fatal(`usage: go run . <file.md> "<question>"`)
	}
	if err := run(context.Background(), os.Args[1], os.Args[2]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, file, question string) error {
	client := &Ollama{
		BaseURL:    "http://localhost:11434",
		EmbedModel: "nomic-embed-text",
		HTTP:       &http.Client{},
	}
	docs := &OllamaEmbedder{Client: client, Prefix: "search_document: "}
	queries := &OllamaEmbedder{Client: client, Prefix: "search_query: "}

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

	// question -> best chunks
	qv, err := queries.Embed(ctx, []string{question})
	if err != nil {
		return err
	}
	hits, err := store.Search(qv[0], 4)
	if err != nil {
		return err
	}
	for _, h := range hits {
		fmt.Printf("%.3f [%d] %s\n", h.Score, h.Chunk.ID, h.Chunk.Heading)
	}
	return nil
}
