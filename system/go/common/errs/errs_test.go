package errs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestCodeOfWalksWrappedChain(t *testing.T) {
	testCases := []struct {
		name string
		err  error
		want Code
	}{
		{
			name: "coded error",
			err:  New(CodeNotFound, "not found"),
			want: CodeNotFound,
		},
		{
			name: "coded error wrapped with fmt",
			err:  Wrap(CodeUnavailable, "upstream down", context.Canceled),
			want: CodeUnavailable,
		},
		{
			name: "plain error defaults to internal",
			err:  errors.New("boom"),
			want: CodeInternal,
		},
		{
			name: "nil defaults to internal",
			err:  nil,
			want: CodeInternal,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := CodeOf(testCase.err); got != testCase.want {
				t.Fatalf("CodeOf() = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestWrapPreservesCause(t *testing.T) {
	cause := errors.New("root cause")
	err := Wrap(CodeInternal, "context", cause)
	if !errors.Is(err, cause) {
		t.Fatal("errors.Is() on wrapped cause = false, want true")
	}
	var coded *Error
	if !errors.As(err, &coded) {
		t.Fatal("errors.As() for *Error = false, want true")
	}
	if coded.Code != CodeInternal {
		t.Fatalf("coded.Code = %v, want CodeInternal", coded.Code)
	}
}

func TestToHTTPStatusMapping(t *testing.T) {
	testCases := []struct {
		name     string
		err      error
		wantCode int
		wantMsg  string
	}{
		{name: "invalid argument", err: New(CodeInvalidArgument, "bad input"), wantCode: http.StatusBadRequest, wantMsg: "bad input"},
		{name: "not found", err: New(CodeNotFound, "missing"), wantCode: http.StatusNotFound, wantMsg: "missing"},
		{name: "unavailable", err: New(CodeUnavailable, "down"), wantCode: http.StatusServiceUnavailable, wantMsg: "down"},
		{name: "resource exhausted", err: New(CodeResourceExhausted, "too big"), wantCode: http.StatusRequestEntityTooLarge, wantMsg: "too big"},
		{name: "wrapped detail is kept", err: fmt.Errorf("reading at index %d: %w", 3, New(CodeInvalidArgument, "node_id is required")), wantCode: http.StatusBadRequest, wantMsg: "reading at index 3: node_id is required"},
		{name: "plain error", err: errors.New("secret detail"), wantCode: http.StatusInternalServerError, wantMsg: "internal server error"},
		{name: "deadline exceeded", err: context.DeadlineExceeded, wantCode: http.StatusGatewayTimeout, wantMsg: "request timed out"},
		{name: "wrapped deadline is not masked", err: Wrap(CodeInternal, "query readings", context.DeadlineExceeded), wantCode: http.StatusGatewayTimeout, wantMsg: "request timed out"},
		{name: "canceled", err: context.Canceled, wantCode: 499, wantMsg: "request canceled"},
		{name: "grpc status error", err: status.Error(codes.NotFound, "unknown service"), wantCode: http.StatusInternalServerError, wantMsg: "internal server error"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			code, msg := ToHTTP(testCase.err)
			if code != testCase.wantCode {
				t.Fatalf("ToHTTP() code = %d, want %d", code, testCase.wantCode)
			}
			if msg != testCase.wantMsg {
				t.Fatalf("ToHTTP() msg = %q, want %q", msg, testCase.wantMsg)
			}
		})
	}
}

func TestToGRPCStatusMapping(t *testing.T) {
	testCases := []struct {
		name     string
		err      error
		wantCode codes.Code
	}{
		{name: "invalid argument", err: New(CodeInvalidArgument, "bad input"), wantCode: codes.InvalidArgument},
		{name: "not found", err: New(CodeNotFound, "missing"), wantCode: codes.NotFound},
		{name: "unavailable", err: New(CodeUnavailable, "down"), wantCode: codes.Unavailable},
		{name: "wrapped detail is kept", err: fmt.Errorf("node %q: %w", "a", New(CodeNotFound, "missing")), wantCode: codes.NotFound},
		{name: "plain error", err: errors.New("secret detail"), wantCode: codes.Internal},
		{name: "deadline exceeded", err: context.DeadlineExceeded, wantCode: codes.DeadlineExceeded},
		{name: "wrapped deadline is not masked", err: Wrap(CodeInternal, "query", context.DeadlineExceeded), wantCode: codes.DeadlineExceeded},
		{name: "canceled", err: context.Canceled, wantCode: codes.Canceled},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := status.Code(ToGRPC(testCase.err))
			if got != testCase.wantCode {
				t.Fatalf("ToGRPC() code = %v, want %v", got, testCase.wantCode)
			}
		})
	}
}
