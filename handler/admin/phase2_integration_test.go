package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hotel-backend/database"
	"hotel-backend/middleware"
	"hotel-backend/models"

	"github.com/gin-gonic/gin"
)

func setupPhase2Router() {
	testRouter = gin.New()
	adminGroup := testRouter.Group("/api/admin")
	adminGroup.Use(middleware.RequireAuth(), middleware.RequireRole("hotel_admin"), middleware.RequireTenant())
	{
		// Categories
		adminGroup.POST("/room-categories", CreateCategory)
		adminGroup.PUT("/room-categories/:id", UpdateCategory)

		// Reservations
		adminGroup.POST("/reservations", CreateReservation)
		adminGroup.PATCH("/reservations/:id/check-in", CheckIn)

		// Housekeeping
		adminGroup.PATCH("/housekeeping/:roomId", UpdateHousekeepingTask)

		// Facility Charges
		adminGroup.POST("/facility-charges", CreateFacilityCharge)
		adminGroup.PUT("/facility-charges/:id", UpdateFacilityCharge)
		adminGroup.PATCH("/facility-charges/:id/send-front-desk", SendFacilityChargeToFrontDesk)

		// Billing / Payments
		adminGroup.POST("/bills/:id/payments", CreateBillPaymentByBillID)

		// Blacklist
		adminGroup.GET("/blacklist", GetBlacklist)
		adminGroup.POST("/blacklist", CreateBlacklistEntry)
		adminGroup.DELETE("/blacklist/:id", DeleteBlacklistEntry)

		// Night Audit
		adminGroup.GET("/reports/night-audit", GetNightAuditReport)
	}
}

func TestPhase2_Categories_MealPlanRates_And_Tax(t *testing.T) {
	setupInventoryTestDB(t)
	setupPhase2Router()

	payload := map[string]interface{}{
		"name":         "Luxury Ocean Suite",
		"description":  "Panoramic sea view suite",
		"defaultRate":  8500,
		"epRate":       0,
		"cpRate":       600,
		"mapRate":      1200,
		"apRate":       1800,
		"maxOccupancy": 4,
		"bedType":      "King",
		"roomSize":     48,
	}
	body, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, "/api/admin/room-categories", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+hotelAJWT)
	w := httptest.NewRecorder()
	testRouter.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", w.Code, w.Body.String())
	}

	var res map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &res)
	cat := res["data"].(map[string]interface{})

	if cat["cpRate"].(float64) != 600 || cat["mapRate"].(float64) != 1200 || cat["apRate"].(float64) != 1800 {
		t.Errorf("unexpected meal plan rates returned: %+v", cat)
	}
	// 8500 * 0.12 = 1020, totalWithTax = 9520
	if cat["taxAmount"].(float64) != 1020 || cat["totalWithTax"].(float64) != 9520 {
		t.Errorf("expected taxAmount=1020 and totalWithTax=9520, got tax=%v, total=%v", cat["taxAmount"], cat["totalWithTax"])
	}
}

