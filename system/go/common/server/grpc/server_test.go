package grpc

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"weather-station/common/errs"

	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
)

type healthRegistrar struct {
	server *health.Server
}

func (registrar *healthRegistrar) Register(serviceRegistrar grpc.ServiceRegistrar) {
	grpc_health_v1.RegisterHealthServer(serviceRegistrar, registrar.server)
}

func TestErrorUnaryInterceptorMapping(t *testing.T) {
	interceptor := errorUnaryInterceptor(zap.NewNop())
	handler := func(ctx context.Context, req any) (any, error) {
		return nil, req.(error)
	}
	testCases := []struct {
		name     string
		input    error
		wantCode codes.Code
	}{
		{name: "coded error maps to its code", input: errs.New(errs.CodeNotFound, "missing"), wantCode: codes.NotFound},
		{name: "unavailable maps to unavailable", input: errs.New(errs.CodeUnavailable, "down"), wantCode: codes.Unavailable},
		{name: "plain error maps to internal", input: errors.New("boom"), wantCode: codes.Internal},
		{name: "deadline maps to deadline exceeded", input: context.DeadlineExceeded, wantCode: codes.DeadlineExceeded},
		{name: "existing status error passes through", input: status.Error(codes.PermissionDenied, "forbidden"), wantCode: codes.PermissionDenied},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := interceptor(context.Background(), testCase.input, &grpc.UnaryServerInfo{FullMethod: "/test/Unary"}, handler)
			if got := status.Code(err); got != testCase.wantCode {
				t.Fatalf("status.Code() = %v, want %v", got, testCase.wantCode)
			}
			if errs.PassThrough(testCase.input) && err != testCase.input { //nolint:errorlint // the identity check is the assertion
				t.Fatalf("status errors must pass through unchanged")
			}
		})
	}
}

func TestErrorStreamInterceptorMapping(t *testing.T) {
	interceptor := errorStreamInterceptor(zap.NewNop())
	handler := func(srv any, stream grpc.ServerStream) error {
		return errs.New(errs.CodeNotFound, "missing")
	}
	err := interceptor(nil, nil, &grpc.StreamServerInfo{FullMethod: "/test/Stream"}, handler)
	if got := status.Code(err); got != codes.NotFound {
		t.Fatalf("status.Code() = %v, want %v", got, codes.NotFound)
	}
}

func reserveFreeLoopbackAddress(t *testing.T) string {
	t.Helper()

	listener, err := net.Listen(NET_PROTOCOL, "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen() unexpected error = %v", err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("listener.Close() unexpected error = %v", err)
	}
	return address
}

func TestGRPCServerLifecycle(t *testing.T) {
	testCases := []struct {
		name         string
		setupAddress func(t *testing.T) string
		wantStartErr bool
	}{
		{
			name:         "starts serves and stops gracefully",
			setupAddress: reserveFreeLoopbackAddress,
		},
		{
			name: "returns error when port already in use",
			setupAddress: func(t *testing.T) string {
				listener, err := net.Listen(NET_PROTOCOL, "127.0.0.1:0")
				if err != nil {
					t.Fatalf("net.Listen() unexpected error = %v", err)
				}
				t.Cleanup(func() {
					_ = listener.Close()
				})
				return listener.Addr().String()
			},
			wantStartErr: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			lifecycle := fxtest.NewLifecycle(t)
			address := testCase.setupAddress(t)
			healthServer := health.NewServer()
			healthServer.SetServingStatus("", grpc_health_v1.HealthCheckResponse_SERVING)

			registrars := []Registrar{&healthRegistrar{server: healthServer}}
			NewGRPCServer(lifecycle, zap.NewNop(), Config{Address: address}, registrars)
			startCtx, cancelStart := context.WithTimeout(context.Background(), time.Second)
			defer cancelStart()

			startErr := lifecycle.Start(startCtx)
			if testCase.wantStartErr {
				if startErr == nil {
					t.Fatal("lifecycle.Start() want error, got nil")
				}
				return
			}
			if startErr != nil {
				t.Fatalf("lifecycle.Start() unexpected error = %v", startErr)
			}

			conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
			if err != nil {
				t.Fatalf("grpc.NewClient() unexpected error = %v", err)
			}
			t.Cleanup(func() {
				_ = conn.Close()
			})

			rpcCtx, cancelRPC := context.WithTimeout(context.Background(), time.Second)
			defer cancelRPC()

			healthClient := grpc_health_v1.NewHealthClient(conn)
			resp, err := healthClient.Check(rpcCtx, &grpc_health_v1.HealthCheckRequest{})
			if err != nil {
				t.Fatalf("Check() unexpected error = %v", err)
			}
			if resp.Status != grpc_health_v1.HealthCheckResponse_SERVING {
				t.Fatalf("Check() status = %v, want SERVING", resp.Status)
			}

			stopCtx, cancelStop := context.WithTimeout(context.Background(), time.Second)
			defer cancelStop()
			if err := lifecycle.Stop(stopCtx); err != nil {
				t.Fatalf("lifecycle.Stop() unexpected error = %v", err)
			}

			if _, err := healthClient.Check(rpcCtx, &grpc_health_v1.HealthCheckRequest{}); err == nil {
				t.Fatal("Check() after stop want error, got nil")
			}
		})
	}
}
