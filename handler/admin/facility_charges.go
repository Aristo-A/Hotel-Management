package admin

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"hotel-backend/database"
	"hotel-backend/models"
	"hotel-backend/util"

	"github.com/gin-gonic/gin"
)

var validFacilityCategories = map[string]bool{
	"bar":           true,
	"swimming":      true,
	"swimming_pool": true,
	"restaurant":    true,
	"spa":           true,
	"laundry":       true,
	"minibar":       true,
	"room_service":  true,
	"gym":           true,
	"transport":     true,
	"other":         true,
}

// FacilityChargeDTO formats facility charge items for the folio
type FacilityChargeDTO struct {
	ID                string     `json:"id"`
	ReservationID     string     `json:"reservationId"`
	RoomID            *string    `json:"roomId,omitempty"`
	BookingReference  string     `json:"bookingReference"`
	GuestName         string     `json:"guestName"`
	RoomNumber        string     `json:"roomNumber"`
	Category          string     `json:"category"`
	Description       string     `json:"description"`
	Amount            float64    `json:"amount"`
	SentToFrontDeskAt *time.Time `json:"sentToFrontDeskAt,omitempty"`
	RecordedAt        time.Time  `json:"recordedAt"`
	ChargedAt         time.Time  `json:"chargedAt"`
	RecordedBy        string     `json:"recordedBy"`
	ChargedBy         string     `json:"chargedBy"`
	Currency          string     `json:"currency"`
}

// CreateFacilityChargeRequest payload
type CreateFacilityChargeRequest struct {
	ReservationID   string  `json:"reservationId" binding:"required"`
	Category        string  `json:"category" binding:"required"`
	Description     string  `json:"description" binding:"required"`
	Amount          float64 `json:"amount" binding:"required,gt=0"`
	SendToFrontDesk bool    `json:"sendToFrontDesk"`
}

// UpdateFacilityChargeRequest payload
type UpdateFacilityChargeRequest struct {
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Amount      float64 `json:"amount"`
}

func buildFacilityChargeDTO(fc *models.FacilityCharge, hotelID string) FacilityChargeDTO {
	guestName := "Guest"
	bookingRef := ""
	roomNum := ""
	roomID := fc.RoomID

	var resv models.Reservation
	if err := database.DB.Preload("Room").Where("id = ? AND hotel_id = ?", fc.ReservationID, hotelID).First(&resv).Error; err == nil {
		guestName = resv.GuestName
		bookingRef = resv.BookingReference
		if roomID == nil {
			roomID = resv.RoomID
		}
		if resv.Room != nil {
			roomNum = resv.Room.RoomNumber
		}
	}

	recordedBy := fc.ChargedBy
	if recordedBy == "" {
		recordedBy = "Front Desk Staff"
	}

	return FacilityChargeDTO{
		ID:                fc.ID,
		ReservationID:     fc.ReservationID,
		RoomID:            roomID,
		BookingReference:  bookingRef,
		GuestName:         guestName,
		RoomNumber:        roomNum,
		Category:          fc.Category,
		Description:       fc.Description,
		Amount:            fc.Amount,
		SentToFrontDeskAt: fc.SentToFrontDeskAt,
		RecordedAt:        fc.ChargedAt,
		ChargedAt:         fc.ChargedAt,
		RecordedBy:        recordedBy,
		ChargedBy:         recordedBy,
		Currency:          "INR",
	}
}

// GetFacilityCharges lists running incidental charges for checked-in guests
// GET /api/admin/facility-charges
// GET /api/v1/hotel/facility-charges
func GetFacilityCharges(c *gin.Context) {
	hotelID := c.GetString("hotelID")
	if hotelID == "" {
		util.SendError(c, http.StatusUnauthorized, "Missing property tenant context")
		return
	}

	reservationID := strings.TrimSpace(c.Query("reservationId"))
	categoryFilter := strings.TrimSpace(c.Query("category"))
	search := strings.TrimSpace(c.Query("search"))

	query := database.DB.Where("hotel_id = ?", hotelID)
	if reservationID != "" {
		query = query.Where("reservation_id = ?", reservationID)
	}
	if categoryFilter != "" && !strings.EqualFold(categoryFilter, "all") {
		query = query.Where("LOWER(category) = ?", strings.ToLower(categoryFilter))
	}
	if search != "" {
		s := "%" + strings.ToLower(search) + "%"
		query = query.Where("LOWER(description) LIKE ? OR LOWER(category) LIKE ?", s, s)
	}

	var charges []models.FacilityCharge
	if err := query.Order("charged_at desc").Find(&charges).Error; err != nil {
		util.SendError(c, http.StatusInternalServerError, "Unable to retrieve facility charges. Please try again.")
		return
	}

	dtos := make([]FacilityChargeDTO, 0, len(charges))
	for i := range charges {
		dtos = append(dtos, buildFacilityChargeDTO(&charges[i], hotelID))
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    dtos,
		"charges": dtos,
		"total":   len(dtos),
	})
}

