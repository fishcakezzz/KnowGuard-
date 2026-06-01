package httpapi

import (
	"embed"
	"encoding/json"
	"net/http"

	"knowguard-agent/internal/config"
	"knowguard-agent/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
)

//go:embed web/index.html
var webFS embed.FS

type Handler struct {
	cfg config.Config
	svc *service.Container
}

func NewRouter(cfg config.Config, svc *service.Container) *gin.Engine {
	router := gin.New()
	router.Use(gin.Recovery(), otelgin.Middleware("knowguard-go"))
	handler := &Handler{cfg: cfg, svc: svc}
	router.GET("/", handler.index)
	router.GET("/metrics", gin.WrapH(promhttp.Handler()))
	router.GET("/api/stats", handler.stats)
	router.GET("/api/documents", handler.documents)
	router.GET("/api/trace", handler.trace)
	router.POST("/api/ask", handler.ask)
	router.POST("/api/ask-stream", handler.askStream)
	router.POST("/api/create-space", handler.createSpace)
	router.POST("/api/ingest-upload", handler.ingestUpload)
	router.POST("/api/delete-document", handler.deleteDocument)
	router.POST("/api/transcribe", handler.transcribe)
	return router
}

func (h *Handler) index(c *gin.Context) {
	body, _ := webFS.ReadFile("web/index.html")
	c.Data(http.StatusOK, "text/html; charset=utf-8", body)
}

type askRequest struct {
	UserID         string `json:"user_id"`
	SpaceID        string `json:"space_id"`
	Question       string `json:"question"`
	TopK           int    `json:"top_k"`
	ConversationID int64  `json:"conversation_id"`
	AnswerMode     string `json:"answer_mode"`
}

func (h *Handler) ask(c *gin.Context) {
	var req askRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	normalizeAsk(&req)
	answer, err := h.svc.Agent.Ask(c.Request.Context(), req.UserID, req.SpaceID, req.Question, req.TopK, req.ConversationID, req.AnswerMode)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, answer)
}

func (h *Handler) askStream(c *gin.Context) {
	var req askRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	normalizeAsk(&req)
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "close")
	flusher, _ := c.Writer.(http.Flusher)
	for event := range h.svc.Agent.AskStream(c.Request.Context(), req.UserID, req.SpaceID, req.Question, req.TopK, req.ConversationID, req.AnswerMode) {
		if event.Err != nil {
			writeSSE(c, "error", gin.H{"event": "error", "error": event.Err.Error()})
			if flusher != nil {
				flusher.Flush()
			}
			return
		}
		switch event.Name {
		case "done":
			writeSSE(c, "done", gin.H{
				"event":                 "done",
				"answer":                event.Answer.Answer,
				"sources":               event.Answer.Sources,
				"blocked":               event.Answer.Blocked,
				"conversation_id":       event.Answer.ConversationID,
				"trace_id":              event.Answer.TraceID,
				"retrieval_status":      event.Answer.RetrievalStatus,
				"top_score":             event.Answer.TopScore,
				"relevance_gate_passed": event.Answer.RelevanceGatePassed,
				"no_answer_reason":      event.Answer.NoAnswerReason,
				"answer_mode":           event.Answer.AnswerMode,
			})
		default:
			writeSSE(c, event.Name, event.Data)
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
}

func (h *Handler) stats(c *gin.Context) {
	userID, spaceID := queryScope(c)
	stats, err := h.svc.Repo.Stats(c.Request.Context(), userID, spaceID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, stats)
}

func (h *Handler) documents(c *gin.Context) {
	userID, spaceID := queryScope(c)
	docs, err := h.svc.Repo.Documents(c.Request.Context(), userID, spaceID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"documents": docs})
}

