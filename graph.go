package main

import (
	"context"
	"fmt"
	"time"
)

const End = "__end__"

type Node func(ctx context.Context, s *State) error
type Router func(s *State) string

type Graph struct {
	start   string
	nodes   map[string]Node
	edges   map[string]string
	routers map[string]Router
}

func NewGraph(start string) *Graph {
	return &Graph{
		start:   start,
		nodes:   map[string]Node{},
		edges:   map[string]string{},
		routers: map[string]Router{},
	}
}

func (g *Graph) AddNode(name string, n Node)               { g.nodes[name] = n }
func (g *Graph) AddEdge(from, to string)                   { g.edges[from] = to }
func (g *Graph) AddConditionalEdges(from string, r Router) { g.routers[from] = r }

func (g *Graph) Validate() error {
	if _, ok := g.nodes[g.start]; !ok {
		return fmt.Errorf("start node %q not found", g.start)
	}
	for name := range g.nodes {
		_, hasEdge := g.edges[name]
		_, hasRouter := g.routers[name]
		if !hasEdge && !hasRouter {
			return fmt.Errorf("node %q has no outgoing edge", name)
		}
	}
	for from, to := range g.edges {
		if _, ok := g.nodes[to]; !ok && to != End {
			return fmt.Errorf("edge %s -> %s: unknown node", from, to)
		}
	}
	return nil
}

func (g *Graph) Run(ctx context.Context, s *State, maxSteps int) error {
	cur := g.start
	for range maxSteps {
		if err := ctx.Err(); err != nil {
			return err
		}
		node, ok := g.nodes[cur]
		if !ok {
			return fmt.Errorf("router sent us to unknown node %q", cur)
		}

		started := time.Now()
		err := node(ctx, s)
		step := Step{Node: cur, Took: time.Since(started)}
		if err != nil {
			step.Err = err.Error()
		}
		s.Trace = append(s.Trace, step)
		if err != nil {
			return fmt.Errorf("node %s: %w", cur, err)
		}
		if r, ok := g.routers[cur]; ok {
			cur = r(s)
		} else {
			cur = g.edges[cur]
		}
		if cur == End {
			return nil
		}
	}
	return fmt.Errorf("graph did not reach End in %d steps", maxSteps)
}
