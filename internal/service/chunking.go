package service

import (
	"bufio"
	"path/filepath"
	"regexp"
	"strings"

	"knowguard-agent/internal/repository"
)

func ParseTextDocument(fileName, content string) []repository.ParentChunk {
	ext := strings.ToLower(filepath.Ext(fileName))
	if ext == ".md" || ext == ".markdown" {
		return parseMarkdown(fileName, content)
	}
	blocks := splitParagraphs(content)
	parents := make([]repository.ParentChunk, 0, len(blocks))
	for i, block := range blocks {
		parents = append(parents, repository.ParentChunk{
			TitlePath: "Paragraph " + itoa(i+1),
			Content:   block,
			Metadata:  map[string]any{"type": "text", "file_name": fileName, "paragraph_index": i},
		})
	}
	return parents
}

func SplitChildren(parents []repository.ParentChunk, maxChars int) []repository.ChildChunk {
	var children []repository.ChildChunk
	for parentIndex, parent := range parents {
		for _, part := range splitLongText(parent.Content, maxChars) {
			children = append(children, repository.ChildChunk{
				ParentIndex:  parentIndex,
				Content:      "Section: " + parent.TitlePath + "\n" + part,
				SectionTitle: parent.TitlePath,
				Metadata:     parent.Metadata,
				RiskLevel:    "low",
			})
		}
	}
	return children
}

func parseMarkdown(fileName, content string) []repository.ParentChunk {
	var parents []repository.ParentChunk
	var titleStack []string
	var current []string
	heading := regexp.MustCompile(`^(#{1,6})\s+(.+)$`)
	flush := func() {
		body := strings.TrimSpace(strings.Join(current, "\n"))
		if body != "" {
			title := fileName
			if len(titleStack) > 0 {
				title = strings.Join(titleStack, " / ")
			}
			parents = append(parents, repository.ParentChunk{TitlePath: title, Content: body, Metadata: map[string]any{"type": "markdown", "file_name": fileName}})
		}
		current = nil
	}
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := scanner.Text()
		match := heading.FindStringSubmatch(line)
		if match != nil {
			flush()
			level := len(match[1])
			if level-1 < len(titleStack) {
				titleStack = titleStack[:level-1]
			}
			titleStack = append(titleStack, strings.TrimSpace(match[2]))
			continue
		}
		current = append(current, line)
	}
	flush()
	return parents
}

func splitParagraphs(text string) []string {
	parts := regexp.MustCompile(`\n\s*\n`).Split(text, -1)
	var out []string
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	if len(out) == 0 && strings.TrimSpace(text) != "" {
		out = append(out, strings.TrimSpace(text))
	}
	return out
}

func splitLongText(text string, maxChars int) []string {
	paragraphs := splitParagraphs(text)
	var chunks []string
	var buf string
	for _, p := range paragraphs {
		if len([]rune(buf))+len([]rune(p))+2 > maxChars && buf != "" {
			chunks = append(chunks, strings.TrimSpace(buf))
			buf = p
			continue
		}
		if buf == "" {
			buf = p
		} else {
			buf += "\n\n" + p
		}
	}
	if strings.TrimSpace(buf) != "" {
		chunks = append(chunks, strings.TrimSpace(buf))
	}
	return chunks
}

func itoa(value int) string {
	digits := "0123456789"
	if value == 0 {
		return "0"
	}
	var out []byte
	for value > 0 {
		out = append([]byte{digits[value%10]}, out...)
		value /= 10
	}
	return string(out)
}
