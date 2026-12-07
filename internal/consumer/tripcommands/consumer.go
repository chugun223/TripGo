package tripcommands

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/chugun223/TripGo/internal/infra/kafka"
	"github.com/chugun223/TripGo/internal/infra/logger"
)

const commitTimeout = 2 * time.Second

type brokerConsumer interface {
	Poll(ctx context.Context) ([]kafka.Partition, error)
	Commit(ctx context.Context, message kafka.Message) error
	AllowRebalance()
	Close()
}

type Consumer struct {
	broker            brokerConsumer
	handler           *Handler
	parallelism       int
	processingTimeout time.Duration
	log               *slog.Logger

	mu      sync.Mutex
	started bool
	cancel  context.CancelFunc
	done    chan struct{}
}

func NewConsumer(
	broker brokerConsumer,
	handler *Handler,
	parallelism int,
	processingTimeout time.Duration,
	log *slog.Logger,
) *Consumer {
	return &Consumer{
		broker:            broker,
		handler:           handler,
		parallelism:       parallelism,
		processingTimeout: processingTimeout,
		log:               log,
	}
}

func (c *Consumer) Start(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started {
		return errors.New("trip commands consumer is already started")
	}
	c.started = true

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c.cancel = cancel
	c.done = make(chan struct{})
	go c.loop(runCtx)

	c.log.InfoContext(ctx, "trip commands consumer started")
	return nil
}

func (c *Consumer) Shutdown(ctx context.Context) error {
	c.mu.Lock()
	if !c.started {
		c.mu.Unlock()
		return nil
	}
	cancel, done := c.cancel, c.done
	c.mu.Unlock()

	cancel()

	select {
	case <-done:
		c.log.Info("trip commands consumer stopped")
		return nil
	case <-ctx.Done():
		c.broker.Close()
		return ctx.Err()
	}
}

func (c *Consumer) loop(ctx context.Context) {
	defer close(c.done)
	defer c.broker.AllowRebalance()

	for {
		if ctx.Err() != nil {
			return
		}

		partitions, err := c.broker.Poll(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			logger.WithTrace(ctx, c.log).WarnContext(ctx, "failed to poll trip commands", slog.Any("error", err))
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}

		c.processPartitions(ctx, partitions)
		c.broker.AllowRebalance()
	}
}

func (c *Consumer) processPartitions(ctx context.Context, partitions []kafka.Partition) {
	sem := make(chan struct{}, c.parallelism)
	var workers sync.WaitGroup

	for _, partition := range partitions {
		workers.Add(1)
		go func(partition kafka.Partition) {
			defer workers.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			c.processPartition(ctx, partition)
		}(partition)
	}

	workers.Wait()
}

func (c *Consumer) processPartition(ctx context.Context, partition kafka.Partition) {
	for _, message := range partition.Messages {
		if ctx.Err() != nil {
			return
		}

		processCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.processingTimeout)
		_, err := c.handler.Handle(processCtx, message)
		cancel()
		if err != nil {
			logger.WithTrace(ctx, c.log).ErrorContext(
				ctx,
				"trip command was not acknowledged",
				slog.Int("partition", int(partition.Partition)),
				slog.Int64("offset", message.Offset),
				slog.Any("error", err),
			)
			return
		}

		commitCtx, commitCancel := context.WithTimeout(context.WithoutCancel(ctx), commitTimeout)
		err = c.broker.Commit(commitCtx, message)
		commitCancel()
		if err != nil {
			logger.WithTrace(ctx, c.log).ErrorContext(
				ctx,
				"failed to commit trip command offset",
				slog.Int("partition", int(partition.Partition)),
				slog.Int64("offset", message.Offset),
				slog.Any("error", err),
			)
			return
		}
	}
}
