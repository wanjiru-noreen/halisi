package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListRiderDeliveriesValidation(t *testing.T) {
	h := &Resources{}
	cases := []struct {
		name  string
		query string
	}{
		{name: "limit zero", query: "?limit=0"},
		{name: "limit negative", query: "?limit=-5"},
		{name: "limit too large", query: "?limit=101"},
		{name: "limit non numeric", query: "?limit=abc"},
		{name: "offset negative", query: "?offset=-1"},
		{name: "offset non numeric", query: "?offset=xyz"},
		{name: "unsupported status", query: "?status=bogus"},
		{name: "search query too long", query: "?q=" + strings.Repeat("a", 101)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/api/rider/deliveries"+tc.query, nil)
			rec := httptest.NewRecorder()
			_, err := h.listRiderDeliveries(rec, req, 1)
			if err == nil {
				t.Fatalf("expected validation error for query %q, got nil", tc.query)
			}
			if _, ok := err.(*resourceValidation); !ok {
				t.Fatalf("expected *resourceValidation, got %T: %v", err, err)
			}
		})
	}
}
