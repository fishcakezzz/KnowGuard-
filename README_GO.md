# KnowGuard Go/Gin Backend

This is the Go/Gin implementation aligned with the project document stack:

- Go + Gin
- PostgreSQL + pgvector
- Redis
- OpenTelemetry
- Prometheus
- Docker
- DashScope/Qwen chat API
- DashScope/Qwen embedding API

## Run Locally

```powershell
docker compose up -d postgres redis prometheus

$env:DATABASE_URL="postgres://knowguard:knowguard@localhost:5432/knowguard?sslmode=disable"
$env:REDIS_ADDR="localhost:6379"
$env:DASHSCOPE_API_KEY="your DashScope key"
$env:QWEN_CHAT_MODEL="qwen-plus"
$env:QWEN_EMBEDDING_MODEL="text-embedding-v4"

go run ./cmd/knowguard-server
```

Open:

```text
http://127.0.0.1:8766
```

Prometheus metrics:

```text
http://127.0.0.1:8766/metrics
```

## Docker

```powershell
docker compose up --build
```

The Go server exposes these web-facing APIs:

- `POST /api/ask`
- `POST /api/ask-stream`
- `POST /api/ingest-upload`
- `POST /api/delete-document`
- `GET /api/stats`
- `GET /api/documents`
- `GET /api/trace`
