package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const brokerBrokersEnvName = "BROKER_BROKERS"

func kafkaEnvironment(t *testing.T) {
	t.Helper()
	for name, value := range map[string]string{
		brokerBrokersEnvName:      "localhost:19092,localhost:19093",
		"TRIP_EVENTS_TOPIC":       "trip.events.v1",
		"TRIP_COMMANDS_TOPIC":     "trip.commands.v1",
		"TRIP_COMMANDS_DLQ_TOPIC": "trip.commands.v1.dlq",
		"CONSUMER_GROUP":          "trip-service",
	} {
		t.Setenv(name, value)
	}
}

func TestKafkaConfiguration(t *testing.T) {
	kafkaEnvironment(t)
	cfg, err := loadKafka()
	require.NoError(t, err)
	require.Equal(t, []string{"localhost:19092", "localhost:19093"}, cfg.Brokers)
	require.Equal(t, "trip.events.v1", cfg.EventsTopic)
	require.Equal(t, "trip.commands.v1", cfg.CommandsTopic)
	require.Equal(t, "trip.commands.v1.dlq", cfg.DLQTopic)
	require.Equal(t, "trip-service", cfg.ConsumerGroup)
	require.Equal(t, defaultConsumerParallelism, cfg.ConsumerParallelism)
	require.Equal(t, defaultEventPublishTimeout, cfg.EventPublishTimeout)
	require.Equal(t, defaultConsumerProcessingTimeout, cfg.ConsumerProcessingTimeout)
}

func TestKafkaConfigurationOverrides(t *testing.T) {
	kafkaEnvironment(t)
	t.Setenv("CONSUMER_PARALLELISM", "3")
	t.Setenv("EVENT_PUBLISH_TIMEOUT", "750ms")
	t.Setenv("CONSUMER_PROCESSING_TIMEOUT", "4s")
	cfg, err := loadKafka()
	require.NoError(t, err)
	require.Equal(t, 3, cfg.ConsumerParallelism)
	require.Equal(t, 750*time.Millisecond, cfg.EventPublishTimeout)
	require.Equal(t, 4*time.Second, cfg.ConsumerProcessingTimeout)
}

func TestKafkaConfigurationErrors(t *testing.T) {
	for _, tc := range []struct{ name, value string }{
		{brokerBrokersEnvName, ""},
		{brokerBrokersEnvName, "not-a-host"},
		{"TRIP_EVENTS_TOPIC", ""},
		{"CONSUMER_PARALLELISM", "0"},
		{"CONSUMER_PARALLELISM", "many"},
		{"EVENT_PUBLISH_TIMEOUT", "0s"},
		{"CONSUMER_PROCESSING_TIMEOUT", "-1s"},
	} {
		t.Run(tc.name+"="+tc.value, func(t *testing.T) {
			kafkaEnvironment(t)
			t.Setenv(tc.name, tc.value)
			_, err := loadKafka()
			require.ErrorContains(t, err, tc.name)
		})
	}
}
