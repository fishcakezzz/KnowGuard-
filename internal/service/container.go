package service

import (
	"knowguard-agent/internal/config"
	"knowguard-agent/internal/repository"

	"github.com/redis/go-redis/v9"
)

type Container struct {
	Config   config.Config
	Repo     *repository.Repository
	Redis    *redis.Client
	Qwen     *QwenClient
	Security *SecurityGateway
	Agent    *Agent
}

func NewContainer(cfg config.Config, repo *repository.Repository, redisClient *redis.Client) *Container {
	qwen := NewQwenClient(cfg)
	security := NewSecurityGateway()
	container := &Container{Config: cfg, Repo: repo, Redis: redisClient, Qwen: qwen, Security: security}
	container.Agent = NewAgent(cfg, repo, qwen, security)
	return container
}
