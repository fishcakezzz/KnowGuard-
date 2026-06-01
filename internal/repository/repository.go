package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"knowguard-agent/internal/model"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) AssertSpace(ctx context.Context, userID, spaceID string) error {
	var id string
	err := r.pool.QueryRow(ctx, "select id from space where user_id=$1 and id=$2", userID, spaceID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("space %q does not belong to user %q", spaceID, userID)
	}
	return err
}

func (r *Repository) CreateSpace(ctx context.Context, userID, spaceID, name, description string) error {
	_, err := r.pool.Exec(ctx, `
insert into space(id, user_id, space_name, description)
values($1,$2,$3,$4)
on conflict(user_id, id) do update set space_name=excluded.space_name, description=excluded.description, updated_at=now()
`, spaceID, userID, name, description)
	return err
}

func (r *Repository) Stats(ctx context.Context, userID, spaceID string) (map[string]int64, error) {
	var docs, chunks int64
	if err := r.pool.QueryRow(ctx, "select count(*) from document where user_id=$1 and space_id=$2", userID, spaceID).Scan(&docs); err != nil {
		return nil, err
	}
	if err := r.pool.QueryRow(ctx, "select count(*) from document_child_chunk where user_id=$1 and space_id=$2", userID, spaceID).Scan(&chunks); err != nil {
		return nil, err
	}
	return map[string]int64{"documents": docs, "child_chunks": chunks}, nil
}

func (r *Repository) Documents(ctx context.Context, userID, spaceID string) ([]map[string]any, error) {
	rows, err := r.pool.Query(ctx, `
select id, file_name, status, chunk_count, created_at
from document where user_id=$1 and space_id=$2
order by id desc limit 80`, userID, spaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var id, chunkCount int64
		var fileName, status string
		var createdAt time.Time
		if err := rows.Scan(&id, &fileName, &status, &chunkCount, &createdAt); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"id": id, "file_name": fileName, "status": status, "chunk_count": chunkCount, "created_at": createdAt})
	}
	return out, rows.Err()
}

func (r *Repository) DomainTermTexts(ctx context.Context, userID, spaceID string) ([]string, error) {
	rows, err := r.pool.Query(ctx, `
select file_name as text from document where user_id=$1 and space_id=$2 and status='READY'
union all
select title_path as text from document_parent_chunk where user_id=$1 and space_id=$2
union all
select section_title || ' ' || keywords || ' ' || left(content, 900) as text from document_child_chunk where user_id=$1 and space_id=$2
limit 1600`, userID, spaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return nil, err
		}
		out = append(out, text)
	}
	return out, rows.Err()
}

func (r *Repository) Retrieve(ctx context.Context, userID, spaceID, query string, embedding []float64, topK int) ([]model.ChunkRow, error) {
	vector := formatVector(embedding)
	rows, err := r.pool.Query(ctx, `
select c.id, c.parent_id, c.document_id, d.file_name, c.child_index, c.content, c.section_title,
       c.metadata::text, c.risk_level, p.summary,
       (1 - (c.embedding <=> $4::vector)) as score
from document_child_chunk c
join document d on d.id=c.document_id
join document_parent_chunk p on p.id=c.parent_id
where c.user_id=$1 and c.space_id=$2 and d.status='READY' and c.embedding is not null
order by c.embedding <=> $4::vector
limit $3`, userID, spaceID, topK, vector)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var dense []model.ChunkRow
	for rows.Next() {
		var item model.ChunkRow
		if err := rows.Scan(&item.ID, &item.ParentID, &item.DocumentID, &item.DocumentName, &item.ChildIndex, &item.Content, &item.SectionTitle, &item.Metadata, &item.RiskLevel, &item.ParentSummary, &item.Score); err != nil {
			return nil, err
		}
		dense = append(dense, item)
	}
	if len(dense) > 0 {
		return dense, rows.Err()
	}
	return r.retrieveKeyword(ctx, userID, spaceID, query, topK)
}