func (h *Handler) trace(c *gin.Context) {
	userID, spaceID := queryScope(c)
	events, err := h.svc.Repo.TraceEvents(c.Request.Context(), userID, spaceID, c.Query("trace_id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"events": events})
}

func (h *Handler) createSpace(c *gin.Context) {
	var req struct {
		UserID      string `json:"user_id"`
		SpaceID     string `json:"space_id"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.UserID == "" {
		req.UserID = "demo-user"
	}
	if req.SpaceID == "" {
		req.SpaceID = "demo-space"
	}
	if req.Name == "" {
		req.Name = req.SpaceID
	}
	if err := h.svc.Repo.CreateSpace(c.Request.Context(), req.UserID, req.SpaceID, req.Name, req.Description); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "space_id": req.SpaceID})
}

func (h *Handler) ingestUpload(c *gin.Context) {
	var req struct {
		UserID  string `json:"user_id"`
		SpaceID string `json:"space_id"`
		Files   []struct {
			Name    string `json:"name"`
			Content string `json:"content"`
		} `json:"files"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.UserID == "" {
		req.UserID = "demo-user"
	}
	if req.SpaceID == "" {
		req.SpaceID = "demo-space"
	}
	_ = h.svc.Repo.CreateSpace(c.Request.Context(), req.UserID, req.SpaceID, req.SpaceID, "Created by web upload")
	var imported []gin.H
	for _, file := range req.Files {
		parents, fileType, err := service.ParseUploadedDocument(file.Name, file.Content)
		if err != nil {
			imported = append(imported, gin.H{"name": file.Name, "skipped": true, "reason": err.Error()})
			continue
		}
		children := service.SplitChildren(parents, 900)
		if len(children) == 0 {
			imported = append(imported, gin.H{"name": file.Name, "skipped": true, "reason": "no extractable text chunks"})
			continue
		}
		for i := range children {
			decision := h.svc.Security.Inspect(children[i].Content, "document")
			children[i].RiskLevel = decision.RiskLevel
			embedding, err := h.svc.Qwen.Embed(c.Request.Context(), children[i].Content+" "+children[i].SectionTitle+" "+file.Name)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			children[i].Embedding = embedding
		}
		id, err := h.svc.Repo.AddDocument(c.Request.Context(), req.UserID, req.SpaceID, file.Name, fileType, file.Name, parents, children)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		imported = append(imported, gin.H{"name": file.Name, "document_id": id})
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "imported": imported})
}

func (h *Handler) deleteDocument(c *gin.Context) {
	var req struct {
		UserID     string `json:"user_id"`
		SpaceID    string `json:"space_id"`
		DocumentID int64  `json:"document_id"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.UserID == "" {
		req.UserID = "demo-user"
	}
	if req.SpaceID == "" {
		req.SpaceID = "demo-space"
	}
	ok, err := h.svc.Repo.DeleteDocument(c.Request.Context(), req.UserID, req.SpaceID, req.DocumentID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": ok, "document_id": req.DocumentID})
}

func (h *Handler) transcribe(c *gin.Context) {
	var req struct {
		UserID  string `json:"user_id"`
		SpaceID string `json:"space_id"`
		RawText string `json:"raw_text"`
		Text    string `json:"text"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.UserID == "" {
		req.UserID = "demo-user"
	}
	if req.SpaceID == "" {
		req.SpaceID = "demo-space"
	}
	raw := req.RawText
	if raw == "" {
		raw = req.Text
	}
	result := service.CorrectTranscript(c.Request.Context(), h.svc.Repo, h.svc.Qwen, req.UserID, req.SpaceID, raw)
	c.JSON(http.StatusOK, result)
}

func writeSSE(c *gin.Context, name string, payload any) {
	raw, _ := json.Marshal(payload)
	_, _ = c.Writer.WriteString("event: " + name + "\n")
	_, _ = c.Writer.WriteString("data: " + string(raw) + "\n\n")
}

func normalizeAsk(req *askRequest) {
	if req.UserID == "" {
		req.UserID = "demo-user"
	}
	if req.SpaceID == "" {
		req.SpaceID = "demo-space"
	}
	if req.TopK <= 0 {
		req.TopK = 5
	}
	if req.AnswerMode != "hybrid" {
		req.AnswerMode = "strict_rag"
	}
}

func queryScope(c *gin.Context) (string, string) {
	userID := c.DefaultQuery("user_id", "demo-user")
	spaceID := c.DefaultQuery("space_id", "demo-space")
	return userID, spaceID
}
