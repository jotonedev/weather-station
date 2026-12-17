// Package errs carries a domain status code across HTTP and gRPC boundaries.
package errs

import (
	"context"
	"errors"
	"net/http"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Code classifies an error so transports can map it to a status.
type Code uint8

const (
	// CodeInternal is an unexpected failure inside the service.
	CodeInternal Code = iota
	// CodeInvalidArgument is a malformed request or payload.
	CodeInvalidArgument
	// CodeNotFound is a missing resource.
	CodeNotFound
	// CodeUnauthenticated is a missing or invalid credential.
	CodeUnauthenticated
	// CodePermissionDenied is a well-formed request the caller may not perform.
	CodePermissionDenied
	// CodeAlreadyExists is a resource that is already present.
	CodeAlreadyExists
	// CodeFailedPrecondition is a request that cannot run in the current state.
	CodeFailedPrecondition
	// CodeUnavailable is a dependency that is unreachable or not configured.
	CodeUnavailable
	// CodeResourceExhausted is a request exceeding a size or quota limit.
	CodeResourceExhausted
)

// Error is a coded error with a message that may carry caller context and an
// optional cause. Error() returns the full wrapped chain so client-facing
// responses keep the detail added by callers.
type Error struct {
	Code  Code
	Msg   string
	Cause error
}

// Error returns the message, appending the wrapped cause chain when present.
func (e *Error) Error() string {
	if e.Cause == nil {
		return e.Msg
	}
	return e.Msg + ": " + e.Cause.Error()
}

// Unwrap returns the wrapped cause, keeping errors.Is and errors.As chains intact.
func (e *Error) Unwrap() error {
	return e.Cause
}

// New returns a coded error without a cause, for sentinel-style declarations.
func New(code Code, msg string) error {
	return &Error{Code: code, Msg: msg}
}

// Wrap returns a coded error wrapping err, preserving the code across %w chains.
func Wrap(code Code, msg string, err error) error {
	return &Error{Code: code, Msg: msg, Cause: err}
}

var (
	// ErrMissingNodeID is returned when a reading or heartbeat lacks a node ID.
	ErrMissingNodeID = New(CodeInvalidArgument, "node_id is required")
	// ErrReadingOutOfRange is returned when a sensor value is outside physical bounds.
	ErrReadingOutOfRange = New(CodeInvalidArgument, "sensor value out of range")
	// ErrNodeNotFound is returned when a node has no coordinate row.
	ErrNodeNotFound = New(CodeNotFound, "node not found")
)

// CodeOf returns the code of the first coded error in the chain, defaulting to CodeInternal.
func CodeOf(err error) Code {
	if target, ok := errors.AsType[*Error](err); ok {
		return target.Code
	}
	return CodeInternal
}

// HTTPStatus maps a code to its HTTP status.
func HTTPStatus(code Code) int {
	switch code {
	case CodeInvalidArgument:
		return http.StatusBadRequest
	case CodeNotFound:
		return http.StatusNotFound
	case CodeUnauthenticated:
		return http.StatusUnauthorized
	case CodePermissionDenied:
		return http.StatusForbidden
	case CodeAlreadyExists:
		return http.StatusConflict
	case CodeFailedPrecondition:
		return http.StatusPreconditionFailed
	case CodeUnavailable:
		return http.StatusServiceUnavailable
	case CodeResourceExhausted:
		return http.StatusRequestEntityTooLarge
	default:
		return http.StatusInternalServerError
	}
}

// ToHTTP maps an error to an HTTP status and a client-safe message. Deadline
// and cancellation are checked before codes so a wrapped timeout is not masked
// as 500. Coded errors keep their caller-added detail; uncategorized errors
// become 500 with a generic message.
func ToHTTP(err error) (int, string) {
	if errors.Is(err, context.DeadlineExceeded) {
		return http.StatusGatewayTimeout, "request timed out"
	}
	if errors.Is(err, context.Canceled) {
		return 499, "request canceled"
	}
	if target, ok := errors.AsType[*Error](err); ok {
		if target.Code == CodeInternal {
			return http.StatusInternalServerError, "internal server error"
		}
		return HTTPStatus(target.Code), err.Error()
	}
	return http.StatusInternalServerError, "internal server error"
}

// ToGRPC maps an error to a gRPC status error for returning from a handler.
// Deadline and cancellation are checked before codes. Unclassified errors
// become codes.Internal with a generic message; caller detail stays in the
// server log.
func ToGRPC(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return status.Error(codes.DeadlineExceeded, "request timed out")
	}
	if errors.Is(err, context.Canceled) {
		return status.Error(codes.Canceled, "request canceled")
	}
	if target, ok := errors.AsType[*Error](err); ok {
		if target.Code == CodeInternal {
			return status.Error(codes.Internal, "internal error")
		}
		return status.Error(GRPCCode(target.Code), err.Error())
	}
	return status.Error(codes.Internal, "internal error")
}

// PassThrough reports whether err already is a gRPC status error that should
// be returned unchanged, such as grpc/health NotFound.
func PassThrough(err error) bool {
	_, ok := err.(interface{ GRPCStatus() *status.Status })
	return ok
}

// GRPCCode maps a code to its gRPC status code.
func GRPCCode(code Code) codes.Code {
	switch code {
	case CodeInvalidArgument:
		return codes.InvalidArgument
	case CodeNotFound:
		return codes.NotFound
	case CodeUnauthenticated:
		return codes.Unauthenticated
	case CodePermissionDenied:
		return codes.PermissionDenied
	case CodeAlreadyExists:
		return codes.AlreadyExists
	case CodeFailedPrecondition:
		return codes.FailedPrecondition
	case CodeUnavailable:
		return codes.Unavailable
	case CodeResourceExhausted:
		return codes.ResourceExhausted
	default:
		return codes.Internal
	}
}
