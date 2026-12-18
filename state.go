package main

import "time"

type Step struct {
	Node string        `json:"node"`
	Took time.Duration `json:"took_ns"`
	Err  string        `json:"err,omitempty"`
}

type User struct {
	ID    string
	Roles []string
}

type State struct {
	User     User
	Question string
	Query    string

	Hits   []Hit
	Answer string

	Decision string
	Reason   string

	Attempts    int
	Generations int
	Relevant    bool
	Cited       bool

	Trace []Step
}
