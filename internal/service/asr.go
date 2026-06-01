package service

import (
	"context"
	"regexp"
	"sort"
	"strings"

	"knowguard-agent/internal/repository"
)

type ChangedTerm struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

type TranscribeCorrection struct {
	Text            string        `json:"text"`
	CorrectedText   string        `json:"corrected_text"`
	ChangedTerms    []ChangedTerm `json:"changed_terms"`
	LowConfidence   bool          `json:"low_confidence"`
	Warnings        []string      `json:"warnings"`
	DomainTermsUsed []string      `json:"domain_terms_used"`
}

func CorrectTranscript(ctx context.Context, repo *repository.Repository, qwen *QwenClient, userID, spaceID, rawText string) TranscribeCorrection {
	terms := BuildDomainTerms(ctx, repo, userID, spaceID)
	corrected, changed, warnings := ApplyASRAliases(rawText, terms)
	low := len(warnings) > 0
	if strings.TrimSpace(corrected) == "" {
		corrected = rawText
		low = true
		warnings = append(warnings, "未收到可纠错的语音转写文本。")
	}
	return TranscribeCorrection{
		Text:            rawText,
		CorrectedText:   corrected,
		ChangedTerms:    changed,
		LowConfidence:   low,
		Warnings:        dedupe(warnings),
		DomainTermsUsed: terms,
	}
}

func BuildDomainTerms(ctx context.Context, repo *repository.Repository, userID, spaceID string) []string {
	counts := map[string]int{}
	add := func(term string, weight int) {
		term = cleanASRTerm(term)
		if len([]rune(term)) < 2 || len([]rune(term)) > 60 {
			return
		}
		counts[term] += weight
	}
	defaults := []string{"KnowGuard", "CloudFile", "MinIO", "RabbitMQ", "GORM", "LangGraph", "FastAPI", "Qwen", "DashScope", "Prompt Injection", "Redis", "Redis 分布式锁", "MySQL CAS", "PostgreSQL", "pgvector", "Milvus", "OpenTelemetry", "Prometheus", "Docker", "RAG", "Agent", "SSE", "Embedding", "断点续传", "秒传"}
	for _, term := range defaults {
		add(term, 2)
	}
	texts, err := repo.DomainTermTexts(ctx, userID, spaceID)
	if err == nil {
		for _, text := range texts {
			for _, term := range extractASRTerms(text) {
				add(term, 1)
			}
		}
	}
	terms := make([]string, 0, len(counts))
	for term := range counts {
		terms = append(terms, term)
	}
	sort.Slice(terms, func(i, j int) bool {
		if counts[terms[i]] == counts[terms[j]] {
			return strings.ToLower(terms[i]) < strings.ToLower(terms[j])
		}
		return counts[terms[i]] > counts[terms[j]]
	})
	if len(terms) > 80 {
		terms = terms[:80]
	}
	return terms
}

func ApplyASRAliases(rawText string, domainTerms []string) (string, []ChangedTerm, []string) {
	domain := map[string]bool{}
	for _, term := range domainTerms {
		domain[term] = true
		domain[strings.ToLower(term)] = true
	}
	aliases := map[string][]string{
		"米尼哦":     {"MinIO"},
		"迷你欧":     {"MinIO"},
		"勾母":      {"GORM"},
		"够 m":     {"GORM"},
		"够M":      {"GORM"},
		"蓝 graph": {"LangGraph"},
		"狼 graph": {"LangGraph"},
		"Q温":      {"Qwen"},
		"Q问":      {"Qwen"},
		"提示词注入":   {"Prompt Injection"},
		"向量数据库":   {"Milvus", "pgvector"},
	}
	corrected := rawText
	var changed []ChangedTerm
	var warnings []string
	for from, targets := range aliases {
		if !strings.Contains(corrected, from) {
			continue
		}
		var available []string
		for _, target := range targets {
			if domain[target] || domain[strings.ToLower(target)] {
				available = append(available, target)
			}
		}
		if len(available) == 1 {
			corrected = strings.ReplaceAll(corrected, from, available[0])
			changed = append(changed, ChangedTerm{From: from, To: available[0], Reason: "matched domain term pronunciation candidate"})
		} else if len(available) > 1 {
			warnings = append(warnings, "“"+from+"”可能对应："+strings.Join(available, " / ")+"，请确认。")
		}
	}
	return corrected, changed, warnings
}

func extractASRTerms(text string) []string {
	var out []string
	patterns := []string{
		`\b[A-Z][A-Za-z0-9]*(?:[A-Z][a-z0-9]+)+\b`,
		`\b[A-Z]{2,}[A-Za-z0-9]*\b`,
		`\b[A-Za-z]+(?:API|SQL|DB|TTA|RAG|ASR|SSE|OCR)\b`,
		`[\p{Han}]{2,8}(?:锁|注入|续传|秒传|检索|向量|模型|网关|知识库|数据库)`,
	}
	for _, pattern := range patterns {
		re := regexp.MustCompile(pattern)
		out = append(out, re.FindAllString(text, -1)...)
	}
	return out
}

func cleanASRTerm(term string) string {
	term = strings.TrimSpace(term)
	term = strings.Trim(term, "`*_#[](){}，。:：；;、")
	return strings.Join(strings.Fields(term), " ")
}

func dedupe(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
