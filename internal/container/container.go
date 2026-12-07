package container

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"

	"github.com/chugun223/TripGo/internal/config"
	"github.com/chugun223/TripGo/internal/consumer/tripcommands"
	"github.com/chugun223/TripGo/internal/events"
	"github.com/chugun223/TripGo/internal/gateway/push"
	api "github.com/chugun223/TripGo/internal/generated"
	tripv1 "github.com/chugun223/TripGo/internal/generated/tripv1"
	grpcserver "github.com/chugun223/TripGo/internal/grpc/server"
	grpcservice "github.com/chugun223/TripGo/internal/grpc/trip"
	grpcaddposition "github.com/chugun223/TripGo/internal/grpc/trip/addposition"
	grpccreate "github.com/chugun223/TripGo/internal/grpc/trip/create"
	grpcfinish "github.com/chugun223/TripGo/internal/grpc/trip/finish"
	grpcget "github.com/chugun223/TripGo/internal/grpc/trip/get"
	grpclist "github.com/chugun223/TripGo/internal/grpc/trip/list"
	grpcwatch "github.com/chugun223/TripGo/internal/grpc/trip/watch"
	httpapi "github.com/chugun223/TripGo/internal/http"
	"github.com/chugun223/TripGo/internal/http/middleware"
	createhandler "github.com/chugun223/TripGo/internal/http/trip/create"
	finishhandler "github.com/chugun223/TripGo/internal/http/trip/finish"
	gethandler "github.com/chugun223/TripGo/internal/http/trip/get"
	createpositionhandler "github.com/chugun223/TripGo/internal/http/trip/position/create"
	listpositionshandler "github.com/chugun223/TripGo/internal/http/trip/position/list"
	hubpositions "github.com/chugun223/TripGo/internal/hub/positions"
	"github.com/chugun223/TripGo/internal/infra/kafka"
	"github.com/chugun223/TripGo/internal/infra/observability"
	"github.com/chugun223/TripGo/internal/infra/postgres"
	"github.com/chugun223/TripGo/internal/infra/postgres/transaction"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
	commandrepo "github.com/chugun223/TripGo/internal/repository/command"
	positionrepo "github.com/chugun223/TripGo/internal/repository/position"
	triprepo "github.com/chugun223/TripGo/internal/repository/trip"
	commandusecase "github.com/chugun223/TripGo/internal/usecase/trip/command"
	createusecase "github.com/chugun223/TripGo/internal/usecase/trip/create"
	finishusecase "github.com/chugun223/TripGo/internal/usecase/trip/finish"
	getusecase "github.com/chugun223/TripGo/internal/usecase/trip/get"
	createpositionusecase "github.com/chugun223/TripGo/internal/usecase/trip/position/create"
	listpositionsusecase "github.com/chugun223/TripGo/internal/usecase/trip/position/list"
	"github.com/chugun223/TripGo/internal/worker/positions"
)

type Container struct {
	Server *http.Server
	GRPC   *grpcserver.Server

	dbPool          *pgxpool.Pool
	tripMetrics     *telemetry.TripMetrics
	positionMetrics *telemetry.PositionMetrics
	kafkaMetrics    *telemetry.KafkaMetrics
	positions       *positions.Pool
	push            *push.Gateway
	producer        *kafka.Producer
	brokerConsumer  *kafka.Consumer
	commandConsumer *tripcommands.Consumer
	positionHub     *hubpositions.Hub

	closeOnce sync.Once
	closeDone chan struct{}
	closeErr  error
}