func TestPhase2_CheckIn_CleanRoomGuard_And_KYC(t *testing.T) {
	setupInventoryTestDB(t)
	setupPhase2Router()

	now := time.Now()
	today := now.Format("2006-01-02")
	tomorrow := now.AddDate(0, 0, 1).Format("2006-01-02")

	// Create reservation
	resvPayload := map[string]interface{}{
		"roomId":     seededRoomAID,
		"guestName":  "Aarav Kapoor",
		"guestEmail": "aarav@example.in",
		"guestPhone": "+91 98111 22334",
		"checkIn":    today,
		"checkOut":   tomorrow,
		"adults":     2,
		"children":   1,
		"numGuests":  3,
		"mealPlan":   "CP",
	}
	// Update seededCatA maxOccupancy to 4 so 3 guests are allowed
	database.DB.Model(&models.RoomCategory{}).Where("id = ?", seededCatAID).Update("max_occupancy", 4)

	body, _ := json.Marshal(resvPayload)
	req, _ := http.NewRequest(http.MethodPost, "/api/admin/reservations", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+hotelAJWT)
	w := httptest.NewRecorder()
	testRouter.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", w.Code, w.Body.String())
	}

	var createRes map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &createRes)
	resvData := createRes["data"].(map[string]interface{})
	resvID := resvData["id"].(string)

	// Verify CP meal plan calculation: Room 5500 + (500 * 2 adults) = 6500 subtotal -> +12% GST (780) = 7280
	if resvData["subtotal"].(float64) != 6500 || resvData["totalAmount"].(float64) != 7280 {
		t.Errorf("expected subtotal=6500, totalAmount=7280 with CP plan, got subtotal=%v, total=%v", resvData["subtotal"], resvData["totalAmount"])
	}

	// 1. Mark room dirty -> check-in MUST be blocked (409)
	database.DB.Model(&models.Room{}).Where("id = ?", seededRoomAID).Update("status", "dirty")
	reqDirty, _ := http.NewRequest(http.MethodPatch, "/api/admin/reservations/"+resvID+"/check-in", nil)
	reqDirty.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wDirty := httptest.NewRecorder()
	testRouter.ServeHTTP(wDirty, reqDirty)
	if wDirty.Code != http.StatusConflict {
		t.Errorf("expected 409 Conflict checking into dirty room, got %d: %s", wDirty.Code, wDirty.Body.String())
	}

	// 2. Room status available, BUT latest housekeeping log is 'pending' -> check-in MUST still be blocked (409)
	database.DB.Model(&models.Room{}).Where("id = ?", seededRoomAID).Update("status", "available")
	database.DB.Create(&models.HousekeepingLog{
		RoomID:   seededRoomAID,
		HotelID:  hotelAID,
		HkStatus: "pending",
		Notes:    "Needs inspection",
	})
	reqPendLog, _ := http.NewRequest(http.MethodPatch, "/api/admin/reservations/"+resvID+"/check-in", nil)
	reqPendLog.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wPendLog := httptest.NewRecorder()
	testRouter.ServeHTTP(wPendLog, reqPendLog)
	if wPendLog.Code != http.StatusConflict {
		t.Errorf("expected 409 Conflict when latest housekeeping log is not clean, got %d", wPendLog.Code)
	}

	// 3. Complete housekeeping -> clean log -> Check-in with KYC payload succeeds
	hkBody, _ := json.Marshal(map[string]string{"taskStatus": "completed", "assignedTo": "Meena"})
	reqHK, _ := http.NewRequest(http.MethodPatch, "/api/admin/housekeeping/"+seededRoomAID, bytes.NewBuffer(hkBody))
	reqHK.Header.Set("Content-Type", "application/json")
	reqHK.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wHK := httptest.NewRecorder()
	testRouter.ServeHTTP(wHK, reqHK)
	if wHK.Code != http.StatusOK {
		t.Fatalf("expected 200 on housekeeping completion, got %d", wHK.Code)
	}

	kycPayload := map[string]interface{}{
		"nationality":    "Indian",
		"isForeignGuest": false,
		"idType":         "Aadhaar",
		"idNumber":       "1234-5678-9012",
		"bagsCount":      3,
		"foodPreference": "Vegetarian",
		"extraServices":  []string{"Baby Crib", "Quiet Room"},
		"paymentMode":    "upi",
		"creditLimit":    30000,
		"notes":          "ID verified at front desk",
	}
	kycBody, _ := json.Marshal(kycPayload)
	reqClean, _ := http.NewRequest(http.MethodPatch, "/api/admin/reservations/"+resvID+"/check-in", bytes.NewBuffer(kycBody))
	reqClean.Header.Set("Content-Type", "application/json")
	reqClean.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wClean := httptest.NewRecorder()
	testRouter.ServeHTTP(wClean, reqClean)
	if wClean.Code != http.StatusOK {
		t.Fatalf("expected 200 OK checking into clean room, got %d: %s", wClean.Code, wClean.Body.String())
	}

	var checkedInRes map[string]interface{}
	json.Unmarshal(wClean.Body.Bytes(), &checkedInRes)
	ciData := checkedInRes["data"].(map[string]interface{})
	if ciData["idNumber"] != "1234-5678-9012" || ciData["bagsCount"].(float64) != 3 || ciData["creditLimit"].(float64) != 30000 {
		t.Errorf("KYC fields not persisted cleanly: %+v", ciData)
	}
}

