package main

import (
	"cmp"
	"encoding/gob"
	"fmt"
	"os"
	"slices"
)

type entry struct {
	Chunk  Chunk
	Vector []float32
}

type Store struct {
	Model   string // model responsible for generated embeddings
	Entries []entry
}

type Hit struct {
	Chunk Chunk
	Score float32
}

func dot(a, b []float32) float32 {
	var sum float32
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}

func (s *Store) Add(chunks []Chunk, vecs [][]float32) error {
	if len(chunks) != len(vecs) {
		return fmt.Errorf("%d chunks but %d vectors", len(chunks), len(vecs))
	}
	for i, c := range chunks {
		s.Entries = append(s.Entries, entry{Chunk: c, Vector: vecs[i]})
	}
	return nil
}

func (s *Store) Search(query []float32, k int) ([]Hit, error) {
	hits := make([]Hit, 0, len(s.Entries))
	for _, e := range s.Entries {
		if len(e.Vector) != len(query) {
			return nil, fmt.Errorf("chunk %d has %d dimensions, query has %d", e.Chunk.ID, len(e.Vector), len(query))
		}
		hits = append(hits, Hit{Chunk: e.Chunk, Score: dot(query, e.Vector)})
	}
	slices.SortFunc(hits, func(a, b Hit) int {
		return cmp.Compare(b.Score, a.Score) // highest first
	})
	return hits[:min(k, len(hits))], nil // top k hits
}

func (s *Store) Save(path string) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err := gob.NewEncoder(f).Encode(s); err != nil {
		f.Close()
		return fmt.Errorf("encode index: %w", err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func LoadStore(path, model string) (*Store, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var s Store
	if err := gob.NewDecoder(f).Decode(&s); err != nil {
		return nil, fmt.Errorf("decode index: %w", err)
	}
	if s.Model != model {
		return nil, fmt.Errorf("index was built with %q, not %q: re-index the file", s.Model, model)
	}
	return &s, nil
}
