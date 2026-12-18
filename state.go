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
	Ungrounded  []string // set by check_output: names/numbers in the answer that are not in the context

	Trace []Step
}