func TestPhase2_Facilities_Update_SendFrontDesk_And_NightAudit(t *testing.T) {
	setupInventoryTestDB(t)
	setupPhase2Router()

	now := time.Now()
	resv := models.Reservation{
		HotelID:          hotelAID,
		RoomID:           &seededRoomAID,
		BookingReference: "BK-2026-P2FAC",
		GuestName:        "Neha Singh",
		GuestEmail:       "neha@example.in",
		GuestPhone:       "+91 99887 76655",
		CheckIn:          now.AddDate(0, 0, -1),
		CheckOut:         now.AddDate(0, 0, 1),
		Nights:           2,
		RoomRate:         5000,
		TotalAmount:      11200,
		Status:           "checked_in",
	}
	database.DB.Create(&resv)

	bill := models.Bill{
		HotelID:       hotelAID,
		ReservationID: resv.ID,
		GuestName:     resv.GuestName,
		Subtotal:      10000,
		TaxRate:       0.12,
		TaxAmount:     1200,
		TotalAmount:   11200,
		Balance:       11200,
		Status:        "unpaid",
	}
	database.DB.Create(&bill)
	database.DB.Create(&models.BillItem{
		BillID:      bill.ID,
		Description: "Room charges",
		Quantity:    2,
		UnitPrice:   5000,
		Amount:      10000,
	})

	// 1. Create 'bar' facility charge (₹500)
	fcBody, _ := json.Marshal(map[string]interface{}{
		"reservationId": resv.ID,
		"category":      "bar",
		"description":   "Craft Beer",
		"amount":        500,
	})
	reqCreate, _ := http.NewRequest(http.MethodPost, "/api/admin/facility-charges", bytes.NewBuffer(fcBody))
	reqCreate.Header.Set("Content-Type", "application/json")
	reqCreate.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wCreate := httptest.NewRecorder()
	testRouter.ServeHTTP(wCreate, reqCreate)
	if wCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201 for bar charge, got %d: %s", wCreate.Code, wCreate.Body.String())
	}

	var createOut map[string]interface{}
	json.Unmarshal(wCreate.Body.Bytes(), &createOut)
	fcData := createOut["data"].(map[string]interface{})
	fcID := fcData["id"].(string)
	if fcData["roomId"] != seededRoomAID {
		t.Errorf("expected roomId=%s, got %v", seededRoomAID, fcData["roomId"])
	}

	// 2. PATCH .../send-front-desk
	reqSend, _ := http.NewRequest(http.MethodPatch, "/api/admin/facility-charges/"+fcID+"/send-front-desk", nil)
	reqSend.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wSend := httptest.NewRecorder()
	testRouter.ServeHTTP(wSend, reqSend)
	if wSend.Code != http.StatusOK {
		t.Fatalf("expected 200 for send-front-desk, got %d: %s", wSend.Code, wSend.Body.String())
	}
	var sendOut map[string]interface{}
	json.Unmarshal(wSend.Body.Bytes(), &sendOut)
	if sendOut["data"].(map[string]interface{})["sentToFrontDeskAt"] == nil {
		t.Errorf("expected sentToFrontDeskAt timestamp to be populated")
	}

	// 3. PUT .../facility-charges/:id -> change to swimming ₹1,000 -> Bill subtotal becomes 11000, Total 12320
	updBody, _ := json.Marshal(map[string]interface{}{
		"category":    "swimming",
		"description": "Poolside Cabana",
		"amount":      1000,
	})
	reqUpd, _ := http.NewRequest(http.MethodPut, "/api/admin/facility-charges/"+fcID, bytes.NewBuffer(updBody))
	reqUpd.Header.Set("Content-Type", "application/json")
	reqUpd.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wUpd := httptest.NewRecorder()
	testRouter.ServeHTTP(wUpd, reqUpd)
	if wUpd.Code != http.StatusOK {
		t.Fatalf("expected 200 for PUT facility charge, got %d: %s", wUpd.Code, wUpd.Body.String())
	}

	database.DB.First(&bill, "id = ?", bill.ID)
	if bill.Subtotal != 11000 || bill.TotalAmount != 12320 {
		t.Errorf("expected updated bill subtotal=11000, total=12320, got subtotal=%.2f, total=%.2f", bill.Subtotal, bill.TotalAmount)
	}

	// 4. Record payment with 'cheque'
	payBody, _ := json.Marshal(map[string]interface{}{
		"amount": 2320,
		"method": "cheque",
	})
	reqPay, _ := http.NewRequest(http.MethodPost, "/api/admin/bills/"+bill.ID+"/payments", bytes.NewBuffer(payBody))
	reqPay.Header.Set("Content-Type", "application/json")
	reqPay.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wPay := httptest.NewRecorder()
	testRouter.ServeHTTP(wPay, reqPay)
	if wPay.Code != http.StatusOK {
		t.Fatalf("expected 200 for cheque payment, got %d: %s", wPay.Code, wPay.Body.String())
	}

	// 5. Night Audit Report
	reqAudit, _ := http.NewRequest(http.MethodGet, "/api/admin/reports/night-audit?date="+now.Format("2006-01-02"), nil)
	reqAudit.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wAudit := httptest.NewRecorder()
	testRouter.ServeHTTP(wAudit, reqAudit)
	if wAudit.Code != http.StatusOK {
		t.Fatalf("expected 200 for night audit, got %d: %s", wAudit.Code, wAudit.Body.String())
	}

	var auditRes map[string]interface{}
	json.Unmarshal(wAudit.Body.Bytes(), &auditRes)
	auditData := auditRes["data"].(map[string]interface{})
	if auditData["occupiedYesterday"].(float64) < 1 {
		t.Errorf("expected occupiedYesterday >= 1, got %v", auditData["occupiedYesterday"])
	}
	if auditData["closedRevenueToday"].(float64) != 2320 {
		t.Errorf("expected closedRevenueToday=2320, got %v", auditData["closedRevenueToday"])
	}
	depts := auditData["departmentTotals"].(map[string]interface{})
	if depts["swimming"].(float64) != 1000 || depts["room"].(float64) != 10000 {
		t.Errorf("unexpected departmentTotals: %+v", depts)
	}
}

