package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

type Chunk struct {
	ID      int
	Heading string // Markdown heading like "A > B"
	Text    string // "Markdown content"
	Source  string
	Roles   []string
}

type heading struct {
	level int // count of # in markdown
	title string
}

func parseHeading(line string) (heading, bool) {
	level := 0
	for level < len(line) && line[level] == '#' { // count leading #
		level++
	}
	if level == 0 || level > 6 { // md only has 1-6 levels
		return heading{}, false
	}
	rest := line[level:]
	if rest != "" && rest[0] != ' ' { // #abc is not heading without space after #
		return heading{}, false
	}
	return heading{level: level, title: strings.TrimSpace(rest)}, true
}

func fenceMarker(line string) string {
	line = strings.TrimSpace(line)
	for _, m := range []string{"```", "~~~"} { // mark code blocks
		if strings.HasPrefix(line, m) {
			return m
		}
	}
	return ""
}

func joinPath(path []heading) string {
	titles := make([]string, len(path))
	for i, h := range path {
		titles[i] = h.title
	}
	return strings.Join(titles, " > ")
}

func Chunks(r io.Reader, maxChars int) ([]Chunk, error) {
	var (
		chunks []Chunk         // finished chunks
		path   []heading       // current path we are inside
		buf    strings.Builder // text inside section
		fence  string          // if code block
	)

	flush := func() {
		text := strings.TrimSpace(buf.String())
		buf.Reset()

		if text == "" {
			return
		}

		chunks = append(chunks, Chunk{
			ID:      len(chunks),
			Heading: joinPath(path),
			Text:    text,
		})
	}

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024) // 1mb

	for sc.Scan() {
		line := sc.Text()

		if m := fenceMarker(line); m != "" {
			if fence == "" {
				fence = m // new code block
			} else {
				fence = "" // exit code block
			}
		} else if fence == "" {
			if h, ok := parseHeading(line); ok {
				flush() // save old
				for len(path) > 0 && path[len(path)-1].level >= h.level {
					path = path[:len(path)-1] // going deeper
				}
				path = append(path, h)
				continue
			}
			if strings.TrimSpace(line) == "" && buf.Len() >= maxChars {
				flush() // blank line
				continue
			}
		}
		buf.WriteString(line)
		buf.WriteByte('\n') // scanner removes breakline
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("reader unknown error: %w", err)
	}
	flush() // clear out
	return chunks, nil
}
