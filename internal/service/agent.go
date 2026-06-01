package service

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"knowguard-agent/internal/config"
	"knowguard-agent/internal/model"
	"knowguard-agent/internal/repository"

	"github.com/google/uuid"
)

type Agent struct {
	cfg      config.Config
	repo     *repository.Repository
	qwen     *QwenClient
	security *SecurityGateway
}

func NewAgent(cfg config.Config, repo *repository.Repository, qwen *QwenClient, security *SecurityGateway) *Agent {
	return &Agent{cfg: cfg, repo: repo, qwen: qwen, security: security}
}

func (a *Agent) Ask(ctx context.Context, userID, spaceID, question string, topK int, conversationID int64, answerMode string) (model.AgentAnswer, error) {
	var answer model.AgentAnswer
	for event := range a.AskStream(ctx, userID, spaceID, question, topK, conversationID, answerMode) {
		if event.Err != nil {
			return answer, event.Err
		}
		if event.Name == "done" {
			answer = event.Answer
		}
	}
	return answer, nil
}

type StreamEvent struct {
	Name   string
	Data   map[string]any
	Answer model.AgentAnswer
	Err    error
}

func (a *Agent) AskStream(ctx context.Context, userID, spaceID, question string, topK int, conversationID int64, answerMode string) <-chan StreamEvent {
	out := make(chan StreamEvent)
	go func() {
		defer close(out)
		answerMode = normalizeAnswerMode(answerMode)
		traceID := uuid.NewString()
		convID, err := a.repo.EnsureConversation(ctx, userID, spaceID, conversationID, question)
		if err != nil {
			out <- StreamEvent{Err: err}
			return
		}
		_ = a.repo.AddMessage(ctx, convID, "user", question, nil)
		out <- StreamEvent{Name: "meta", Data: map[string]any{"event": "meta", "conversation_id": convID, "trace_id": traceID}}

		start := time.Now()
		decision := a.security.Inspect(question, "input")
		a.trace(ctx, traceID, userID, spaceID, "security.input", start, status(decision), decision.Reason)
		if !decision.Allowed {
			text := "请求已被 Prompt Security Gateway 拦截。"
			_ = a.repo.AddMessage(ctx, convID, "assistant", text, nil)
			out <- StreamEvent{Name: "blocked", Data: map[string]any{"event": "blocked", "answer": text, "reason": decision.Reason}}
			out <- StreamEvent{Name: "done", Answer: model.AgentAnswer{Answer: text, Blocked: true, Reason: decision.Reason, ConversationID: convID, TraceID: traceID, AnswerMode: answerMode}}
			return
		}

		summary, _ := a.repo.ConversationSummary(ctx, convID)
		recent, _ := a.repo.RecentMessages(ctx, convID, 6)
		start = time.Now()
		retrievalQuery := a.qwen.RewriteQuery(ctx, question, summary, recent)
		a.trace(ctx, traceID, userID, spaceID, "query.rewrite", start, "ok", retrievalQuery)
		out <- StreamEvent{Name: "status", Data: map[string]any{"event": "status", "stage": "query.rewrite", "message": "Query rewritten"}}

		if isStatsQuestion(question) {
			start = time.Now()
			stats, err := a.repo.Stats(ctx, userID, spaceID)
			if err != nil {
				out <- StreamEvent{Err: err}
				return
			}
			a.trace(ctx, traceID, userID, spaceID, "tool.knowledge_stats", start, "ok", "structured query")
			text := fmt.Sprintf("%v", stats)
			_ = a.repo.AddMessage(ctx, convID, "assistant", text, nil)
			out <- StreamEvent{Name: "answer_delta", Data: map[string]any{"event": "answer_delta", "delta": text}}
			out <- StreamEvent{Name: "done", Answer: model.AgentAnswer{Answer: text, ConversationID: convID, TraceID: traceID, RetrievalStatus: "grounded", RelevanceGatePassed: true, AnswerMode: answerMode}}
			return
		}

		start = time.Now()
		embedding, err := a.qwen.Embed(ctx, retrievalQuery)
		if err != nil {
			out <- StreamEvent{Err: err}
			return
		}
		rows, err := a.repo.Retrieve(ctx, userID, spaceID, retrievalQuery, embedding, topK)
		if err != nil {
			out <- StreamEvent{Err: err}
			return
		}
		sources := a.rowsToSources(rows, retrievalQuery)
		gate := evaluateRetrievalRelevance(question, retrievalQuery, sources)
		a.trace(ctx, traceID, userID, spaceID, "tool.document_retrieve", start, "ok", fmt.Sprintf("sources=%d top_score=%.4f status=%s", len(sources), gate.TopScore, gate.Status))
		a.trace(ctx, traceID, userID, spaceID, "retrieval.relevance_gate", time.Now(), gateTraceStatus(gate), gate.TraceDetail())
		out <- StreamEvent{Name: "retrieval", Data: gate.EventData(answerMode)}
		if gate.Passed {
			out <- StreamEvent{Name: "sources", Data: map[string]any{"event": "sources", "sources": sources, "retrieval_status": gate.Status, "top_score": gate.TopScore, "relevance_gate_passed": gate.Passed, "answer_mode": answerMode}}
		} else {
			out <- StreamEvent{Name: "sources", Data: map[string]any{"event": "sources", "sources": markSourcesNotRelevant(sources), "retrieval_status": gate.Status, "top_score": gate.TopScore, "relevance_gate_passed": gate.Passed, "no_answer_reason": gate.Reason, "answer_mode": answerMode}}
		}

		if !gate.Passed && answerMode == "strict_rag" {
			text := strictNoAnswer(question, gate)
			_ = a.repo.AddMessage(ctx, convID, "assistant", text, nil)
			out <- StreamEvent{Name: "answer_delta", Data: map[string]any{"event": "answer_delta", "delta": text}}
			out <- StreamEvent{Name: "done", Answer: model.AgentAnswer{Answer: text, Sources: nil, ConversationID: convID, TraceID: traceID, RetrievalStatus: gate.Status, TopScore: gate.TopScore, RelevanceGatePassed: false, NoAnswerReason: gate.Reason, AnswerMode: answerMode}}
			return
		}

		if !gate.Passed && answerMode == "hybrid" {
			text := hybridPrefix(gate)
			if a.qwen.Enabled() {
				deltas, errs := a.qwen.ChatStream(ctx, a.qwen.HybridGeneralMessages(question), 900, 0.2)
				var general strings.Builder
				for delta := range deltas {
					general.WriteString(delta)
				}
				if err := <-errs; err != nil {
					out <- StreamEvent{Err: err}
					return
				}
				text += "\n\n## 通用参考，不来自知识库\n" + strings.TrimSpace(general.String())
			} else {
				text += "\n\n## 通用参考，不来自知识库\n当前未启用大模型通用回答，因此只返回知识库未命中提示。"
			}
			annotated := markSourcesNotRelevant(sources)
			_ = a.repo.AddMessage(ctx, convID, "assistant", text, annotated)
			out <- StreamEvent{Name: "answer_delta", Data: map[string]any{"event": "answer_delta", "delta": text}}
			out <- StreamEvent{Name: "done", Answer: model.AgentAnswer{Answer: text, Sources: annotated, ConversationID: convID, TraceID: traceID, RetrievalStatus: gate.Status, TopScore: gate.TopScore, RelevanceGatePassed: false, NoAnswerReason: gate.Reason, AnswerMode: answerMode}}
			return
		}

		start = time.Now()
		messages := a.qwen.AnswerMessages(question, retrievalQuery, summary, recent, sources)
		var answer strings.Builder
		if a.qwen.Enabled() {
			deltas, errs := a.qwen.ChatStream(ctx, messages, 1800, 0.2)
			for delta := range deltas {
				answer.WriteString(delta)
				out <- StreamEvent{Name: "answer_delta", Data: map[string]any{"event": "answer_delta", "delta": delta}}
			}
			if err := <-errs; err != nil {
				out <- StreamEvent{Err: err}
				return
			}
		} else {
			text := localAnswer(question, sources)
			answer.WriteString(text)
			out <- StreamEvent{Name: "answer_delta", Data: map[string]any{"event": "answer_delta", "delta": text}}
		}
		a.trace(ctx, traceID, userID, spaceID, "llm.generate", start, "ok", "streaming=true")
		final := answer.String()
		outputDecision := a.security.Inspect(final, "output")
		a.trace(ctx, traceID, userID, spaceID, "security.output", time.Now(), status(outputDecision), outputDecision.Reason)
		blocked := false
		if !outputDecision.Allowed {
			blocked = true
			final = "模型输出触发 Prompt Security Gateway，已阻断。本轮可重新提问或缩小检索范围。"
			out <- StreamEvent{Name: "blocked", Data: map[string]any{"event": "blocked", "answer": final, "reason": outputDecision.Reason}}
		}
		_ = a.repo.AddMessage(ctx, convID, "assistant", final, sources)
		out <- StreamEvent{Name: "done", Answer: model.AgentAnswer{Answer: final, Sources: sources, Blocked: blocked, ConversationID: convID, TraceID: traceID, RetrievalStatus: gate.Status, TopScore: gate.TopScore, RelevanceGatePassed: gate.Passed, AnswerMode: answerMode}}
	}()
	return out
}

