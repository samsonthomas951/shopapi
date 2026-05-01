package gateway

import (
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	ordersv1 "github.com/samsonthomas951/shopapi/internal/pb/ordersv1"
)

type Clients struct {
	OrdersConn *grpc.ClientConn
	Orders     ordersv1.OrdersClient
}

func NewClients(ordersTarget string) (*Clients, error) {
	ordersConn, err := grpc.NewClient(ordersTarget,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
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
