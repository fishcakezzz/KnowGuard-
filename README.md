# KnowGuard RAG Agent

KnowGuard is now maintained as a Go/Gin RAG Agent backend with a built-in web console.

The current implementation follows the project stack:

- Go + Gin
- PostgreSQL + pgvector
- Redis
- OpenTelemetry
- Prometheus
- Docker / Docker Compose
- DashScope Qwen chat API
- DashScope Qwen embedding API
- SSE streaming chat
- Prompt Security Gateway
- Knowledge Base upload, retrieval, sources, trace, and document deletion
- Context-aware ASR transcript correction for voice input

## Run Locally

Start infrastructure:

```powershell
docker compose up -d postgres redis prometheus
```

Set environment variables:

```powershell
$env:DATABASE_URL="postgres://knowguard:knowguard@localhost:5432/knowguard?sslmode=disable"
$env:REDIS_ADDR="localhost:6379"
$env:DASHSCOPE_API_KEY="your DashScope API key"
$env:QWEN_CHAT_MODEL="qwen-plus"
$env:QWEN_EMBEDDING_MODEL="text-embedding-v4"
```

Run the Go/Gin server:

```powershell
go run ./cmd/knowguard-server
```

Open the web console:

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

## API

- `GET /`
- `GET /metrics`
- `GET /api/stats`
- `GET /api/documents`
- `GET /api/trace`
- `POST /api/create-space`
- `POST /api/ingest-upload`
- `POST /api/delete-document`
- `POST /api/ask`
- `POST /api/ask-stream`
- `POST /api/transcribe`

## Model Configuration

KnowGuard uses Alibaba Cloud DashScope OpenAI-compatible APIs.

Default base URL:

```text
https://dashscope.aliyuncs.com/compatible-mode/v1
```

Environment variables:

```powershell
$env:DASHSCOPE_API_KEY="your DashScope API key"
$env:DASHSCOPE_BASE_URL="https://dashscope.aliyuncs.com/compatible-mode/v1"
$env:QWEN_CHAT_MODEL="qwen-plus"
$env:QWEN_EMBEDDING_MODEL="text-embedding-v4"
```

Embedding calls use the OpenAI-compatible embeddings endpoint:

```text
POST https://dashscope.aliyuncs.com/compatible-mode/v1/embeddings
```

## Voice Input

The web console supports browser voice recognition plus a backend transcript correction layer:

- domain terms are extracted from the current knowledge base
- common ASR aliases such as `米尼哦 -> MinIO` and `Q温 -> Qwen` can be corrected
- uncertain candidates return warnings for user confirmation
- corrected text is inserted into the input box but is not sent automatically
- final Send still goes through the normal `/api/ask-stream` RAG Agent chain

## Notes

Use the Go/Gin server as the only supported runtime for this project.
