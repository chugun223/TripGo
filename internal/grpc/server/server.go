package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	"github.com/chugun223/TripGo/internal/grpc/interceptor"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
)

type Server struct {
	server   *grpc.Server
	health   *health.Server
	listener net.Listener
	log      *slog.Logger
}

func New(addr string, log *slog.Logger, metrics *telemetry.RPCMetrics) (*Server, error) {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen gRPC: %w", err)
	}

	grpcServer := grpc.NewServer(
		grpc.ChainUnaryInterceptor(
			interceptor.UnaryServerTracing(),
			interceptor.UnaryServerMetrics(metrics),
			interceptor.UnaryServerLogging(log),
			interceptor.UnaryServerRecover(log),
		),
		grpc.ChainStreamInterceptor(
			interceptor.StreamServerTracing(),
			interceptor.StreamServerMetrics(metrics),
			interceptor.StreamServerLogging(log),
			interceptor.StreamServerRecover(log),
		),
	)

	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)
	reflection.Register(grpcServer)

	return &Server{
		server:   grpcServer,
		health:   healthServer,
		listener: listener,
		log:      log,
	}, nil
}

func (s *Server) Register(register func(*grpc.Server)) {
	register(s.server)
}

func (s *Server) Addr() string {
	return s.listener.Addr().String()
}

func (s *Server) Serve() error {
	s.log.Info("starting gRPC server", slog.String("address", s.listener.Addr().String()))
	err := s.server.Serve(s.listener)
	if errors.Is(err, grpc.ErrServerStopped) {
		return nil
	}
	return err
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.health.Shutdown()

	stopped := make(chan struct{})
	go func() {
		s.server.GracefulStop()
		close(stopped)
	}()

	select {
	case <-stopped:
		s.log.Info("gRPC server stopped")
		return nil
	case <-ctx.Done():
		s.server.Stop()
		return ctx.Err()
	}
}

func (s *Server) Close() {
	s.server.Stop()
	_ = s.listener.Close()
}