// CreateFacilityCharge posts a new facility charge and updates the reservation's running bill
// POST /api/admin/facility-charges
// POST /api/v1/hotel/facility-charges
func CreateFacilityCharge(c *gin.Context) {
	hotelID := c.GetString("hotelID")
	if hotelID == "" {
		util.SendError(c, http.StatusUnauthorized, "Missing property tenant context")
		return
	}

	var req CreateFacilityChargeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		util.SendBindingError(c, err)
		return
	}

	var resv models.Reservation
	if err := database.DB.Preload("Room").Where("id = ? AND hotel_id = ?", req.ReservationID, hotelID).First(&resv).Error; err != nil {
		util.SendError(c, http.StatusNotFound, "Reservation not found in this hotel property")
		return
	}

	if resv.Status == "cancelled" {
		util.SendError(c, http.StatusBadRequest, "Cannot post facility charges to a cancelled reservation")
		return
	}
	if resv.Status == "checked_out" {
		util.SendError(c, http.StatusBadRequest, "Cannot post facility charges to an already checked-out reservation")
		return
	}

	cat := strings.ToLower(strings.TrimSpace(req.Category))
	desc := strings.TrimSpace(req.Description)
	if cat == "" || desc == "" {
		util.SendError(c, http.StatusBadRequest, "Charge category and description cannot be empty")
		return
	}
	if !validFacilityCategories[cat] {
		util.SendError(c, http.StatusBadRequest, fmt.Sprintf("Unsupported facility category '%s'", cat))
		return
	}

	chargedBy := "Front Desk"
	var uid *string
	if val, exists := c.Get("userID"); exists {
		if s, ok := val.(string); ok && s != "" {
			uid = &s
			var user models.User
			if err := database.DB.Where("id = ?", s).First(&user).Error; err == nil {
				chargedBy = user.Name
			}
		}
	}

	now := time.Now()
	var sentAt *time.Time
	if req.SendToFrontDesk {
		sentAt = &now
	}

	charge := models.FacilityCharge{
		HotelID:           hotelID,
		ReservationID:     resv.ID,
		RoomID:            resv.RoomID,
		ChargedByUserID:   uid,
		ChargedBy:         chargedBy,
		Category:          cat,
		Description:       desc,
		Amount:            math.Round(req.Amount*100) / 100,
		SentToFrontDeskAt: sentAt,
		ChargedAt:         now,
	}

	if err := database.DB.Create(&charge).Error; err != nil {
		util.SendError(c, http.StatusInternalServerError, "Unable to record facility charge. Please try again.")
		return
	}

	// Add matching line item to linked bill and recalculate totals
	var bill models.Bill
	if err := database.DB.Where("reservation_id = ? AND hotel_id = ?", resv.ID, hotelID).First(&bill).Error; err == nil {
		itemDesc := fmt.Sprintf("%s (%s)", charge.Description, charge.Category)
		database.DB.Create(&models.BillItem{
			BillID:      bill.ID,
			Description: itemDesc,
			Quantity:    1,
			UnitPrice:   charge.Amount,
			Amount:      charge.Amount,
		})
		ApplyBillSubtotalDelta(&bill, charge.Amount)
	}

	database.DB.Create(&models.ActivityLog{
		HotelID: &hotelID,
		UserID:  uid,
		Action:  "FACILITY_CHARGE",
		Details: fmt.Sprintf("Recorded charge of ₹%.2f for %s (Ref: %s)", charge.Amount, charge.Category, resv.BookingReference),
	})

	dto := buildFacilityChargeDTO(&charge, hotelID)
	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"message": "Facility charge added successfully",
		"data":    dto,
		"charge":  dto,
	})
}

