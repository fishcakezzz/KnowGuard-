package config

import (
	"bufio"
	"os"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr            string
	DatabaseURL         string
	RedisAddr           string
	RedisPassword       string
	DashScopeAPIKey     string
	DashScopeBaseURL    string
	QwenChatModel       string
	QwenEmbeddingModel  string
	EmbeddingDimensions int
	RequestTimeout      time.Duration
}

func Load() Config {
	loadDotEnv(".env")
	loadDotEnv(".env.example")
	return Config{
		HTTPAddr:            env("HTTP_ADDR", ":8766"),
		DatabaseURL:         env("DATABASE_URL", "postgres://knowguard:knowguard@localhost:5432/knowguard?sslmode=disable"),
		RedisAddr:           env("REDIS_ADDR", "localhost:6379"),
		RedisPassword:       env("REDIS_PASSWORD", ""),
		DashScopeAPIKey:     env("DASHSCOPE_API_KEY", ""),
		DashScopeBaseURL:    strings.TrimRight(env("DASHSCOPE_BASE_URL", "https://dashscope.aliyuncs.com/compatible-mode/v1"), "/"),
		QwenChatModel:       env("QWEN_CHAT_MODEL", "qwen-plus"),
		QwenEmbeddingModel:  env("QWEN_EMBEDDING_MODEL", "text-embedding-v4"),
		EmbeddingDimensions: 1024,
		RequestTimeout:      90 * time.Second,
	}
}

func env(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func loadDotEnv(path string) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		key := strings.TrimSpace(parts[0])
		value := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, value)
		}
	}
}
