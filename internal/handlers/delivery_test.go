package handlers_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/wanjiru-noreen/halisi/internal/database"
	dbsqlc "github.com/wanjiru-noreen/halisi/internal/database/sqlc"
	"github.com/wanjiru-noreen/halisi/internal/handlers"
	"github.com/wanjiru-noreen/halisi/internal/routes"
	"github.com/wanjiru-noreen/halisi/internal/services"
)

func TestDeliveryManagementPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set TEST_DATABASE_URL for delivery integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("delivery_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	u, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal("invalid test URL")
	}
	params := u.Query()
	params.Set("search_path", schema)
	u.RawQuery = params.Encode()
	m, err := database.NewMigrator(u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Steps(6); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var value int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	reject := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err == nil {
			t.Fatalf("invalid operation accepted: %s", sql)
		}
	}
	users := map[string]int64{}
	tokens := map[string]string{}
	for actor, role := range map[string]string{"customer": "customer", "other": "customer", "vendor": "vendor", "otherVendor": "vendor", "rider": "rider", "otherRider": "rider", "pendingRider": "rider", "admin": "admin"} {
		users[actor] = id("INSERT INTO users(name,email,password_hash,role) VALUES($1,$2,'test-hash',$3) RETURNING id", actor, actor+"@example.invalid", role)
		tokenBytes := sha256.Sum256([]byte(schema + actor))
		tokens[actor] = base64.RawURLEncoding.EncodeToString(tokenBytes[:])
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(tokens[actor])))
		exec("INSERT INTO sessions(user_id,token_hash,expires_at) VALUES($1,$2,NOW()+INTERVAL '1 hour')", users[actor], hash)
	}
	for _, actor := range []string{"rider", "otherRider", "pendingRider"} {
		status := "approved"
		if actor == "pendingRider" {
			status = "pending"
		}
		exec("INSERT INTO rider_profiles(user_id,full_name,phone,city,status) VALUES($1,$2,'+254712345678','Nairobi',$3)", users[actor], actor, status)
	}
	vendor := id("INSERT INTO vendors(user_id,name,address,status,is_active) VALUES($1,'Shop','Pickup street','approved',TRUE) RETURNING id", users["vendor"])
	address := id("INSERT INTO addresses(user_id,address_line,city,latitude,longitude) VALUES($1,'Dropoff street','Nairobi',-1.2,36.8) RETURNING id", users["customer"])
	otherAddress := id("INSERT INTO addresses(user_id,address_line,city) VALUES($1,'Other private street','Nairobi') RETURNING id", users["other"])
	order := id("INSERT INTO orders(customer_id,vendor_id,address_id,total,delivery_address) VALUES($1,$2,$3,1000,'Dropoff street, Nairobi') RETURNING id", users["customer"], vendor, address)
	backfilled := id("INSERT INTO orders(customer_id,vendor_id,address_id,status,total,delivery_address) VALUES($1,$2,$3,'confirmed',1000,'Historical dropoff') RETURNING id", users["customer"], vendor, address)
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	var backfillCount int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM deliveries WHERE order_id=$1 AND status='pending' AND address_id=$2", backfilled, address).Scan(&backfillCount); err != nil || backfillCount != 1 {
		t.Fatal("eligible confirmed order was not backfilled", err)
	}
	authService, err := services.NewAuth(pool)
	if err != nil {
		t.Fatal(err)
	}
	auth := handlers.NewAuth(authService, "production")
	resources := handlers.NewResources(pool, auth)
	checkout := handlers.NewCheckout(pool, auth)
	handler := routes.New(pool, resources.Routes, checkout.Routes)
	request := func(actor, method, path string, bodies ...string) *httptest.ResponseRecorder {
		var body string
		if len(bodies) > 0 {
			body = bodies[0]
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if actor != "" {
			r.AddCookie(&http.Cookie{Name: "__Host-halisi_session", Value: tokens[actor]})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	check := func(actor, method, path string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := request(actor, method, path)
		if w.Code != want {
			t.Fatalf("%s %s as %s: got %d want %d: %s", method, path, actor, w.Code, want, w.Body.String())
		}
		return w
	}
	confirmPath := fmt.Sprintf("/api/vendor/orders/%d/confirm", order)
	check("", "POST", confirmPath, 401)
	check("customer", "POST", confirmPath, 403)
	check("otherVendor", "POST", confirmPath, 403)
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM deliveries WHERE order_id=$1", order).Scan(&count); err != nil || count != 0 {
		t.Fatal("pending order received a delivery", err)
	}
	reject("INSERT INTO deliveries(order_id) VALUES($1)", order)
	reject("UPDATE orders SET delivery_latitude=1 WHERE id=$1", order)
	reject("UPDATE orders SET delivery_latitude=91,delivery_longitude=36 WHERE id=$1", order)
	// Concurrent confirmation commits once and cannot create two deliveries.
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); codes <- request("vendor", "POST", confirmPath).Code }()
	}
	wg.Wait()
	close(codes)
	results := map[int]int{}
	for code := range codes {
		results[code]++
	}
	if results[200] != 1 || results[403] != 1 {
		t.Fatalf("concurrent confirmation: %v", results)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM deliveries WHERE order_id=$1", order).Scan(&count); err != nil || count != 1 {
		t.Fatal("confirmation did not create exactly one delivery", err)
	}
	var delivery dbsqlc.Delivery
	if err := pool.QueryRow(ctx, "SELECT id FROM deliveries WHERE order_id=$1", order).Scan(&delivery.ID); err != nil {
		t.Fatal(err)
	}
	reject("INSERT INTO deliveries(order_id) VALUES($1)", order)
	path := fmt.Sprintf("/api/customer/deliveries/%d", delivery.ID)
	check("", "GET", path, 401)
	check("other", "GET", path, 403)
	check("customer", "GET", "/api/customer/deliveries/999999", 403)
	check("customer", "GET", "/api/customer/deliveries/invalid", 422)
	check("otherVendor", "GET", fmt.Sprintf("/api/vendor/deliveries/%d", delivery.ID), 403)
	check("customer", "GET", fmt.Sprintf("/api/admin/deliveries/%d", delivery.ID), 403)
	for actor, prefix := range map[string]string{"customer": "customer", "vendor": "vendor", "admin": "admin"} {
		w := check(actor, "GET", fmt.Sprintf("/api/%s/deliveries/%d", prefix, delivery.ID), 200)
		var response struct {
			Delivery dbsqlc.Delivery `json:"delivery"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		d := response.Delivery
		if d.OrderID != order || d.CustomerID != users["customer"] || d.VendorID != vendor || d.AddressID.Int64 != address || d.Status != "pending" || d.RiderID.Valid || d.PickupAddress != "Pickup street" || d.DropoffAddress != "Dropoff street, Nairobi" || d.DropoffLatitude.Valid || d.DropoffLongitude.Valid {
			t.Fatalf("invalid delivery snapshot: %+v", d)
		}
	}
	exec("UPDATE addresses SET address_line='Changed location',latitude=0,longitude=0 WHERE id=$1", address)
	exec("UPDATE vendors SET address='Changed pickup' WHERE id=$1", vendor)
	w := check("customer", "GET", path, 200)
	var response struct {
		Delivery dbsqlc.Delivery `json:"delivery"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Delivery.PickupAddress != "Pickup street" || response.Delivery.DropoffAddress != "Dropoff street, Nairobi" {
		t.Fatal("location snapshots changed")
	}
	// Shop edits invalidate approval; restore the trusted fixture for later orders.
	exec("UPDATE vendors SET status='approved',is_active=TRUE WHERE id=$1", vendor)
	reject("UPDATE deliveries SET address_id=$2 WHERE id=$1", delivery.ID, otherAddress)
	reject("UPDATE deliveries SET customer_id=$2 WHERE id=$1", delivery.ID, users["other"])
	reject("UPDATE deliveries SET status='picked_up' WHERE id=$1", delivery.ID)
	reject("UPDATE deliveries SET status='assigned',rider_id=$2 WHERE id=$1", delivery.ID, users["pendingRider"])
	reject("UPDATE deliveries SET status='assigned',rider_id=$2 WHERE id=$1", delivery.ID, users["customer"])

	// Test approved riders listing
	check("", "GET", "/api/vendor/riders", 401)
	check("customer", "GET", "/api/vendor/riders", 403)
	w = check("vendor", "GET", "/api/vendor/riders", 200)
	var riderListResp struct {
		Riders  []dbsqlc.ListApprovedRidersRow `json:"riders"`
		HasMore bool                           `json:"has_more"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &riderListResp); err != nil {
		t.Fatal(err)
	}
	if len(riderListResp.Riders) != 2 || riderListResp.HasMore {
		t.Fatalf("expected 2 approved riders with has_more=false, got %d (has_more=%v)", len(riderListResp.Riders), riderListResp.HasMore)
	}
	w = check("vendor", "GET", "/api/vendor/riders?limit=1&offset=0&city=Nairobi", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &riderListResp); err != nil {
		t.Fatal(err)
	}
	if len(riderListResp.Riders) != 1 || !riderListResp.HasMore {
		t.Fatalf("expected 1 rider with has_more=true, got %d (has_more=%v)", len(riderListResp.Riders), riderListResp.HasMore)
	}
	check("vendor", "GET", "/api/vendor/riders?limit=0", 422)
	check("admin", "GET", "/api/admin/riders", 200)

	// Test delivery assignment endpoints
	assignPath := fmt.Sprintf("/api/vendor/deliveries/%d/assign", delivery.ID)
	adminAssignPath := fmt.Sprintf("/api/admin/deliveries/%d/assign", delivery.ID)

	check("", "POST", assignPath, 401)
	check("customer", "POST", assignPath, 403)
	check("other", "GET", fmt.Sprintf("/api/customer/orders/%d", order), 403)

	w = check("customer", "GET", fmt.Sprintf("/api/customer/orders/%d", order), 200)
	var unassignedTracking struct {
		Delivery *struct {
			Status     string  `json:"status"`
			RiderName  *string `json:"rider_name"`
			RiderPhone *string `json:"rider_phone"`
		} `json:"delivery"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &unassignedTracking); err != nil {
		t.Fatal(err)
	}
	if unassignedTracking.Delivery == nil || unassignedTracking.Delivery.RiderName != nil || unassignedTracking.Delivery.RiderPhone != nil {
		t.Fatalf("expected nil rider details when unassigned: %+v", unassignedTracking.Delivery)
	}

	w = request("otherVendor", "POST", assignPath, fmt.Sprintf(`{"rider_id":%d}`, users["rider"]))
	if w.Code != 403 {
		t.Fatalf("other vendor assign: got %d want 403", w.Code)
	}

	w = request("vendor", "POST", assignPath, `{"rider_id":0}`)
	if w.Code != 422 {
		t.Fatalf("zero rider id: got %d want 422", w.Code)
	}

	w = request("vendor", "POST", assignPath, `{"rider_id":999999}`)
	if w.Code != 422 {
		t.Fatalf("nonexistent rider id: got %d want 422", w.Code)
	}

	w = request("vendor", "POST", assignPath, fmt.Sprintf(`{"rider_id":%d}`, users["pendingRider"]))
	if w.Code != 422 {
		t.Fatalf("pending rider assign: got %d want 422", w.Code)
	}

	exec("UPDATE rider_profiles SET status='suspended' WHERE user_id=$1", users["otherRider"])
	w = request("vendor", "POST", assignPath, fmt.Sprintf(`{"rider_id":%d}`, users["otherRider"]))
	if w.Code != 422 {
		t.Fatalf("suspended rider assign: got %d want 422", w.Code)
	}
	exec("UPDATE rider_profiles SET status='approved' WHERE user_id=$1", users["otherRider"])

	w = request("vendor", "POST", assignPath, fmt.Sprintf(`{"rider_id":%d,"expected_rider_id":0}`, users["rider"]))
	if w.Code != 200 {
		t.Fatalf("vendor assign: got %d want 200: %s", w.Code, w.Body.String())
	}
	var assignResp struct {
		Delivery dbsqlc.Delivery `json:"delivery"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &assignResp); err != nil {
		t.Fatal(err)
	}
	if assignResp.Delivery.Status != "assigned" || !assignResp.Delivery.RiderID.Valid || assignResp.Delivery.RiderID.Int64 != users["rider"] {
		t.Fatalf("invalid assigned delivery response: %+v", assignResp.Delivery)
	}

	w = request("vendor", "POST", assignPath, fmt.Sprintf(`{"rider_id":%d,"expected_rider_id":0}`, users["otherRider"]))
	if w.Code != 409 {
		t.Fatalf("stale expected_rider_id assign: got %d want 409: %s", w.Code, w.Body.String())
	}

	// Admin can reassign to other approved rider
	w = request("admin", "POST", adminAssignPath, fmt.Sprintf(`{"rider_id":%d,"expected_rider_id":%d}`, users["otherRider"], users["rider"]))
	if w.Code != 200 {
		t.Fatalf("admin assign: got %d want 200: %s", w.Code, w.Body.String())
	}
	check("rider", "GET", fmt.Sprintf("/api/rider/deliveries/%d", delivery.ID), 403)
	check("otherRider", "GET", fmt.Sprintf("/api/rider/deliveries/%d", delivery.ID), 200)

	// Reassign back to users["rider"] and test idempotent reassignment to same rider
	w = request("vendor", "POST", assignPath, fmt.Sprintf(`{"rider_id":%d}`, users["rider"]))
	if w.Code != 200 {
		t.Fatalf("vendor reassign: got %d want 200: %s", w.Code, w.Body.String())
	}
	w = request("vendor", "POST", assignPath, fmt.Sprintf(`{"rider_id":%d}`, users["rider"]))
	if w.Code != 200 {
		t.Fatalf("reassign same rider: got %d want 200: %s", w.Code, w.Body.String())
	}

	// Customer tracking endpoint: GET /api/customer/orders/{order} returns rider details
	w = check("customer", "GET", fmt.Sprintf("/api/customer/orders/%d", order), 200)
	var orderTrackingResp struct {
		Delivery *struct {
			ID         int64   `json:"id"`
			Status     string  `json:"status"`
			RiderName  *string `json:"rider_name"`
			RiderPhone *string `json:"rider_phone"`
		} `json:"delivery"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &orderTrackingResp); err != nil {
		t.Fatal(err)
	}
	if orderTrackingResp.Delivery == nil || orderTrackingResp.Delivery.Status != "assigned" || orderTrackingResp.Delivery.RiderName == nil || *orderTrackingResp.Delivery.RiderName != "rider" {
		t.Fatalf("customer order tracking missing rider details: %+v", orderTrackingResp.Delivery)
	}

	check("rider", "GET", fmt.Sprintf("/api/rider/deliveries/%d", delivery.ID), 200)
	check("otherRider", "GET", fmt.Sprintf("/api/rider/deliveries/%d", delivery.ID), 403)
	exec("UPDATE rider_profiles SET status='suspended' WHERE user_id=$1", users["rider"])
	check("rider", "GET", fmt.Sprintf("/api/rider/deliveries/%d", delivery.ID), 403)
	exec("UPDATE rider_profiles SET status='approved' WHERE user_id=$1", users["rider"])
	reject("UPDATE deliveries SET status='delivered',delivered_at=NOW() WHERE id=$1", delivery.ID)
	exec("UPDATE deliveries SET status='picked_up' WHERE id=$1", delivery.ID)

	// Reassignment after picked_up must fail with 422
	w = request("vendor", "POST", assignPath, fmt.Sprintf(`{"rider_id":%d}`, users["otherRider"]))
	if w.Code != 422 {
		t.Fatalf("reassignment after picked_up: got %d want 422", w.Code)
	}
	w = request("admin", "POST", adminAssignPath, fmt.Sprintf(`{"rider_id":%d}`, users["otherRider"]))
	if w.Code != 422 {
		t.Fatalf("admin reassignment after picked_up: got %d want 422", w.Code)
	}
	reject("UPDATE deliveries SET rider_id=$2 WHERE id=$1", delivery.ID, users["otherRider"])
	reject("UPDATE deliveries SET status='cancelled' WHERE id=$1", delivery.ID)
	exec("UPDATE deliveries SET status='delivered',delivered_at=NOW() WHERE id=$1", delivery.ID)
	reject("UPDATE deliveries SET status='assigned',delivered_at=NULL WHERE id=$1", delivery.ID)
	w = check("customer", "GET", fmt.Sprintf("/api/customer/orders/%d", order), 200)
	var completedTracking struct {
		Delivery *struct {
			ID         int64   `json:"id"`
			Status     string  `json:"status"`
			RiderName  *string `json:"rider_name"`
			RiderPhone *string `json:"rider_phone"`
		} `json:"delivery"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &completedTracking); err != nil {
		t.Fatal(err)
	}
	if completedTracking.Delivery == nil || completedTracking.Delivery.RiderPhone != nil {
		t.Fatalf("expected rider_phone redacted after delivery completion: %+v", completedTracking.Delivery)
	}
	for _, terminal := range []string{"cancelled", "failed"} {
		terminalOrder := id("INSERT INTO orders(customer_id,vendor_id,address_id,status,total,delivery_address) VALUES($1,$2,$3,'confirmed',1000,'Street') RETURNING id", users["customer"], vendor, address)
		if terminal == "failed" {
			exec("UPDATE deliveries SET status='assigned',rider_id=$2 WHERE order_id=$1", terminalOrder, users["rider"])
		}
		exec("UPDATE deliveries SET status=$2 WHERE order_id=$1", terminalOrder, terminal)
		terminalDeliveryID := id("SELECT id FROM deliveries WHERE order_id=$1", terminalOrder)
		w = request("vendor", "POST", fmt.Sprintf("/api/vendor/deliveries/%d/assign", terminalDeliveryID), fmt.Sprintf(`{"rider_id":%d}`, users["rider"]))
		if w.Code != 422 {
			t.Fatalf("assign %s delivery: got %d want 422", terminal, w.Code)
		}
		w = check("customer", "GET", fmt.Sprintf("/api/customer/orders/%d", terminalOrder), 200)
		var terminalTracking struct {
			Delivery *struct {
				ID         int64   `json:"id"`
				Status     string  `json:"status"`
				RiderName  *string `json:"rider_name"`
				RiderPhone *string `json:"rider_phone"`
			} `json:"delivery"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &terminalTracking); err != nil {
			t.Fatal(err)
		}
		if terminalTracking.Delivery == nil || terminalTracking.Delivery.RiderPhone != nil {
			t.Fatalf("expected rider_phone redacted for %s delivery: %+v", terminal, terminalTracking.Delivery)
		}
		reject("UPDATE deliveries SET status='assigned',rider_id=$2 WHERE order_id=$1", terminalOrder, users["rider"])
	}
	product := id("INSERT INTO products(vendor_id,name,price) VALUES($1,'Snapshot cylinder',1000) RETURNING id", vendor)
	exec("INSERT INTO vendor_inventory(product_id,vendor_id,quantity) VALUES($1,$2,10)", product, vendor)
	for _, hasCoordinates := range []bool{true, false} {
		t.Run(fmt.Sprintf("checkout_snapshot_coordinates_%t", hasCoordinates), func(t *testing.T) {
			var latitude, longitude any
			if hasCoordinates {
				latitude, longitude = -1.2, 36.8
			}
			savedAddress := id("INSERT INTO addresses(user_id,address_line,city,latitude,longitude) VALUES($1,'Original destination','Nairobi',$2,$3) RETURNING id", users["customer"], latitude, longitude)
			w := request("customer", "POST", "/api/customer/checkout", fmt.Sprintf(`{"address_id":%d,"items":[{"product_id":%d,"quantity":1}]}`, savedAddress, product))
			if w.Code != 201 {
				t.Fatalf("checkout: %d %s", w.Code, w.Body.String())
			}
			var placed struct {
				Order struct {
					ID int64 `json:"id"`
				} `json:"order"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &placed); err != nil {
				t.Fatal(err)
			}
			// Edit both address text and coordinates before vendor confirmation.
			w = request("customer", "PATCH", fmt.Sprintf("/api/customer/addresses/%d", savedAddress), `{"address_line":"New destination","city":"Mombasa","latitude":0,"longitude":0}`)
			if w.Code != 200 {
				t.Fatalf("edit address: %d %s", w.Code, w.Body.String())
			}
			check("vendor", "POST", fmt.Sprintf("/api/vendor/orders/%d/confirm", placed.Order.ID), 200)
			orderSnapshot, err := dbsqlc.New(pool).GetOrder(ctx, placed.Order.ID)
			if err != nil {
				t.Fatal(err)
			}
			var deliveryID int64
			if err := pool.QueryRow(ctx, "SELECT id FROM deliveries WHERE order_id=$1", placed.Order.ID).Scan(&deliveryID); err != nil {
				t.Fatal(err)
			}
			w = check("customer", "GET", fmt.Sprintf("/api/customer/deliveries/%d", deliveryID), 200)
			var got struct {
				Delivery dbsqlc.Delivery `json:"delivery"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			d := got.Delivery
			if orderSnapshot.DeliveryAddress != "Original destination, Nairobi" || d.DropoffAddress != orderSnapshot.DeliveryAddress {
				t.Fatal("address edit changed the checkout destination text")
			}
			if d.DropoffLatitude.Valid != hasCoordinates || d.DropoffLongitude.Valid != hasCoordinates || orderSnapshot.DeliveryLatitude.Valid != hasCoordinates || orderSnapshot.DeliveryLongitude.Valid != hasCoordinates {
				t.Fatal("address edit changed coordinate availability")
			}
			if hasCoordinates {
				lat, err := d.DropoffLatitude.Float64Value()
				if err != nil || lat.Float64 != -1.2 {
					t.Fatal("delivery lost original latitude", err)
				}
				lon, err := d.DropoffLongitude.Float64Value()
				if err != nil || lon.Float64 != 36.8 {
					t.Fatal("delivery lost original longitude", err)
				}
				orderLat, err := orderSnapshot.DeliveryLatitude.Float64Value()
				if err != nil || orderLat != lat {
					t.Fatal("order latitude differs from delivery", err)
				}
				orderLon, err := orderSnapshot.DeliveryLongitude.Float64Value()
				if err != nil || orderLon != lon {
					t.Fatal("order longitude differs from delivery", err)
				}
			}
		})
	}
	// Invalid eligibility must roll back the order confirmation too.
	missingAddress := id("INSERT INTO orders(customer_id,vendor_id,total,delivery_address) VALUES($1,$2,1000,'Legacy') RETURNING id", users["customer"], vendor)
	check("vendor", "POST", fmt.Sprintf("/api/vendor/orders/%d/confirm", missingAddress), 403)
	reject("UPDATE orders SET status='confirmed' WHERE id=$1", missingAddress)
	inactiveOrder := id("INSERT INTO orders(customer_id,vendor_id,address_id,total,delivery_address) VALUES($1,$2,$3,1000,'Street') RETURNING id", users["customer"], vendor, address)
	exec("UPDATE vendors SET is_active=FALSE WHERE id=$1", vendor)
	check("vendor", "POST", fmt.Sprintf("/api/vendor/orders/%d/confirm", inactiveOrder), 403)
	reject("UPDATE orders SET status='confirmed' WHERE id=$1", inactiveOrder)
	var state string
	if err := pool.QueryRow(ctx, "SELECT status FROM orders WHERE id=$1", inactiveOrder).Scan(&state); err != nil || state != "pending" {
		t.Fatal("failed creation did not roll back confirmation", err)
	}
}
