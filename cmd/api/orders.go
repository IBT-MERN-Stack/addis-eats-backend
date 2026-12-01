package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/delivery"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/menu"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/order"
	"github.com/IBT-MERN-STACK/addis-eats-backend/internal/validator"
)

type createOrderRequest struct {
	Area    string   `json:"area"`
	Phone   string   `json:"phone"`
	DishIDs []string `json:"dish_ids"`
}

func (in *createOrderRequest) Normalise() {
	in.Area = strings.TrimSpace(in.Area)
	p := strings.NewReplacer(" ", "", "-", "").Replace(in.Phone)
	p = strings.TrimPrefix(p, "+251")
	if strings.HasPrefix(p, "251") {
		p = strings.TrimPrefix(p, "251")
	}
	if !strings.HasPrefix(p, "0") && len(p) == 9 {
		p = "0" + p
	}
	in.Phone = p
}

func (in createOrderRequest) Validate(v *validator.Validator) {
	v.Check(in.Phone != "", "phone", "must be provided")
	v.Check(validator.Matches(in.Phone, validator.PhoneRx), "phone", "must be a valid TeleBirr number")
	v.Check(in.Area != "", "area", "must be provided")
	v.Check(validator.In(in.Area, delivery.ServedAreas...), "area", "must be a served delivery area")
	v.Check(len(in.DishIDs) > 0, "dish_ids", "must not be empty")
	v.Check(len(in.DishIDs) <= 50, "dish_ids", "must not contain more than 50 items")
	v.Check(validator.Unique(in.DishIDs), "dish_ids", "must not contain duplicates")
}

type patchOrderRequest struct {
	Status *order.Status `json:"status"`
}

//		@Summary		Create food order
//		@Description	Places a new food order for delivery in served areas.
//		@Tags			orders
//		@Accept			json
//		@Produce		json
//		@Param			request	body	createOrderRequest	true	"Order Details"
//		@SecurityScheme(
//	    name = "bearerAuth",
//	    type = SecuritySchemeType.HTTP,
//	    scheme = "bearer",
//	    bearerFormat = "JWT",
//	    in = SecuritySchemeIn.HEADER
//
// )
//
//	@Success	201	{object}	OrderResponse
//	@Failure	400	{object}	ErrorResponse
//	@Failure	422	{object}	ValidationErrorResponse
//	@Router		/v1/orders [post]
func (app *application) createOrder(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1_048_576)

	var in createOrderRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		app.badRequest(w, "malformed JSON body or unknown field")
		return
	}

	in.Normalise()

	v := validator.New()
	in.Validate(v)
	if !v.Valid() {
		app.failedValidation(w, r, v.Errors)
		return
	}

	items := make([]menu.Dish, 0, len(in.DishIDs))
	vErr := &validator.Error{Fields: make(map[string]string)}
	for _, id := range in.DishIDs {
		d, err := app.dishes.ByID(id)
		if err != nil {
			vErr.Fields["dish_ids"] = fmt.Sprintf("dish %s does not exist", id)
			app.handleError(w, r, vErr)
			return
		}
		items = append(items, d)
	}

	o := order.New(in.Area, string(in.Phone), items)
	_, err := o.ComputeTotal()
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	if err := app.orders.Create(&o); err != nil {
		app.handleError(w, r, err)
		return
	}

	w.Header().Set("Location", "/v1/orders/"+o.ID)
	writeJSON(w, http.StatusCreated, envelope{"data": o})
}

// @Summary		Fetch order details
// @Description	Retrieves an existing order by ID.
// @Tags			orders
// @Produce		json
// @Param			id	path		string	true	"Order ID"
// @Success		200	{object}	OrderResponse
// @Failure		404	{object}	ErrorResponse
// @Router			/v1/orders/{id} [get]
func (app *application) showOrder(w http.ResponseWriter, r *http.Request) {
	id, err := readID(r)
	if err != nil {
		app.notFound(w, "order not found")
		return
	}

	o, err := app.orders.ByID(id)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, envelope{"data": o})
}

// @Summary		Update order status
// @Description	Updates the workflow status of an active order.
// @Tags			orders
// @Accept			json
// @Produce		json
// @Param			id		path		string				true	"Order ID"
// @Param			request	body		patchOrderRequest	true	"Status Patch"
// @Success		200		{object}	OrderResponse
// @Failure		400		{object}	ErrorResponse
// @Failure		404		{object}	ErrorResponse
// @Failure		409		{object}	ErrorResponse
// @Router			/v1/orders/{id} [patch]
func (app *application) patchOrder(w http.ResponseWriter, r *http.Request) {
	id, err := readID(r)
	if err != nil {
		app.notFound(w, "order not found")
		return
	}

	var in patchOrderRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		app.badRequest(w, "malformed JSON payload")
		return
	}

	if in.Status == nil {
		app.failedValidation(w, r, map[string]string{"status": "must be provided"})
		return
	}

	updatedOrder, err := app.orders.UpdateStatus(id, *in.Status)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, envelope{"data": updatedOrder})
}
