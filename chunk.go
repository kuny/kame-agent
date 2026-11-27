package main

import "strings"

func chunkMarkdown(text string) []string {
	var chunks []string
	var headings [6]string
	var body []string

	flush := func() {
		content := strings.TrimSpace(strings.Join(body, "\n"))
		if content != "" {
			var parts []string
			for _, heading := range headings {
				if heading != "" {
					parts = append(parts, heading)
				}
			}
			parts = append(parts, content)
			chunks = append(chunks, strings.Join(parts, "\n\n"))
		}
		body = nil
	}

	text = strings.ReplaceAll(text, "\r\n", "\n")

	for _, line := range strings.Split(text, "\n") {
		level := 0
		for level < len(line) && line[level] == '#' {
			level++
		}

		isHeading := level >= 1 && level <= 6 &&
			level < len(line) && line[level] == ' '

		if !isHeading {
			body = append(body, line)
			continue
		}

		// ここまでは、変更前の見出しに属する本文。
		flush()

		headings[level-1] = line

		// 新しい見出しへ移ったので、以前の下位見出しを消す。
		for i := level; i < len(headings); i++ {
			headings[i] = ""
		}
	}

	flush()
	return chunks
}
