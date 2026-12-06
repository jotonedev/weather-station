package grpc

import (
	"context"
	"net"

	"weather-station/common/errs"

	"go.uber.org/fx"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

//goland:noinspection GoSnakeCaseUsage
const NET_PROTOCOL = "tcp"

// NewGRPCServer installs interceptors that convert coded errors to gRPC status
// errors. UnaryInterceptor covers standard request/response RPCs such as
// StoreReadings; StreamInterceptor covers server-streaming RPCs such as
// ReadingDatabaseService/GetReadings and grpc.health.v1.Health/Watch, whose
// errors would otherwise bypass errs.ToGRPC and the error logging.
func NewGRPCServer(lc fx.Lifecycle, log *zap.Logger, cfg Config, registrars []Registrar) *grpc.Server {
	srv := grpc.NewServer(
		grpc.UnaryInterceptor(errorUnaryInterceptor(log)),
		grpc.StreamInterceptor(errorStreamInterceptor(log)),
	)

	for _, registrar := range registrars {
		registrar.Register(srv)
	}

	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			ln, err := net.Listen(NET_PROTOCOL, cfg.Address)
			if err != nil {
				return err
			}
			log.Info("Starting gRPC server", zap.String("addr", cfg.Address))

			go func() {
				if err := srv.Serve(ln); err != nil {
					log.Error("gRPC server failed", zap.Error(err))
				}
			}()

			return nil
		},
		OnStop: func(ctx context.Context) error {
			done := make(chan struct{})
			go func() {
				srv.GracefulStop()
				close(done)
			}()
			select {
			case <-done:
			case <-ctx.Done():
				srv.Stop()
			}
			return nil
		},
	})

	return srv
}

// errorUnaryInterceptor converts coded errors to gRPC status errors and logs unconverted failures once.
func errorUnaryInterceptor(log *zap.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		resp, err := handler(ctx, req)
		if err != nil {
			return resp, handleError(log, info.FullMethod, err)
		}
		return resp, nil
	}
}

// errorStreamInterceptor converts coded errors to gRPC status errors and logs unconverted failures once.
func errorStreamInterceptor(log *zap.Logger) grpc.StreamServerInterceptor {
	return func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		err := handler(srv, stream)
		if err != nil {
			return handleError(log, info.FullMethod, err)
		}
		return nil
	}
}

// handleError converts a handler error to a status error. Errors that already
// are gRPC status errors, such as grpc/health NotFound, pass through unchanged.
// Only mapped Internal failures are logged with the full error chain; client
// classified errors, deadlines, and passed-through statuses are not.
func handleError(log *zap.Logger, method string, err error) error {
	if errs.PassThrough(err) {
		return err
	}
	mapped := errs.ToGRPC(err)
	if status.Code(mapped) == codes.Internal {
		log.Error("gRPC handler failed", zap.String("method", method), zap.Error(err))
	}
	return mapped
}
