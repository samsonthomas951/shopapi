package gateway

import (
	"net/http"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// httpStatusFromGRPC maps a gRPC error to an HTTP status code +
// a user-facing message. The grpc message often leaks implementation
// detail; for non-client errors we collapse to a generic message.
func httpStatusFromGRPC(err error) (httpStatus int, userMessage string) {
	st, ok := status.FromError(err)
	if !ok {
		return http.StatusInternalServerError, "internal error"
	}
	switch st.Code() {
	case codes.OK:
		return http.StatusOK, ""
	case codes.InvalidArgument:
		return http.StatusBadRequest, st.Message()
	case codes.NotFound:
		return http.StatusNotFound, st.Message()
	case codes.AlreadyExists:
		return http.StatusConflict, st.Message()
	case codes.FailedPrecondition:
		return http.StatusConflict, st.Message()
	case codes.PermissionDenied:
		return http.StatusForbidden, "forbidden"
	case codes.Unauthenticated:
		return http.StatusUnauthorized, "unauthorized"
	case codes.ResourceExhausted:
		return http.StatusTooManyRequests, "rate limited"
	case codes.DeadlineExceeded:
		return http.StatusGatewayTimeout, "upstream timed out"
	case codes.Unavailable:
		return http.StatusServiceUnavailable, "upstream unavailable"
	default:
		// codes.Internal, codes.Unknown, codes.DataLoss etc.
		return http.StatusInternalServerError, "internal error"
	}
}
