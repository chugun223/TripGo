package tripcommands_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/chugun223/TripGo/internal/consumer/tripcommands"
	"github.com/chugun223/TripGo/internal/domain/trip"
	"github.com/chugun223/TripGo/internal/infra/kafka"
	"github.com/chugun223/TripGo/internal/infra/logger"
)

type fakeBroker struct {
	mu      sync.Mutex
	polls   [][]kafka.Partition
	commits []kafka.Message
}

func (b *fakeBroker) Poll(ctx context.Context) ([]kafka.Partition, error) {
	b.mu.Lock()
	if len(b.polls) > 0 {
		partitions := b.polls[0]
		b.polls = b.polls[1:]
		b.mu.Unlock()
		return partitions, nil
	}
	b.mu.Unlock()
	<-ctx.Done()
	return nil, ctx.Err()
}

func (b *fakeBroker) Commit(_ context.Context, message kafka.Message) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.commits = append(b.commits, message)
	return nil
}

func (b *fakeBroker) AllowRebalance() {}

func (b *fakeBroker) Close() {}

func (b *fakeBroker) committed() []kafka.Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]kafka.Message(nil), b.commits...)
}

func TestConsumerProcessesPartitionsAndCommits(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockcommandExecutor(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	metrics := newTestMetrics(t)

	body := commandBody(t, nil)
	usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(
		trip.Trip{Status: trip.TripStatusActive}, nil,
	).Times(4)

	broker := &fakeBroker{polls: [][]kafka.Partition{
		{
			{
				Topic: commandsTopicName, Partition: 0,
				Messages: []kafka.Message{
					{Topic: commandsTopicName, Partition: 0, Offset: 1, Value: body},
					{Topic: commandsTopicName, Partition: 0, Offset: 2, Value: body},
				},
			},
			{
				Topic: commandsTopicName, Partition: 1,
				Messages: []kafka.Message{
					{Topic: commandsTopicName, Partition: 1, Offset: 3, Value: body},
					{Topic: commandsTopicName, Partition: 1, Offset: 4, Value: body},
				},
			},
		},
	}}

	handler := tripcommands.NewHandler(usecase, dlq, metrics.metrics, logger.New("error"))
	consumer := tripcommands.NewConsumer(broker, handler, 2, time.Second, logger.New("error"))
	require.NoError(t, consumer.Start(context.Background()))

	require.Eventually(t, func() bool { return len(broker.committed()) == 4 }, 2*time.Second, 5*time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, consumer.Shutdown(ctx))

	commits := broker.committed()
	require.Len(t, commits, 4)
	offsetsByPartition := map[int32][]int64{}
	for _, message := range commits {
		offsetsByPartition[message.Partition] = append(offsetsByPartition[message.Partition], message.Offset)
	}
	require.Equal(t, []int64{1, 2}, offsetsByPartition[0])
	require.Equal(t, []int64{3, 4}, offsetsByPartition[1])
}

func TestConsumerContinuesAfterMessageSentToDLQ(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockcommandExecutor(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	metrics := newTestMetrics(t)

	dlq.EXPECT().PublishDLQ(gomock.Any(), gomock.Any(), "invalid_json", gomock.Any()).Return(nil)
	usecase.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(
		trip.Trip{Status: trip.TripStatusActive}, nil,
	).Times(1)

	broker := &fakeBroker{polls: [][]kafka.Partition{
		{{
			Topic: commandsTopicName, Partition: 0,
			Messages: []kafka.Message{
				{Topic: commandsTopicName, Partition: 0, Offset: 1, Value: []byte("{bad")},
				{Topic: commandsTopicName, Partition: 0, Offset: 2, Value: commandBody(t, nil)},
			},
		}},
	}}
	handler := tripcommands.NewHandler(usecase, dlq, metrics.metrics, logger.New("error"))
	consumer := tripcommands.NewConsumer(broker, handler, 1, time.Second, logger.New("error"))
	require.NoError(t, consumer.Start(context.Background()))

	require.Eventually(t, func() bool { return len(broker.committed()) == 2 }, 2*time.Second, 5*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, consumer.Shutdown(ctx))
}

func TestConsumerDoesNotCommitWhenDLQPublishFails(t *testing.T) {
	ctrl := gomock.NewController(t)
	usecase := NewMockcommandExecutor(ctrl)
	dlq := NewMockdlqPublisher(ctrl)
	metrics := newTestMetrics(t)

	dlqErr := errors.New("dlq unavailable")
	dlqCalled := make(chan struct{})
	dlq.EXPECT().PublishDLQ(gomock.Any(), gomock.Any(), "invalid_json", gomock.Any()).
		DoAndReturn(func(context.Context, kafka.Message, string, error) error {
			close(dlqCalled)
			return dlqErr
		})

	broker := &fakeBroker{polls: [][]kafka.Partition{
		{{
			Topic: commandsTopicName, Partition: 0,
			Messages: []kafka.Message{
				{Topic: commandsTopicName, Partition: 0, Offset: 1, Value: []byte("{bad")},
			},
		}},
	}}
	handler := tripcommands.NewHandler(usecase, dlq, metrics.metrics, logger.New("error"))
	consumer := tripcommands.NewConsumer(broker, handler, 1, time.Second, logger.New("error"))
	require.NoError(t, consumer.Start(context.Background()))

	select {
	case <-dlqCalled:
	case <-time.After(2 * time.Second):
		t.Fatal("handler was not called")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, consumer.Shutdown(ctx))
	require.Empty(t, broker.committed())
}
