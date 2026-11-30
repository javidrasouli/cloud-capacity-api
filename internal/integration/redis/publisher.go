package redis

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/javidrasouli/cloud-capacity-api/internal/ports"
)

const resultChannel = "wallet:allocation-results"

type Publisher struct {
	client *goredis.Client
	log    *zap.Logger
}

func New(rawURL string, log *zap.Logger, timeout time.Duration) (*Publisher, error) {
	opt, err := goredis.ParseURL(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid redis URL: %w", err)
	}

	client := goredis.NewClient(opt)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("redis ping: %w", err)
	}

	return &Publisher{client: client, log: log}, nil
}

func (p *Publisher) Close() error {
	return p.client.Close()
}

func (p *Publisher) Publish(ctx context.Context, result ports.WalletResult) error {
	body, err := json.Marshal(result)
	if err != nil {
		p.log.Error("publish wallet result", zap.Error(err))
		return err
	}

	if err := p.client.Publish(ctx, resultChannel, body).Err(); err != nil {
		p.log.Error("publish wallet result", zap.Error(err), zap.String("allocation_id", result.AllocationID))
		return err
	}

	return nil
}
