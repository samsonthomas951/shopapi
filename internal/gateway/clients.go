package gateway

import (
	"fmt"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/samsonthomas951/shopapi/internal/auth"
	ordersv1 "github.com/samsonthomas951/shopapi/internal/pb/ordersv1"
)

type Clients struct {
	OrdersConn *grpc.ClientConn
	Orders     ordersv1.OrdersClient
}

func NewClients(ordersTarget string, creds credentials.TransportCredentials, jwtSecret, serviceName string) (*Clients, error) {
	ordersConn, err := grpc.NewClient(ordersTarget,
		grpc.WithTransportCredentials(creds),
		// otelgrpc has to come BEFORE the auth interceptor — interceptors
		// run in registration order on the client side. We want OTel to
		// start the span before auth signs the token (so the span covers
		// the whole call), and we want auth to put the token in metadata
		// after OTel has already injected its trace headers.
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
		grpc.WithChainUnaryInterceptor(
			auth.UnaryClientInterceptor([]byte(jwtSecret), serviceName),
			auth.UserSubjectClientInterceptor(),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("dial orders: %w", err)
	}
	return &Clients{
		OrdersConn: ordersConn,
		Orders:     ordersv1.NewOrdersClient(ordersConn),
	}, nil
}

func (c *Clients) Close() {
	if c.OrdersConn != nil {
		_ = c.OrdersConn.Close()
	}
}
