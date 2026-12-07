package config

import (
	"fmt"
	"net"
	"strings"
	"time"
)

const (
	defaultConsumerParallelism       = 8
	defaultEventPublishTimeout       = 2 * time.Second
	defaultConsumerProcessingTimeout = 5 * time.Second
)

type KafkaConfig struct {
	Brokers                   []string
	EventsTopic               string
	CommandsTopic             string
	DLQTopic                  string
	ConsumerGroup             string
	ConsumerParallelism       int
	EventPublishTimeout       time.Duration
	ConsumerProcessingTimeout time.Duration
}

func loadKafka() (KafkaConfig, error) {
	var cfg KafkaConfig

	brokers, err := getRequiredEnv("BROKER_BROKERS")
	if err != nil {
		return cfg, err
	}

	for _, broker := range strings.Split(brokers, ",") {
		broker = strings.TrimSpace(broker)
		if broker == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(broker); err != nil {
			return cfg, fmt.Errorf("BROKER_BROKERS contains invalid address %q: %w", broker, err)
		}
		cfg.Brokers = append(cfg.Brokers, broker)
	}
	if len(cfg.Brokers) == 0 {
		return cfg, fmt.Errorf("BROKER_BROKERS must contain at least one broker")
	}

	cfg.EventsTopic, err = getRequiredEnv("TRIP_EVENTS_TOPIC")
	if err != nil {
		return cfg, err
	}
	cfg.CommandsTopic, err = getRequiredEnv("TRIP_COMMANDS_TOPIC")
	if err != nil {
		return cfg, err
	}
	cfg.DLQTopic, err = getRequiredEnv("TRIP_COMMANDS_DLQ_TOPIC")
	if err != nil {
		return cfg, err
	}
	cfg.ConsumerGroup, err = getRequiredEnv("CONSUMER_GROUP")
	if err != nil {
		return cfg, err
	}

	parallelism, err := getOptionalInt32("CONSUMER_PARALLELISM", defaultConsumerParallelism)
	if err != nil {
		return cfg, err
	}
	if parallelism <= 0 {
		return cfg, fmt.Errorf("CONSUMER_PARALLELISM must be positive")
	}
	cfg.ConsumerParallelism = int(parallelism)

	cfg.EventPublishTimeout, err = getOptionalDuration("EVENT_PUBLISH_TIMEOUT", defaultEventPublishTimeout)
	if err != nil {
		return cfg, err
	}
	if cfg.EventPublishTimeout <= 0 {
		return cfg, fmt.Errorf("EVENT_PUBLISH_TIMEOUT must be positive")
	}

	cfg.ConsumerProcessingTimeout, err = getOptionalDuration(
		"CONSUMER_PROCESSING_TIMEOUT",
		defaultConsumerProcessingTimeout,
	)
	if err != nil {
		return cfg, err
	}
	if cfg.ConsumerProcessingTimeout <= 0 {
		return cfg, fmt.Errorf("CONSUMER_PROCESSING_TIMEOUT must be positive")
	}

	return cfg, nil
}