// UpdateFacilityCharge atomically updates category, description, or amount and recalculates the linked bill folio
// PUT /api/admin/facility-charges/:id
// PUT /api/v1/hotel/facility-charges/:id
func UpdateFacilityCharge(c *gin.Context) {
	hotelID := c.GetString("hotelID")
	if hotelID == "" {
		util.SendError(c, http.StatusUnauthorized, "Missing property tenant context")
		return
	}

	chargeID := c.Param("id")
	var charge models.FacilityCharge
	if err := database.DB.Where("id = ? AND hotel_id = ?", chargeID, hotelID).First(&charge).Error; err != nil {
		util.SendError(c, http.StatusNotFound, "Facility charge not found")
		return
	}

	var resv models.Reservation
	if err := database.DB.Where("id = ? AND hotel_id = ?", charge.ReservationID, hotelID).First(&resv).Error; err == nil {
		if resv.Status == "cancelled" || resv.Status == "checked_out" {
			util.SendError(c, http.StatusBadRequest, fmt.Sprintf("Cannot update charges for a reservation in '%s' status", resv.Status))
			return
		}
	}

	var req UpdateFacilityChargeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		util.SendBindingError(c, err)
		return
	}

	oldItemDesc := fmt.Sprintf("%s (%s)", charge.Description, charge.Category)
	oldAmount := charge.Amount

	if strings.TrimSpace(req.Category) != "" {
		cat := strings.ToLower(strings.TrimSpace(req.Category))
		if !validFacilityCategories[cat] {
			util.SendError(c, http.StatusBadRequest, fmt.Sprintf("Unsupported facility category '%s'", cat))
			return
		}
		charge.Category = cat
	}
	if strings.TrimSpace(req.Description) != "" {
		charge.Description = strings.TrimSpace(req.Description)
	}
	if req.Amount < 0 {
		util.SendError(c, http.StatusBadRequest, "Charge amount cannot be negative")
		return
	}
	if req.Amount > 0 {
		charge.Amount = math.Round(req.Amount*100) / 100
	}

	if err := database.DB.Save(&charge).Error; err != nil {
		util.SendError(c, http.StatusInternalServerError, "Unable to update facility charge. Please try again.")
		return
	}

	// Update linked bill item and recalculate bill totals with 12% GST
	var bill models.Bill
	if err := database.DB.Where("reservation_id = ? AND hotel_id = ?", charge.ReservationID, hotelID).First(&bill).Error; err == nil {
		newItemDesc := fmt.Sprintf("%s (%s)", charge.Description, charge.Category)
		var existingItem models.BillItem
		if errItem := database.DB.Where("bill_id = ? AND description = ? AND amount = ?", bill.ID, oldItemDesc, oldAmount).First(&existingItem).Error; errItem == nil {
			existingItem.Description = newItemDesc
			existingItem.UnitPrice = charge.Amount
			existingItem.Amount = charge.Amount
			database.DB.Save(&existingItem)
		} else {
			database.DB.Create(&models.BillItem{
				BillID:      bill.ID,
				Description: newItemDesc,
				Quantity:    1,
				UnitPrice:   charge.Amount,
				Amount:      charge.Amount,
			})
		}
		ApplyBillSubtotalDelta(&bill, charge.Amount-oldAmount)
	}

	dto := buildFacilityChargeDTO(&charge, hotelID)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Facility charge updated and folio recalculated",
		"data":    dto,
		"charge":  dto,
	})
}

// SendFacilityChargeToFrontDesk marks a facility charge as dispatched to the front desk bill
// PATCH /api/admin/facility-charges/:id/send-front-desk
// PATCH /api/v1/hotel/facility-charges/:id/send-front-desk
func SendFacilityChargeToFrontDesk(c *gin.Context) {
	hotelID := c.GetString("hotelID")
	if hotelID == "" {
		util.SendError(c, http.StatusUnauthorized, "Missing property tenant context")
		return
	}

	chargeID := c.Param("id")
	var charge models.FacilityCharge
	if err := database.DB.Where("id = ? AND hotel_id = ?", chargeID, hotelID).First(&charge).Error; err != nil {
		util.SendError(c, http.StatusNotFound, "Facility charge not found")
		return
	}

	now := time.Now()
	charge.SentToFrontDeskAt = &now
	if err := database.DB.Model(&charge).Update("sent_to_front_desk_at", &now).Error; err != nil {
		util.SendError(c, http.StatusInternalServerError, "Unable to mark facility charge as dispatched. Please try again.")
		return
	}

	dto := buildFacilityChargeDTO(&charge, hotelID)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Facility charge dispatched to Front Desk folio",
		"data":    dto,
		"charge":  dto,
	})
}

// DeleteFacilityCharge deletes an erroneous incidental charge
// DELETE /api/admin/facility-charges/:id
// DELETE /api/v1/hotel/facility-charges/:id
func DeleteFacilityCharge(c *gin.Context) {
	hotelID := c.GetString("hotelID")
	if hotelID == "" {
		util.SendError(c, http.StatusUnauthorized, "Missing property tenant context")
		return
	}

	chargeID := c.Param("id")
	var charge models.FacilityCharge
	if err := database.DB.Where("id = ? AND hotel_id = ?", chargeID, hotelID).First(&charge).Error; err != nil {
		util.SendError(c, http.StatusNotFound, "Facility charge not found")
		return
	}

	if err := database.DB.Delete(&charge).Error; err != nil {
		util.SendError(c, http.StatusInternalServerError, "Unable to remove facility charge. Please try again.")
		return
	}

	var bill models.Bill
	if err := database.DB.Where("reservation_id = ? AND hotel_id = ?", charge.ReservationID, hotelID).First(&bill).Error; err == nil {
		itemDesc := fmt.Sprintf("%s (%s)", charge.Description, charge.Category)
		database.DB.Where("bill_id = ? AND description = ? AND amount = ?", bill.ID, itemDesc, charge.Amount).Delete(&models.BillItem{})
		ApplyBillSubtotalDelta(&bill, -charge.Amount)
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Facility charge removed successfully",
	})
}
