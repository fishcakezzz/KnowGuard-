package repository

import "github.com/redis/go-redis/v9"

func OpenRedis(addr, password string) *redis.Client {
	return redis.NewClient(&redis.Options{Addr: addr, Password: password})
}
