package auth

import (
	"context"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	mdKey      = "authorization"
	bearerPfx  = "Bearer "
)

// ContextKey is used to put the issuing service name into request context
// so handlers can inspect "who called me".
type ContextKey struct{}

// UnaryClientInterceptor signs every outgoing call as `service`.
func UnaryClientInterceptor(secret []byte, service string) grpc.UnaryClientInterceptor {
	return func(
		ctx context.Context,
		method string,
		req, reply any,
		cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker,
		opts ...grpc.CallOption,
	) error {
		token, err := Sign(secret, service)
		if err != nil {
			return status.Errorf(codes.Internal, "sign token: %v", err)
		}
		ctx = metadata.AppendToOutgoingContext(ctx, mdKey, bearerPfx+token)
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

// UnaryServerInterceptor verifies incoming calls. On success, the
// issuing service name is stuffed into the request context.
//
// `acl` gates which caller may invoke which method; pass nil to keep
// behaviour purely-authentication (every authenticated caller allowed).
func UnaryServerInterceptor(secret []byte, acl ACL) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		// Skip auth on the reflection methods so grpcurl in dev still works.
		if strings.HasPrefix(info.FullMethod, "/grpc.reflection.") {
			return handler(ctx, req)
		}

		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			return nil, status.Error(codes.Unauthenticated, "no metadata")
		}
		hdr := md.Get(mdKey)
		if len(hdr) == 0 {
			return nil, status.Error(codes.Unauthenticated, "missing authorization")
		}
		raw := hdr[0]
		if !strings.HasPrefix(raw, bearerPfx) {
			return nil, status.Error(codes.Unauthenticated, "bad authorization scheme")
		}
		caller, err := Verify(secret, strings.TrimPrefix(raw, bearerPfx))
		if err != nil {
			return nil, status.Errorf(codes.Unauthenticated, "verify token: %v", err)
		}
		if !acl.Allow(info.FullMethod, caller) {
			return nil, status.Errorf(codes.PermissionDenied,
				"%s not allowed to call %s", caller, info.FullMethod)
		}
		ctx = context.WithValue(ctx, ContextKey{}, caller)
		return handler(ctx, req)
	}
}

// CallerFromContext returns the issuing service name, if any.
func CallerFromContext(ctx context.Context) string {
	v, _ := ctx.Value(ContextKey{}).(string)
	return v
}
