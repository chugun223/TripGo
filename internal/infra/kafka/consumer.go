package kafka

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/chugun223/TripGo/internal/config"
)

type Message struct {
	Topic     string
	Partition int32
	Offset    int64
	Timestamp time.Time
	Key       []byte
	Value     []byte
	Headers   []kgo.RecordHeader

	record *kgo.Record
}

type Partition struct {
	Topic     string
	Partition int32
	Messages  []Message
}

type Consumer struct {
	client *kgo.Client
	admin  *kadm.Client
	group  string
}

func NewConsumer(cfg config.KafkaConfig) (*Consumer, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ConsumerGroup(cfg.ConsumerGroup),
		kgo.ConsumeTopics(cfg.CommandsTopic),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
	)
	if err != nil {
		return nil, fmt.Errorf("create Kafka consumer: %w", err)
	}

	return &Consumer{
		client: client,
		admin:  kadm.NewClient(client),
		group:  cfg.ConsumerGroup,
	}, nil
}

func (c *Consumer) Poll(ctx context.Context) ([]Partition, error) {
	fetches := c.client.PollFetches(ctx)
	if err := ctx.Err(); err != nil {
		c.client.AllowRebalance()
		return nil, err
	}
	if fetchErrors := fetches.Errors(); len(fetchErrors) > 0 {
		c.client.AllowRebalance()
		return nil, joinFetchErrors(fetchErrors)
	}

	partitions := make([]Partition, 0)
	fetches.EachPartition(func(fetch kgo.FetchTopicPartition) {
		if len(fetch.Records) == 0 {
			return
		}
		messages := make([]Message, 0, len(fetch.Records))
		for _, record := range fetch.Records {
			messages = append(messages, Message{
				Topic:     record.Topic,
				Partition: record.Partition,
				Offset:    record.Offset,
				Timestamp: record.Timestamp,
				Key:       record.Key,
				Value:     record.Value,
				Headers:   record.Headers,
				record:    record,
			})
		}
		partitions = append(partitions, Partition{
			Topic:     fetch.Topic,
			Partition: fetch.Partition,
			Messages:  messages,
		})
	})

	if len(partitions) == 0 {
		c.client.AllowRebalance()
	}
	return partitions, nil
}

func (c *Consumer) Commit(ctx context.Context, message Message) error {
	if message.record == nil {
		return errors.New("cannot commit a message that was not polled")
	}
	if err := c.client.CommitRecords(ctx, message.record); err != nil {
		return fmt.Errorf("commit Kafka offset: %w", err)
	}
	return nil
}

func (c *Consumer) AllowRebalance() {
	c.client.AllowRebalance()
}

func (c *Consumer) Lag(ctx context.Context) (int64, error) {
	descriptions, err := c.admin.Lag(ctx, c.group)
	if err != nil {
		return 0, fmt.Errorf("describe consumer group lag: %w", err)
	}
	description, ok := descriptions[c.group]
	if !ok {
		return 0, fmt.Errorf("consumer group %q is not described", c.group)
	}
	if err := description.Error(); err != nil {
		return 0, fmt.Errorf("calculate consumer group lag: %w", err)
	}
	return description.Lag.Total(), nil
}

func (c *Consumer) Close() {
	c.client.Close()
}

func joinFetchErrors(fetchErrors []kgo.FetchError) error {
	errs := make([]error, 0, len(fetchErrors))
	for _, fetchErr := range fetchErrors {
		errs = append(errs, fmt.Errorf(
			"fetch %s[%d]: %w",
			fetchErr.Topic,
			fetchErr.Partition,
			fetchErr.Err,
		))
	}
	return errors.Join(errs...)
}
