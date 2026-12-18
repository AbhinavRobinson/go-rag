package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestChunks(t *testing.T) {
	tests := []struct {
		name string
		in   string
		max  int
		want []Chunk
	}{
		{
			name: "heading path",
			in:   "# Install\n## Linux\napt\n## macOS\nbrew\n# Usage\nrun",
			max:  1500,
			want: []Chunk{
				{ID: 0, Heading: "Install > Linux", Text: "apt"},
				{ID: 1, Heading: "Install > macOS", Text: "brew"},
				{ID: 2, Heading: "Usage", Text: "run"},
			},
		},
		{
			name: "comment in code fence",
			in:   "# Run\n```bash\n# not a heading\nls\n```",
			max:  1500,
			want: []Chunk{{ID: 0, Heading: "Run", Text: "```bash\n# not a heading\nls\n```"}},
		},
		{
			name: "long section splits at blank line",
			in:   "# A\nfirst\n\nsecond",
			max:  5,
			want: []Chunk{{ID: 0, Heading: "A", Text: "first"}, {ID: 1, Heading: "A", Text: "second"}},
		},
		{name: "empty file", in: "", max: 1500, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Chunks(strings.NewReader(tt.in), tt.max)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
