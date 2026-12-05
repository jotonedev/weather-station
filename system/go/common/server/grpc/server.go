package grpc

import (
	"context"
	"net"

	"weather-station/common/errs"

	"go.uber.org/fx"
	"go.uber.org/zap"
	"google.golang.org/grpc"
)

//goland:noinspection GoSnakeCaseUsage
const NET_PROTOCOL = "tcp"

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
			srv.GracefulStop()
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

// handleError converts a handler error to a status error. Internal failures
// are logged once with the full cause chain; client-classified errors are not.
func handleError(log *zap.Logger, method string, err error) error {
	if errs.CodeOf(err) != errs.CodeInternal {
		return errs.ToGRPC(err)
	}
	log.Error("gRPC handler failed", zap.String("method", method), zap.String("detail", errs.Chain(err)))
	return errs.ToGRPC(err)
}
