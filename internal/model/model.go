package model

import "time"

type Source struct {
	DocumentID   int64             `json:"document_id"`
	DocumentName string            `json:"document_name"`
	ChildID      int64             `json:"child_id"`
	ParentID     int64             `json:"parent_id"`
	SectionTitle string            `json:"section_title"`
	ChildIndex   int               `json:"child_index"`
	Snippet      string            `json:"snippet"`
	Score        float64           `json:"score"`
	Metadata     map[string]string `json:"metadata"`
}

type TraceEvent struct {
	Stage      string    `json:"stage"`
	DurationMS int64     `json:"duration_ms"`
	Status     string    `json:"status"`
	Detail     string    `json:"detail"`
	CreatedAt  time.Time `json:"created_at"`
}

type AgentAnswer struct {
	Answer              string   `json:"answer"`
	Sources             []Source `json:"sources"`
	Blocked             bool     `json:"blocked"`
	Reason              string   `json:"reason,omitempty"`
	ConversationID      int64    `json:"conversation_id,omitempty"`
	TraceID             string   `json:"trace_id,omitempty"`
	RetrievalStatus     string   `json:"retrieval_status,omitempty"`
	TopScore            float64  `json:"top_score,omitempty"`
	RelevanceGatePassed bool     `json:"relevance_gate_passed"`
	NoAnswerReason      string   `json:"no_answer_reason,omitempty"`
	AnswerMode          string   `json:"answer_mode,omitempty"`
}

type ChunkRow struct {
	ID            int64
	ParentID      int64
	DocumentID    int64
	DocumentName  string
	ChildIndex    int
	Content       string
	SectionTitle  string
	Metadata      string
	RiskLevel     string
	ParentSummary string
	Score         float64
}