func (a *Agent) rowsToSources(rows []model.ChunkRow, query string) []model.Source {
	var out []model.Source
	for _, row := range rows {
		decision := a.security.Inspect(row.Content, "retrieved_document")
		if !decision.Allowed {
			continue
		}
		out = append(out, model.Source{
			DocumentID: row.DocumentID, DocumentName: row.DocumentName, ChildID: row.ID, ParentID: row.ParentID,
			SectionTitle: row.SectionTitle, ChildIndex: row.ChildIndex, Snippet: snippet(row.Content, 1200), Score: row.Score,
			Metadata: map[string]string{"risk_level": decision.RiskLevel},
		})
	}
	return out
}

func (a *Agent) trace(ctx context.Context, traceID, userID, spaceID, stage string, started time.Time, status, detail string) {
	a.repo.RecordTrace(ctx, traceID, userID, spaceID, stage, time.Since(started).Milliseconds(), status, detail)
}

func status(decision SecurityDecision) string {
	if !decision.Allowed {
		return "blocked"
	}
	return decision.RiskLevel
}

type relevanceGate struct {
	Status       string
	TopScore     float64
	Passed       bool
	Reason       string
	OverlapTerms []string
	Topics       []string
}

func normalizeAnswerMode(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), "hybrid") {
		return "hybrid"
	}
	return "strict_rag"
}

