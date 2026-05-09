package auth

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// UserMDKey is the gRPC metadata key the gateway uses to forward the
// authenticated end-user's subject (customer id) to backend services.
// Backends compare this against the resource owner to enforce tenant
// isolation — see internal/orders/server.go GetOrder/ListOrders.
const UserMDKey = "x-user-subject"

type userSubjectKey struct{}

// UserSubjectClientInterceptor copies the user subject from the request
// context (set by the gateway HTTP middleware) into outgoing gRPC
// metadata. If no subject is present the call goes through untouched —
// some inter-service calls have no user context (e.g. background jobs).
func UserSubjectClientInterceptor() grpc.UnaryClientInterceptor {
	return func(
		ctx context.Context,
		method string,
		req, reply any,
		cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker,
		opts ...grpc.CallOption,
	) error {
		if sub, ok := UserSubjectFromContext(ctx); ok && sub != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, UserMDKey, sub)
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

// WithUserSubject stores the authenticated user's subject in ctx so the
// client interceptor can pull it back out on the way down to the backend.
func WithUserSubject(ctx context.Context, subject string) context.Context {
	return context.WithValue(ctx, userSubjectKey{}, subject)
}

// UserSubjectFromContext reads what WithUserSubject stored. Used by the
// client interceptor and by tests.
func UserSubjectFromContext(ctx context.Context) (string, bool) {
	v, ok := ctx.Value(userSubjectKey{}).(string)
	return v, ok
}

// UserSubjectFromIncoming reads the subject the gateway forwarded in
// gRPC metadata. Backend services use this to enforce tenant ownership.
func UserSubjectFromIncoming(ctx context.Context) (string, bool) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", false
	}
	vs := md.Get(UserMDKey)
	if len(vs) == 0 || vs[0] == "" {
		return "", false
	}
	return vs[0], true
}