func New(ctx context.Context, cfg config.Config) (*Container, error) {
	log := slog.Default()

	dbPool, err := postgres.NewPool(ctx, cfg.Database)
	if err != nil {
		return nil, fmt.Errorf("initialize database: %w", err)
	}

	var cleanup []func()
	initialized := false
	defer func() {
		if initialized {
			return
		}
		for i := len(cleanup) - 1; i >= 0; i-- {
			cleanup[i]()
		}
	}()
	cleanup = append(cleanup, dbPool.Close)

	dbMetrics, err := telemetry.NewDBMetrics()
	if err != nil {
		return nil, fmt.Errorf("initialize database metrics: %w", err)
	}

	rpcMetrics, err := telemetry.NewRPCMetrics()
	if err != nil {
		return nil, fmt.Errorf("initialize gRPC metrics: %w", err)
	}

	kafkaMetrics, err := telemetry.NewKafkaMetrics()
	if err != nil {
		return nil, fmt.Errorf("initialize Kafka metrics: %w", err)
	}
	cleanup = append(cleanup, func() { _ = kafkaMetrics.Close() })

	tripRepository := triprepo.NewTripRepository(dbPool, dbMetrics)
	historyRepository := triprepo.NewTripStatusHistoryRepository(dbPool, dbMetrics)
	commandRepository := commandrepo.New(dbPool, dbMetrics)
	txManager := transaction.NewTxManager(dbPool)

	tripMetrics, err := telemetry.NewTripMetrics()
	if err != nil {
		return nil, fmt.Errorf("initialize trip metrics: %w", err)
	}
	cleanup = append(cleanup, func() { _ = tripMetrics.Close() })

	if err := tripMetrics.RegisterActive(tripRepository, cfg.Database.QueryTimeout); err != nil {
		return nil, fmt.Errorf("register active trip metrics: %w", err)
	}

	createUC := createusecase.New(tripRepository, historyRepository, txManager)
	getUC := getusecase.New(tripRepository)
	finishUC := finishusecase.New(tripRepository, historyRepository, txManager)

	observedCreateUC := observability.NewCreate(createUC, tripMetrics, log)
	observedFinishUC := observability.NewFinish(finishUC, tripMetrics, log)

	positionMetrics, err := telemetry.NewPositionMetrics()
	if err != nil {
		return nil, fmt.Errorf("initialize position metrics: %w", err)
	}
	cleanup = append(cleanup, func() { _ = positionMetrics.Close() })

	positionHub := hubpositions.New(log)
	cleanup = append(cleanup, positionHub.Close)

	pushGateway, err := push.New(cfg.Push.GRPCAddr, cfg.Push.RequestTimeout, rpcMetrics)
	if err != nil {
		return nil, fmt.Errorf("initialize push gateway: %w", err)
	}
	cleanup = append(cleanup, pushGateway.Close)

	positionPool, err := positions.New(tripRepository, pushGateway, positions.Settings{
		CheckInterval: cfg.Positions.CheckInterval, StaleAfter: cfg.Positions.StaleAfter,
		Workers: cfg.Positions.Workers, QueueSize: cfg.Positions.QueueSize,
		BatchSize:    cfg.Positions.BatchSize,
		QueryTimeout: cfg.Database.QueryTimeout, RequestTimeout: cfg.Push.RequestTimeout,
	}, positionMetrics, log)
	if err != nil {
		return nil, fmt.Errorf("initialize position pool: %w", err)
	}
	if err := positionMetrics.RegisterPool(positionPool); err != nil {
		return nil, fmt.Errorf("register position pool metrics: %w", err)
	}

	positionRepository := positionrepo.New(dbPool, dbMetrics)
	createPositionUC := createpositionusecase.New(
		tripRepository,
		positionRepository,
		txManager,
		positionPool,
		time.Now,
		cfg.Database.QueryTimeout,
	)
	listPositionsUC := listpositionsusecase.New(tripRepository, positionRepository, cfg.Database.QueryTimeout)

	observedCreatePositionUC := observability.NewCreatePosition(createPositionUC, positionMetrics, log)
	observedListPositionsUC := observability.NewListPositions(listPositionsUC, log)
	publishingCreatePositionUC := hubpositions.NewCreatePosition(observedCreatePositionUC, positionHub)

	producer, err := kafka.NewProducer(cfg.Kafka, kafkaMetrics, log)
	if err != nil {
		return nil, fmt.Errorf("initialize Kafka producer: %w", err)
	}
	cleanup = append(cleanup, producer.Close)

	finishWithEvents := events.NewFinish(observedFinishUC, producer)
	finishWithHub := hubpositions.NewFinish(finishWithEvents, positionHub)

	createHandler := createhandler.New(observedCreateUC)
	getHandler := gethandler.New(getUC)
	finishHandler := finishhandler.New(finishWithHub)
	positionHandlers := httpapi.PositionHandlers{
		Create: createpositionhandler.New(publishingCreatePositionUC),
		List:   listpositionshandler.New(observedListPositionsUC),
	}

	apiHandler := httpapi.NewHandler(
		createHandler,
		getHandler,
		finishHandler,
		dbPool,
		cfg.Database.QueryTimeout,
		positionHandlers,
	)

	router := chi.NewRouter()
	httpMetrics, err := telemetry.NewHTTPMetrics()
	if err != nil {
		return nil, fmt.Errorf("initialize HTTP metrics: %w", err)
	}

	router.Use(middleware.RequestLogging(log))
	router.Use(middleware.Metrics(httpMetrics, router))
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				routeCtx := chi.RouteContext(r.Context())
				if routeCtx == nil {
					return
				}
				route := routeCtx.RoutePattern()
				if route == "" {
					return
				}
				span := trace.SpanFromContext(r.Context())
				span.SetName(r.Method + " " + route)
				span.SetAttributes(attribute.String("http.route", route))
			}()
			next.ServeHTTP(w, r)
		})
	})

	apiHandlerWithRoutes := api.HandlerWithOptions(
		apiHandler,
		api.ChiServerOptions{BaseRouter: router, ErrorHandlerFunc: httpapi.PositionParameterError},
	)
	recoveredHandler := middleware.Recover(log)(apiHandlerWithRoutes)
	handler := otelhttp.NewHandler(
		recoveredHandler,
		"HTTP request",
		otelhttp.WithMeterProvider(noop.NewMeterProvider()),
	)

	server := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           handler,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
	}

	grpcCreate := grpccreate.New(observedCreateUC)
	grpcGet := grpcget.New(getUC)
	grpcFinish := grpcfinish.New(finishWithHub)
	grpcAddPosition := grpcaddposition.New(publishingCreatePositionUC)
	grpcList := grpclist.New(observedListPositionsUC)
	grpcWatch := grpcwatch.New(getUC, positionHub)
	tripService := grpcservice.New(grpcCreate, grpcGet, grpcFinish, grpcAddPosition, grpcList, grpcWatch)

	grpcAPI, err := grpcserver.New(cfg.GRPC.Addr, log, rpcMetrics)
	if err != nil {
		return nil, fmt.Errorf("initialize gRPC server: %w", err)
	}
	cleanup = append(cleanup, grpcAPI.Close)
	grpcAPI.Register(func(registrar *grpc.Server) {
		tripv1.RegisterTripServiceServer(registrar, tripService)
	})

	brokerConsumer, err := kafka.NewConsumer(cfg.Kafka)
	if err != nil {
		return nil, fmt.Errorf("initialize Kafka consumer: %w", err)
	}
	cleanup = append(cleanup, brokerConsumer.Close)

	commandUC := commandusecase.New(tripRepository, historyRepository, commandRepository, txManager)
	observedCommandUC := observability.NewCreateCommand(commandUC, tripMetrics, log)
	commandHandler := tripcommands.NewHandler(observedCommandUC, producer, kafkaMetrics, log)
	commandConsumer := tripcommands.NewConsumer(
		brokerConsumer,
		commandHandler,
		cfg.Kafka.ConsumerParallelism,
		cfg.Kafka.ConsumerProcessingTimeout,
		log,
	)
	if err := kafkaMetrics.RegisterConsumerLag(brokerConsumer); err != nil {
		return nil, fmt.Errorf("register consumer lag metric: %w", err)
	}

	initialized = true
	return &Container{
		Server:          server,
		GRPC:            grpcAPI,
		dbPool:          dbPool,
		tripMetrics:     tripMetrics,
		positionMetrics: positionMetrics,
		kafkaMetrics:    kafkaMetrics,
		positions:       positionPool,
		push:            pushGateway,
		producer:        producer,
		brokerConsumer:  brokerConsumer,
		commandConsumer: commandConsumer,
		positionHub:     positionHub,
		closeDone:       make(chan struct{}),
	}, nil
}