func TestPhase2_GuestBlacklist_Lifecycle_And_ReservationBlock(t *testing.T) {
	setupInventoryTestDB(t)
	setupPhase2Router()

	// 1. Add guest to blacklist
	blBody, _ := json.Marshal(map[string]interface{}{
		"name":          "Banned Guest",
		"email":         "banned@example.in",
		"phone":         "+91 90000 11111",
		"reason":        "Property damage in Goa branch",
		"hotelLocation": "Seaside Goa",
	})
	reqAdd, _ := http.NewRequest(http.MethodPost, "/api/admin/blacklist", bytes.NewBuffer(blBody))
	reqAdd.Header.Set("Content-Type", "application/json")
	reqAdd.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wAdd := httptest.NewRecorder()
	testRouter.ServeHTTP(wAdd, reqAdd)
	if wAdd.Code != http.StatusCreated {
		t.Fatalf("expected 201 on blacklist add, got %d: %s", wAdd.Code, wAdd.Body.String())
	}
	var addOut map[string]interface{}
	json.Unmarshal(wAdd.Body.Bytes(), &addOut)
	blID := addOut["data"].(map[string]interface{})["id"].(string)

	// 2. GET /api/admin/blacklist
	reqList, _ := http.NewRequest(http.MethodGet, "/api/admin/blacklist", nil)
	reqList.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wList := httptest.NewRecorder()
	testRouter.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusOK {
		t.Fatalf("expected 200 on blacklist get, got %d", wList.Code)
	}

	// 3. Attempt reservation with blacklisted email -> 403 Forbidden
	now := time.Now()
	resvBody, _ := json.Marshal(map[string]interface{}{
		"roomId":     seededRoomAID,
		"guestName":  "Banned Guest",
		"guestEmail": "banned@example.in",
		"guestPhone": "+91 90000 11111",
		"checkIn":    now.Format("2006-01-02"),
		"checkOut":   now.AddDate(0, 0, 2).Format("2006-01-02"),
		"numGuests":  1,
	})
	reqBook, _ := http.NewRequest(http.MethodPost, "/api/admin/reservations", bytes.NewBuffer(resvBody))
	reqBook.Header.Set("Content-Type", "application/json")
	reqBook.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wBook := httptest.NewRecorder()
	testRouter.ServeHTTP(wBook, reqBook)
	if wBook.Code != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden for blacklisted guest reservation, got %d: %s", wBook.Code, wBook.Body.String())
	}

	// 4. Delete blacklist entry -> booking should now succeed
	reqDel, _ := http.NewRequest(http.MethodDelete, "/api/admin/blacklist/"+blID, nil)
	reqDel.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wDel := httptest.NewRecorder()
	testRouter.ServeHTTP(wDel, reqDel)
	if wDel.Code != http.StatusOK {
		t.Fatalf("expected 200 on blacklist delete, got %d", wDel.Code)
	}

	reqBook2, _ := http.NewRequest(http.MethodPost, "/api/admin/reservations", bytes.NewBuffer(resvBody))
	reqBook2.Header.Set("Content-Type", "application/json")
	reqBook2.Header.Set("Authorization", "Bearer "+hotelAJWT)
	wBook2 := httptest.NewRecorder()
	testRouter.ServeHTTP(wBook2, reqBook2)
	if wBook2.Code != http.StatusCreated {
		t.Errorf("expected 201 after removing guest from blacklist, got %d: %s", wBook2.Code, wBook2.Body.String())
	}
}
