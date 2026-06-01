package service

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"knowguard-agent/internal/repository"

	"github.com/ledongthuc/pdf"
)

func ParseUploadedDocument(fileName, content string) ([]repository.ParentChunk, string, error) {
	ext := strings.ToLower(filepath.Ext(fileName))
	fileType := strings.TrimPrefix(ext, ".")
	switch ext {
	case ".md", ".markdown", ".txt", ".tex", ".latex", ".csv":
		return ParseTextDocument(fileName, content), fileType, nil
	case ".pdf", ".docx", ".pptx", ".xlsx", ".xlsm":
		data, err := decodeUploadBytes(content)
		if err != nil {
			return nil, fileType, err
		}
		text, err := extractBinaryText(fileName, data)
		if err != nil {
			return nil, fileType, err
		}
		if strings.TrimSpace(text) == "" {
			return nil, fileType, fmt.Errorf("no extractable text found")
		}
		return ParseTextDocument(fileName, text), fileType, nil
	default:
		return nil, fileType, fmt.Errorf("unsupported file type %q", ext)
	}
}

func decodeUploadBytes(content string) ([]byte, error) {
	content = strings.TrimSpace(content)
	if strings.Contains(content, ",") && strings.HasPrefix(content, "data:") {
		parts := strings.SplitN(content, ",", 2)
		content = parts[1]
	}
	data, err := base64.StdEncoding.DecodeString(content)
	if err == nil {
		return data, nil
	}
	data, err = base64.RawStdEncoding.DecodeString(content)
	if err == nil {
		return data, nil
	}
	return nil, fmt.Errorf("binary upload content is not valid base64")
}

func extractBinaryText(fileName string, data []byte) (string, error) {
	switch strings.ToLower(filepath.Ext(fileName)) {
	case ".pdf":
		reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return "", err
		}
		plain, err := reader.GetPlainText()
		if err != nil {
			return "", err
		}
		raw, err := io.ReadAll(plain)
		if err != nil {
			return "", err
		}
		return normalizeExtractedText(string(raw)), nil
	case ".docx":
		return extractZipXMLText(data, []string{"word/document.xml", "word/header", "word/footer"})
	case ".pptx":
		return extractZipXMLText(data, []string{"ppt/slides/slide", "ppt/notesSlides/notesSlide"})
	case ".xlsx", ".xlsm":
		return extractZipXMLText(data, []string{"xl/sharedStrings.xml", "xl/worksheets/sheet"})
	default:
		return "", fmt.Errorf("unsupported binary file type")
	}
}

func extractZipXMLText(data []byte, prefixes []string) (string, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	files := append([]*zip.File(nil), reader.File...)
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	var blocks []string
	for _, file := range files {
		if !matchesAnyPrefix(file.Name, prefixes) || !strings.HasSuffix(strings.ToLower(file.Name), ".xml") {
			continue
		}
		text, err := extractXMLText(file)
		if err != nil {
			continue
		}
		if text != "" {
			blocks = append(blocks, text)
		}
	}
	if len(blocks) == 0 {
		return "", fmt.Errorf("no extractable office XML text found")
	}
	return normalizeExtractedText(strings.Join(blocks, "\n\n")), nil
}

func matchesAnyPrefix(name string, prefixes []string) bool {
	name = strings.ReplaceAll(name, "\\", "/")
	for _, prefix := range prefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func extractXMLText(file *zip.File) (string, error) {
	rc, err := file.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	decoder := xml.NewDecoder(rc)
	var parts []string
	var inText bool
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := token.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if name == "t" || name == "instrtext" {
				inText = true
			}
		case xml.EndElement:
			name := strings.ToLower(t.Name.Local)
			if name == "t" || name == "instrtext" {
				inText = false
			}
			if name == "p" || name == "row" || name == "si" {
				parts = append(parts, "\n")
			}
		case xml.CharData:
			if inText {
				value := strings.TrimSpace(string(t))
				if value != "" {
					parts = append(parts, value)
				}
			}
		}
	}
	return normalizeExtractedText(strings.Join(parts, " ")), nil
}

func normalizeExtractedText(text string) string {
	text = strings.ReplaceAll(text, "\u00a0", " ")
	text = regexp.MustCompile(`[ \t]+`).ReplaceAllString(text, " ")
	text = regexp.MustCompile(`\n\s*\n\s*\n+`).ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text)
}