func (c *Container) Start(ctx context.Context) error {
	if c.positions != nil {
		if err := c.positions.Start(ctx); err != nil {
			return fmt.Errorf("start position worker pool: %w", err)
		}
	}
	if c.commandConsumer != nil {
		if err := c.commandConsumer.Start(ctx); err != nil {
			shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if c.positions != nil {
				_ = c.positions.Shutdown(shutdownCtx)
			}
			return fmt.Errorf("start trip commands consumer: %w", err)
		}
	}
	return nil
}

func (c *Container) CloseStreams() {
	if c.positionHub != nil {
		c.positionHub.Close()
	}
}

func (c *Container) Shutdown(ctx context.Context) error {
	var result error

	if c.commandConsumer != nil {
		if err := c.commandConsumer.Shutdown(ctx); err != nil {
			result = errors.Join(result, fmt.Errorf("shutdown trip commands consumer: %w", err))
		}
	}
	if c.positions != nil {
		if err := c.positions.Shutdown(ctx); err != nil {
			return errors.Join(result, fmt.Errorf("shutdown position pool: %w", err))
		}
	}

	c.closeOnce.Do(func() {
		go func() {
			if c.positionHub != nil {
				c.positionHub.Close()
			}

			var closeErr error
			if c.kafkaMetrics != nil {
				closeErr = errors.Join(closeErr, c.kafkaMetrics.Close())
			}
			if c.positionMetrics != nil {
				closeErr = errors.Join(closeErr, c.positionMetrics.Close())
			}
			if c.tripMetrics != nil {
				closeErr = errors.Join(closeErr, c.tripMetrics.Close())
			}
			c.closeErr = closeErr
			if c.push != nil {
				c.push.Close()
			}
			if c.producer != nil {
				c.producer.Close()
			}
			if c.brokerConsumer != nil {
				c.brokerConsumer.Close()
			}
			if c.dbPool != nil {
				c.dbPool.Close()
			}
			close(c.closeDone)
		}()
	})

	select {
	case <-c.closeDone:
		return errors.Join(result, c.closeErr)
	case <-ctx.Done():
		return errors.Join(result, fmt.Errorf("close application resources: %w", ctx.Err()))
	}
}
