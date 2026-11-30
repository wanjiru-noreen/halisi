package handlers

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/wanjiru-noreen/halisi/internal/middleware"
	"github.com/wanjiru-noreen/halisi/internal/services"
)

func (h *Resources) getDelivery(_ http.ResponseWriter, r *http.Request, _ int64) (any, error) {
	id, err := resourceID(r)
	if err != nil {
		return nil, err
	}
	user, _ := middleware.CurrentUser(r.Context())
	delivery, err := services.NewDeliveryManagement(h.pool).Get(r.Context(), id, user)
	return map[string]any{"delivery": delivery}, err
}

func (h *Resources) confirmOrder(_ http.ResponseWriter, r *http.Request, owner int64) (any, error) {
	id, err := resourceID(r)
	if err != nil {
		return nil, err
	}
	order, err := services.NewDeliveryManagement(h.pool).Confirm(r.Context(), id, owner)
	return map[string]any{"order": order}, err
}

type assignDeliveryInput struct {
	RiderID         int64  `json:"rider_id"`
	ExpectedRiderID *int64 `json:"expected_rider_id"`
}

func (h *Resources) assignDelivery(w http.ResponseWriter, r *http.Request, vendorUserID int64) (any, error) {
	id, err := resourceID(r)
	if err != nil {
		return nil, err
	}
	var input assignDeliveryInput
	if !decodeJSON(w, r, &input) {
		return nil, nil
	}
	delivery, err := services.NewDeliveryManagement(h.pool).Assign(r.Context(), id, vendorUserID, input.RiderID, input.ExpectedRiderID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"delivery": delivery}, nil
}

func (h *Resources) adminAssignDelivery(w http.ResponseWriter, r *http.Request, _ int64) (any, error) {
	id, err := resourceID(r)
	if err != nil {
		return nil, err
	}
	var input assignDeliveryInput
	if !decodeJSON(w, r, &input) {
		return nil, nil
	}
	delivery, err := services.NewDeliveryManagement(h.pool).AdminAssign(r.Context(), id, input.RiderID, input.ExpectedRiderID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"delivery": delivery}, nil
}

func (h *Resources) listApprovedRiders(_ http.ResponseWriter, r *http.Request, _ int64) (any, error) {
	query := r.URL.Query()
	limit := int32(100)
	if raw := query.Get("limit"); raw != "" {
		l, err := strconv.Atoi(raw)
		if err != nil || l <= 0 || l > 100 {
			return nil, &resourceValidation{"Limit must be an integer between 1 and 100."}
		}
		limit = int32(l)
	}
	offset := int32(0)
	if raw := query.Get("offset"); raw != "" {
		o, err := strconv.Atoi(raw)
		if err != nil || o < 0 {
			return nil, &resourceValidation{"Offset must be a non-negative integer."}
		}
		offset = int32(o)
	}
	city := strings.TrimSpace(query.Get("city"))
	if utf8.RuneCountInString(city) > 100 {
		return nil, &resourceValidation{"City filter must be 100 characters or fewer."}
	}
	search := strings.TrimSpace(query.Get("q"))
	if utf8.RuneCountInString(search) > 100 {
		return nil, &resourceValidation{"Search query must be 100 characters or fewer."}
	}
	riders, hasMore, err := services.NewDeliveryManagement(h.pool).ListApprovedRiders(r.Context(), services.RiderFilter{
		City:   city,
		Query:  search,
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"riders": riders, "has_more": hasMore}, nil
}