func evaluateRetrievalRelevance(question, retrievalQuery string, sources []model.Source) relevanceGate {
	gate := relevanceGate{Status: "grounded", Passed: true}
	if len(sources) == 0 {
		gate.Status = "no_context"
		gate.Passed = false
		gate.Reason = "no valid chunks returned"
		return gate
	}
	gate.TopScore = sources[0].Score
	queryTerms := relevanceTerms(question + " " + retrievalQuery)
	sourceTerms := map[string]bool{}
	for _, source := range sources {
		for term := range relevanceTerms(source.DocumentName + " " + source.SectionTitle + " " + source.Snippet) {
			sourceTerms[term] = true
		}
	}
	for term := range queryTerms {
		if sourceTerms[term] {
			gate.OverlapTerms = append(gate.OverlapTerms, term)
		}
	}
	sort.Strings(gate.OverlapTerms)
	gate.Topics = summarizeSourceTopics(sources)

	if gate.TopScore < 0.18 {
		gate.Status = "irrelevant"
		gate.Passed = false
		gate.Reason = "top score below relevance threshold"
		return gate
	}
	if len(queryTerms) >= 2 && len(gate.OverlapTerms) == 0 && gate.TopScore < 0.72 {
		gate.Status = "irrelevant"
		gate.Passed = false
		gate.Reason = "retrieved chunks have no meaningful term overlap with the question"
		return gate
	}
	if len(queryTerms) >= 4 && float64(len(gate.OverlapTerms))/float64(len(queryTerms)) < 0.08 && gate.TopScore < 0.58 {
		gate.Status = "irrelevant"
		gate.Passed = false
		gate.Reason = "retrieved chunks appear off-topic for the question"
		return gate
	}
	return gate
}

func relevanceTerms(text string) map[string]bool {
	terms := map[string]bool{}
	lower := strings.ToLower(text)
	for _, match := range regexp.MustCompile(`[a-z0-9_+#.-]{2,}`).FindAllString(lower, -1) {
		if !isStopTerm(match) {
			terms[match] = true
		}
	}
	var han []rune
	flushHan := func() {
		if len(han) >= 2 {
			if len(han) <= 6 {
				term := string(han)
				if !isStopTerm(term) {
					terms[term] = true
				}
			}
			for i := 0; i+1 < len(han); i++ {
				term := string(han[i : i+2])
				if !isStopTerm(term) {
					terms[term] = true
				}
			}
		}
		han = nil
	}
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			han = append(han, r)
			continue
		}
		flushHan()
	}
	flushHan()
	return terms
}

