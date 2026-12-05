// Package models are the shop's models.
package models

import "time"

// Order is an order placed in the shop.
type Order struct {
	ID int64 `json:"id" example:"42"`
	// Status is where the order is.
	Status   Status    `json:"status" enum:"pending,shipped"`
	Lines    []Line    `json:"lines"`
	Note     *string   `json:"note"`
	Customer *Customer `json:"customer,omitempty"`
	PlacedAt time.Time `json:"placed_at"`
	secret   string
}

// Status is an order's status.
type Status string

// Line is one product in an order.
type Line struct {
	SKU      string `json:"sku" description:"The product's SKU"`
	Quantity int    `json:"quantity" min:"1"`
}

// Customer placed an order.
type Customer struct {
	Timestamps
	Name string `json:"name"`
}

// Timestamps are when a record was made and changed.
type Timestamps struct {
	CreatedAt time.Time `json:"created_at"`
}
