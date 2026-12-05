package shop

import (
	"go.laravel.com/web"

	"github.com/reusserdesign/laravel-go-swagger/internal/shop/models"
)

var _ models.Order

// StoreOrder is a new order.
type StoreOrder struct {
	Lines []models.Line `json:"lines"`
	Note  string        `json:"note,omitempty" max:"500"`
}

// IndexOrders lists the orders.
//
// @Summary List orders
// @Tags orders
// @Param status query string false "Only orders with this status" Enums(pending, shipped)
// @Param page query int false "The page" minimum(1) default(1)
// @Success 200 {array} models.Order
// @Security Token
func IndexOrders(r *web.Request) *web.Response {
	return web.JSON([]models.Order{})
}

// StoreOrder places an order.
//
// @Summary Place an order
// @Description Places an order for the signed-in customer.
// @Tags orders
// @Accept json
// @Produce json
// @Param order body StoreOrder true "The order"
// @Success 201 {object} models.Order "The order placed"
// @Failure 422 {object} map[string][]string
// @Header 201 {string} Location "The order's URL"
// @Security Passport[orders:read]
func (h *Handlers) StoreOrder(r *web.Request) *web.Response {
	return web.Created(models.Order{})
}

// Handlers are handlers with dependencies.
type Handlers struct{}

// ShowOrder shows an order.
//
// @Summary Show an order
// @Param order path int true "The order's ID"
// @Success 200 {object} models.Order
// @Failure 404
// @Deprecated
func ShowOrder(r *web.Request) *web.Response {
	return web.JSON(models.Order{})
}

// @Summary Check the shop's health
// @Tags health
// @Success 200 {string} string "ok"
// @Router /api/health [get]
