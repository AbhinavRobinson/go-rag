package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
)

func dot(a, b []float32) float32 {
	var sum float32
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}

func main() {
	ctx := context.Background()
	client := &Ollama{
		BaseURL:    "http://localhost:11434",
		EmbedModel: "nomic-embed-text",
		HTTP:       &http.Client{},
	}
	docs := &OllamaEmbedder{Client: client, Prefix: "search_document: "}
	queries := &OllamaEmbedder{Client: client, Prefix: "search_query: "}

	texts := []string{"Setup instructions", "Banana Bread recipe"}
	dv, err := docs.Embed(ctx, texts)
	if err != nil {
		log.Fatal(err)
	}
	qv, err := queries.Embed(ctx, []string{"How do I install it?"})
	if err != nil {
		log.Fatal(err)
	}
	for i, t := range texts {
		fmt.Printf("%.3f %s\n", dot(qv[0], dv[i]), t)
	}
}
