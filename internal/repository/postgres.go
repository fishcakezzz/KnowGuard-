package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

func OpenPostgres(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	return pgxpool.New(ctx, databaseURL)
}

func Migrate(ctx context.Context, pool *pgxpool.Pool, dimensions int) error {
	sql := fmt.Sprintf(`
create extension if not exists vector;

create table if not exists space (
  id text not null,
  user_id text not null,
  space_name text not null,
  description text default '',
  created_at timestamptz default now(),
  updated_at timestamptz default now(),
  primary key (user_id, id)
);

create table if not exists document (
  id bigserial primary key,
  user_id text not null,
  space_id text not null,
  file_name text not null,
  file_type text not null,
  object_key text not null,
  status text not null,
  chunk_count int not null default 0,
  created_at timestamptz default now(),
  updated_at timestamptz default now()
);

create table if not exists document_parent_chunk (
  id bigserial primary key,
  user_id text not null,
  space_id text not null,
  document_id bigint not null references document(id) on delete cascade,
  parent_index int not null,
  title_path text not null,
  content text not null,
  summary text default '',
  metadata jsonb not null default '{}'::jsonb,
  created_at timestamptz default now()
);

create table if not exists document_child_chunk (
  id bigserial primary key,
  parent_id bigint not null references document_parent_chunk(id) on delete cascade,
  user_id text not null,
  space_id text not null,
  document_id bigint not null references document(id) on delete cascade,
  child_index int not null,
  content text not null,
  token_count int not null,
  page_no int,
  section_title text default '',
  keywords text default '',
  metadata jsonb not null default '{}'::jsonb,
  embedding vector(%d),
  risk_level text default 'low',
  created_at timestamptz default now()
);

create table if not exists conversation (
  id bigserial primary key,
  user_id text not null,
  space_id text not null,
  title text not null,
  summary text default '',
  created_at timestamptz default now(),
  updated_at timestamptz default now()
);

create table if not exists message (
  id bigserial primary key,
  conversation_id bigint references conversation(id) on delete cascade,
  role text not null,
  content text not null,
  retrieved_chunks jsonb default '[]'::jsonb,
  created_at timestamptz default now()
);

create table if not exists tool_registry (
  tool_name text primary key,
  description text not null,
  param_schema jsonb not null default '{}'::jsonb,
  permission_scope text not null,
  enabled boolean not null default true,
  handler text not null,
  created_at timestamptz default now(),
  updated_at timestamptz default now()
);

create table if not exists trace_event (
  id bigserial primary key,
  trace_id text not null,
  user_id text not null,
  space_id text not null,
  stage text not null,
  duration_ms int not null default 0,
  status text not null,
  detail text default '',
  created_at timestamptz default now()
);

create index if not exists idx_document_scope on document(user_id, space_id);
create index if not exists idx_child_scope on document_child_chunk(user_id, space_id);
create index if not exists idx_trace_id on trace_event(trace_id);
create index if not exists idx_child_embedding on document_child_chunk using ivfflat (embedding vector_cosine_ops) with (lists = 100);
create index if not exists idx_child_keywords on document_child_chunk using gin (to_tsvector('simple', content || ' ' || coalesce(section_title, '') || ' ' || coalesce(keywords, '')));
`, dimensions)
	_, err := pool.Exec(ctx, sql)
	return err
}
