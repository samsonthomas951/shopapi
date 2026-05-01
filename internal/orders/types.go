package orders

import db "github.com/samsonthomas951/shopapi/internal/orders/db"

// ordersDBRow is an alias to keep server.go from importing db all over.
type ordersDBRow = db.Order
