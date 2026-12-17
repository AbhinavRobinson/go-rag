package main

import (
	"slices"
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
				{0, "Install > Linux", "apt"},
				{1, "Install > macOS", "brew"},
				{2, "Usage", "run"},
			},
		},
		{
			name: "comment in code fence",
			in:   "# Run\n```bash\n# not a heading\nls\n```",
			max:  1500,
			want: []Chunk{{0, "Run", "```bash\n# not a heading\nls\n```"}},
		},
		{
			name: "long section splits at blank line",
			in:   "# A\nfirst\n\nsecond",
			max:  5,
			want: []Chunk{{0, "A", "first"}, {1, "A", "second"}},
		},
		{name: "empty file", in: "", max: 1500, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Chunks(strings.NewReader(tt.in), tt.max)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