func isStopTerm(term string) bool {
	stops := map[string]bool{
		"什么": true, "怎么": true, "如何": true, "区别": true, "不同": true, "主要": true, "内容": true,
		"这个": true, "那个": true, "一下": true, "请问": true, "请你": true, "我们": true, "当前": true,
		"the": true, "and": true, "for": true, "with": true, "from": true, "this": true, "that": true,
	}
	return stops[term]
}

func summarizeSourceTopics(sources []model.Source) []string {
	seen := map[string]bool{}
	var topics []string
	for _, source := range sources {
		topic := strings.TrimSpace(source.DocumentName)
		if source.SectionTitle != "" && source.SectionTitle != source.DocumentName {
			topic += " / " + source.SectionTitle
		}
		if topic != "" && !seen[topic] {
			seen[topic] = true
			topics = append(topics, topic)
		}
		if len(topics) >= 3 {
			break
		}
	}
	return topics
}

func (g relevanceGate) EventData(answerMode string) map[string]any {
	return map[string]any{
		"event":                 "retrieval",
		"retrieval_status":      g.Status,
		"top_score":             g.TopScore,
		"relevance_gate_passed": g.Passed,
		"no_answer_reason":      g.Reason,
		"answer_mode":           answerMode,
		"topics":                g.Topics,
		"overlap_terms":         g.OverlapTerms,
	}
}

func (g relevanceGate) TraceDetail() string {
	return fmt.Sprintf("retrieval_status=%s top_score=%.4f passed=%t reason=%s topics=%s overlap=%s", g.Status, g.TopScore, g.Passed, g.Reason, strings.Join(g.Topics, " | "), strings.Join(g.OverlapTerms, ", "))
}

func gateTraceStatus(g relevanceGate) string {
	if g.Passed {
		return "ok"
	}
	return "blocked"
}

func strictNoAnswer(question string, gate relevanceGate) string {
	topicText := "没有有效资料"
	if len(gate.Topics) > 0 {
		topicText = strings.Join(gate.Topics, "；")
	}
	if gate.Status == "no_context" {
		return "当前知识库没有检索到可用于回答该问题的资料。\n\n因此我不能基于当前知识库回答。你可以上传相关资料，或切换到 Hybrid 模式使用通用知识参考。"
	}
	return fmt.Sprintf("当前知识库没有检索到与“%s”相关的可靠资料。\n\n已检索到的内容主要来自：%s。这些资料与当前问题不匹配，因此在 Strict RAG 模式下我不能基于当前知识库回答。\n\n你可以上传相关资料，或切换到 Hybrid 模式获取“通用参考，不来自知识库”的回答。", question, topicText)
}

func hybridPrefix(gate relevanceGate) string {
	if gate.Status == "no_context" {
		return "当前知识库没有检索到可用于回答该问题的资料。"
	}
	topicText := "检索结果"
	if len(gate.Topics) > 0 {
		topicText = strings.Join(gate.Topics, "；")
	}
	return "当前知识库没有检索到可支持该问题的相关资料。已检索到的内容主要是：" + topicText + "，不支持当前问题。"
}

func markSourcesNotRelevant(sources []model.Source) []model.Source {
	out := make([]model.Source, len(sources))
	copy(out, sources)
	for i := range out {
		if out[i].Metadata == nil {
			out[i].Metadata = map[string]string{}
		}
		out[i].Metadata["relevance"] = "not_relevant"
		out[i].Metadata["supports_question"] = "false"
	}
	return out
}

func isStatsQuestion(question string) bool {
	for _, marker := range []string{"统计", "多少文档", "文档数量", "chunk数量", "知识库状态", "stats", "count"} {
		if strings.Contains(strings.ToLower(question), strings.ToLower(marker)) {
			return true
		}
	}
	return false
}

func localAnswer(question string, sources []model.Source) string {
	var lines []string
	lines = append(lines, "问题："+question, "", "基于当前知识空间中检索到的资料：")
	for i, source := range sources {
		lines = append(lines, fmt.Sprintf("%d. %s", i+1, source.Snippet))
	}
	return strings.Join(lines, "\n")
}

func snippet(text string, width int) string {
	runes := []rune(strings.ReplaceAll(text, "\n", " "))
	if len(runes) <= width {
		return string(runes)
	}
	return string(runes[:width])
}
