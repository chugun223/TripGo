package interceptor

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/chugun223/TripGo/internal/infra/logger"
	"github.com/chugun223/TripGo/internal/infra/telemetry"
)

type metadataCarrier struct {
	md metadata.MD
}

func (c metadataCarrier) Get(key string) string {
	values := c.md.Get(key)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func (c metadataCarrier) Set(key, value string) {
	c.md.Set(key, value)
}

func (c metadataCarrier) Keys() []string {
	keys := make([]string, 0, len(c.md))
	for key := range c.md {
		keys = append(keys, key)
	}
	return keys
}

func UnaryServerTracing() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if md, ok := metadata.FromIncomingContext(ctx); ok {
			ctx = otel.GetTextMapPropagator().Extract(ctx, metadataCarrier{md: md})
		}

		ctx, span := otel.Tracer("tripgo/grpc").Start(
			ctx,
			info.FullMethod,
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(rpcAttributes(info.FullMethod, "")...),
		)
		defer span.End()

		response, err := handler(ctx, req)
		finishSpan(span, err)
		return response, err
	}
}

func StreamServerTracing() grpc.StreamServerInterceptor {
	return func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		ctx := stream.Context()
		if md, ok := metadata.FromIncomingContext(ctx); ok {
			ctx = otel.GetTextMapPropagator().Extract(ctx, metadataCarrier{md: md})
		}

		ctx, span := otel.Tracer("tripgo/grpc").Start(
			ctx,
			info.FullMethod,
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(rpcAttributes(info.FullMethod, "")...),
		)
		defer span.End()

		err := handler(srv, &serverStreamWithContext{ServerStream: stream, ctx: ctx})
		finishSpan(span, err)
		return err
	}
}

func UnaryServerMetrics(metrics *telemetry.RPCMetrics) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		response, err := handler(ctx, req)
		recordServer(ctx, metrics, info.FullMethod, start, err)
		return response, err
	}
}

func StreamServerMetrics(metrics *telemetry.RPCMetrics) grpc.StreamServerInterceptor {
	return func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		start := time.Now()
		err := handler(srv, stream)
		recordServer(stream.Context(), metrics, info.FullMethod, start, err)
		return err
	}
}

func UnaryServerLogging(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		response, err := handler(ctx, req)
		logServer(ctx, log, info.FullMethod, start, err)
		return response, err
	}
}

func StreamServerLogging(log *slog.Logger) grpc.StreamServerInterceptor {
	return func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		start := time.Now()
		err := handler(srv, stream)
		logServer(stream.Context(), log, info.FullMethod, start, err)
		return err
	}
}

func UnaryServerRecover(log *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (response any, err error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				logPanic(ctx, log, info.FullMethod, recovered)
				response = nil
				err = status.Error(codes.Internal, "internal error")
			}
		}()
		return handler(ctx, req)
	}
}

func StreamServerRecover(log *slog.Logger) grpc.StreamServerInterceptor {
	return func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				logPanic(stream.Context(), log, info.FullMethod, recovered)
				err = status.Error(codes.Internal, "internal error")
			}
		}()
		return handler(srv, stream)
	}
}

func UnaryClient(metrics *telemetry.RPCMetrics) grpc.UnaryClientInterceptor {
	return func(
		ctx context.Context,
		method string,
		req any,
		reply any,
		conn *grpc.ClientConn,
		invoker grpc.UnaryInvoker,
		opts ...grpc.CallOption,
	) error {
		md, _ := metadata.FromOutgoingContext(ctx)
		if md == nil {
			md = metadata.MD{}
		} else {
			md = md.Copy()
		}
		ctx, span := otel.Tracer("tripgo/grpc").Start(
			ctx,
			method,
			trace.WithSpanKind(trace.SpanKindClient),
			trace.WithAttributes(rpcAttributes(method, "")...),
		)
		defer span.End()

		carrier := metadataCarrier{md: md}
		otel.GetTextMapPropagator().Inject(ctx, &carrier)
		ctx = metadata.NewOutgoingContext(ctx, md)

		start := time.Now()
		err := invoker(ctx, method, req, reply, conn, opts...)
		metrics.ClientDuration.Record(
			ctx,
			time.Since(start).Seconds(),
			metric.WithAttributes(
				attribute.String("rpc.method", method),
				attribute.String("rpc.grpc.status_code", status.Code(err).String()),
			),
		)
		finishSpan(span, err)
		return err
	}
}

func rpcAttributes(method, statusCode string) []attribute.KeyValue {
	attrs := []attribute.KeyValue{
		attribute.String("rpc.system", "grpc"),
		attribute.String("rpc.method", method),
	}
	if statusCode != "" {
		attrs = append(attrs, attribute.String("rpc.grpc.status_code", statusCode))
	}
	return attrs
}

func finishSpan(span trace.Span, err error) {
	if err == nil {
		span.SetAttributes(attribute.String("rpc.grpc.status_code", codes.OK.String()))
		return
	}
	span.RecordError(err)
	span.SetStatus(otelcodes.Error, status.Code(err).String())
	span.SetAttributes(attribute.String("rpc.grpc.status_code", status.Code(err).String()))
}

func recordServer(
	ctx context.Context,
	metrics *telemetry.RPCMetrics,
	method string,
	start time.Time,
	err error,
) {
	metrics.ServerDuration.Record(
		ctx,
		time.Since(start).Seconds(),
		metric.WithAttributes(
			attribute.String("rpc.method", method),
			attribute.String("rpc.grpc.status_code", status.Code(err).String()),
		),
	)
}

func logServer(
	ctx context.Context,
	log *slog.Logger,
	method string,
	start time.Time,
	err error,
) {
	code := status.Code(err)
	level := slog.LevelInfo
	if code == codes.Internal || code == codes.Unknown || code == codes.DataLoss {
		level = slog.LevelError
	}

	logger.WithTrace(ctx, log).LogAttrs(
		ctx,
		level,
		"grpc request completed",
		slog.String("method", method),
		slog.String("status_code", code.String()),
		slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
	)
}

func logPanic(ctx context.Context, log *slog.Logger, method string, recovered any) {
	logger.WithTrace(ctx, log).ErrorContext(
		ctx,
		"grpc handler panic",
		slog.String("method", method),
		slog.Any("panic", recovered),
		slog.String("stack", string(debug.Stack())),
	)
}

type serverStreamWithContext struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *serverStreamWithContext) Context() context.Context {
	return s.ctx
}