func (r *Repository) retrieveKeyword(ctx context.Context, userID, spaceID, query string, topK int) ([]model.ChunkRow, error) {
	rows, err := r.pool.Query(ctx, `
select c.id, c.parent_id, c.document_id, d.file_name, c.child_index, c.content, c.section_title,
       c.metadata::text, c.risk_level, p.summary,
       ts_rank(to_tsvector('simple', c.content || ' ' || coalesce(c.section_title,'') || ' ' || coalesce(c.keywords,'')), plainto_tsquery('simple', $4)) as score
from document_child_chunk c
join document d on d.id=c.document_id
join document_parent_chunk p on p.id=c.parent_id
where c.user_id=$1 and c.space_id=$2 and d.status='READY'
order by score desc, c.id asc
limit $3`, userID, spaceID, topK, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.ChunkRow
	for rows.Next() {
		var item model.ChunkRow
		if err := rows.Scan(&item.ID, &item.ParentID, &item.DocumentID, &item.DocumentName, &item.ChildIndex, &item.Content, &item.SectionTitle, &item.Metadata, &item.RiskLevel, &item.ParentSummary, &item.Score); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) AddDocument(ctx context.Context, userID, spaceID, fileName, fileType, objectKey string, parents []ParentChunk, children []ChildChunk) (int64, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var documentID int64
	err = tx.QueryRow(ctx, `
insert into document(user_id, space_id, file_name, file_type, object_key, status, chunk_count)
values($1,$2,$3,$4,$5,'READY',$6) returning id
`, userID, spaceID, fileName, fileType, objectKey, len(children)).Scan(&documentID)
	if err != nil {
		return 0, err
	}
	parentIDs := make([]int64, len(parents))
	for i, parent := range parents {
		meta, _ := json.Marshal(parent.Metadata)
		err = tx.QueryRow(ctx, `
insert into document_parent_chunk(user_id, space_id, document_id, parent_index, title_path, content, summary, metadata)
values($1,$2,$3,$4,$5,$6,$7,$8) returning id
`, userID, spaceID, documentID, i, parent.TitlePath, parent.Content, firstN(parent.Content, 180), meta).Scan(&parentIDs[i])
		if err != nil {
			return 0, err
		}
	}
	for i, child := range children {
		meta, _ := json.Marshal(child.Metadata)
		_, err = tx.Exec(ctx, `
insert into document_child_chunk(parent_id, user_id, space_id, document_id, child_index, content, token_count, section_title, keywords, metadata, embedding, risk_level)
values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::vector,$12)
`, parentIDs[child.ParentIndex], userID, spaceID, documentID, i, child.Content, len([]rune(child.Content)), child.SectionTitle, strings.Join(extractTerms(child.Content), " "), meta, formatVector(child.Embedding), child.RiskLevel)
		if err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return documentID, nil
}

func (r *Repository) DeleteDocument(ctx context.Context, userID, spaceID string, documentID int64) (bool, error) {
	tag, err := r.pool.Exec(ctx, "delete from document where id=$1 and user_id=$2 and space_id=$3", documentID, userID, spaceID)
	return tag.RowsAffected() > 0, err
}

func (r *Repository) EnsureConversation(ctx context.Context, userID, spaceID string, conversationID int64, title string) (int64, error) {
	if conversationID > 0 {
		var id int64
		err := r.pool.QueryRow(ctx, "select id from conversation where id=$1 and user_id=$2 and space_id=$3", conversationID, userID, spaceID).Scan(&id)
		if err == nil {
			return id, nil
		}
	}
	var id int64
	err := r.pool.QueryRow(ctx, "insert into conversation(user_id, space_id, title) values($1,$2,$3) returning id", userID, spaceID, firstN(title, 80)).Scan(&id)
	return id, err
}

func (r *Repository) AddMessage(ctx context.Context, conversationID int64, role, content string, retrieved any) error {
	raw, _ := json.Marshal(retrieved)
	_, err := r.pool.Exec(ctx, `
insert into message(conversation_id, role, content, retrieved_chunks) values($1,$2,$3,$4);
update conversation set updated_at=now() where id=$1`, conversationID, role, content, raw)
	return err
}

func (r *Repository) RecentMessages(ctx context.Context, conversationID int64, limit int) ([]map[string]string, error) {
	rows, err := r.pool.Query(ctx, "select role, content from message where conversation_id=$1 order by id desc limit $2", conversationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var reversed []map[string]string
	for rows.Next() {
		var role, content string
		if err := rows.Scan(&role, &content); err != nil {
			return nil, err
		}
		reversed = append(reversed, map[string]string{"role": role, "content": content})
	}
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	return reversed, rows.Err()
}

func (r *Repository) ConversationSummary(ctx context.Context, conversationID int64) (string, error) {
	var summary string
	err := r.pool.QueryRow(ctx, "select coalesce(summary,'') from conversation where id=$1", conversationID).Scan(&summary)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return summary, err
}

func (r *Repository) RecordTrace(ctx context.Context, traceID, userID, spaceID, stage string, durationMS int64, status, detail string) {
	_, _ = r.pool.Exec(ctx, `
insert into trace_event(trace_id, user_id, space_id, stage, duration_ms, status, detail)
values($1,$2,$3,$4,$5,$6,$7)`, traceID, userID, spaceID, stage, durationMS, status, firstN(detail, 1000))
}

func (r *Repository) TraceEvents(ctx context.Context, userID, spaceID, traceID string) ([]model.TraceEvent, error) {
	rows, err := r.pool.Query(ctx, `
select stage, duration_ms, status, detail, created_at
from trace_event where user_id=$1 and space_id=$2 and trace_id=$3 order by id`, userID, spaceID, traceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.TraceEvent
	for rows.Next() {
		var item model.TraceEvent
		if err := rows.Scan(&item.Stage, &item.DurationMS, &item.Status, &item.Detail, &item.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

type ParentChunk struct {
	TitlePath string
	Content   string
	Metadata  map[string]any
}

type ChildChunk struct {
	ParentIndex  int
	Content      string
	SectionTitle string
	Metadata     map[string]any
	Embedding    []float64
	RiskLevel    string
}

func formatVector(values []float64) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = fmt.Sprintf("%.8f", value)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func firstN(value string, n int) string {
	runes := []rune(value)
	if len(runes) <= n {
		return value
	}
	return string(runes[:n])
}

func extractTerms(text string) []string {
	var terms []string
	var buf []rune
	flush := func() {
		if len(buf) >= 2 {
			terms = append(terms, strings.ToLower(string(buf)))
		}
		buf = nil
	}
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			buf = append(buf, r)
			continue
		}
		flush()
	}
	flush()
	return terms
}
