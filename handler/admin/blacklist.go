package admin

import (
	"fmt"
	"net/http"
	"net/mail"
	"strings"

	"hotel-backend/database"
	"hotel-backend/models"
	"hotel-backend/util"

	"github.com/gin-gonic/gin"
)

// CreateBlacklistRequest payload for flagging a guest on the cross-property blacklist
type CreateBlacklistRequest struct {
	Name          string `json:"name" binding:"required"`
	Email         string `json:"email"`
	Phone         string `json:"phone"`
	Reason        string `json:"reason" binding:"required"`
	HotelLocation string `json:"hotelLocation"`
}

// GetBlacklist returns all entries on the cross-property guest blacklist
// GET /api/admin/blacklist
// GET /api/v1/hotel/blacklist
func GetBlacklist(c *gin.Context) {
	search := strings.TrimSpace(c.Query("search"))
	query := database.DB.Model(&models.GuestBlacklist{})
	if search != "" {
		s := "%" + strings.ToLower(search) + "%"
		query = query.Where("LOWER(name) LIKE ? OR LOWER(email) LIKE ? OR LOWER(phone) LIKE ? OR LOWER(reason) LIKE ?", s, s, s, s)
	}

	var entries []models.GuestBlacklist
	if err := query.Order("created_at desc").Find(&entries).Error; err != nil {
		util.SendError(c, http.StatusInternalServerError, "Unable to retrieve guest blacklist. Please try again.")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"data":      entries,
		"blacklist": entries,
		"total":     len(entries),
	})
}

// CreateBlacklistEntry adds a guest to the cross-property blacklist
// POST /api/admin/blacklist
// POST /api/v1/hotel/blacklist
func CreateBlacklistEntry(c *gin.Context) {
	hotelID := c.GetString("hotelID")
	var req CreateBlacklistRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		util.SendBindingError(c, err)
		return
	}

	name := strings.TrimSpace(req.Name)
	reason := strings.TrimSpace(req.Reason)
	email := strings.ToLower(strings.TrimSpace(req.Email))
	phone := strings.TrimSpace(req.Phone)

	if name == "" {
		util.SendError(c, http.StatusBadRequest, "Guest name is required")
		return
	}
	if reason == "" {
		util.SendError(c, http.StatusBadRequest, "Reason for blacklisting is required")
		return
	}
	if email == "" && phone == "" {
		util.SendError(c, http.StatusBadRequest, "Please provide at least an email address or phone number for matching")
		return
	}
	if email != "" {
		if _, err := mail.ParseAddress(email); err != nil {
			util.SendError(c, http.StatusBadRequest, "Please provide a valid email address")
			return
		}
	}

	location := strings.TrimSpace(req.HotelLocation)
	if location == "" {
		location = "All Group Properties"
	}

	var uid *string
	if val, ok := c.Get("userID"); ok {
		if s, isStr := val.(string); isStr && s != "" {
			uid = &s
		}
	}

	entry := models.GuestBlacklist{
		Name:          name,
		Email:         email,
		Phone:         phone,
		Reason:        reason,
		HotelLocation: location,
		CreatedBy:     uid,
	}

	if err := database.DB.Create(&entry).Error; err != nil {
		util.SendError(c, http.StatusInternalServerError, "Unable to add guest to blacklist. Please try again.")
		return
	}

	var hIDPtr *string
	if hotelID != "" {
		hIDPtr = &hotelID
	}
	database.DB.Create(&models.ActivityLog{
		HotelID: hIDPtr,
		UserID:  uid,
		Action:  "blacklist_add",
		Details: fmt.Sprintf("Added %s (%s / %s) to guest blacklist: %s", entry.Name, entry.Email, entry.Phone, entry.Reason),
	})

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"message": "Guest added to property group blacklist",
		"data":    entry,
		"entry":   entry,
	})
}

// DeleteBlacklistEntry removes a guest from the cross-property blacklist
// DELETE /api/admin/blacklist/:id
// DELETE /api/v1/hotel/blacklist/:id
func DeleteBlacklistEntry(c *gin.Context) {
	id := c.Param("id")
	hotelID := c.GetString("hotelID")

	var entry models.GuestBlacklist
	if err := database.DB.Where("id = ?", id).First(&entry).Error; err != nil {
		util.SendError(c, http.StatusNotFound, "Blacklist entry not found")
		return
	}

	if err := database.DB.Delete(&entry).Error; err != nil {
		util.SendError(c, http.StatusInternalServerError, "Unable to remove guest from blacklist. Please try again.")
		return
	}

	var uid *string
	if val, ok := c.Get("userID"); ok {
		if s, isStr := val.(string); isStr && s != "" {
			uid = &s
		}
	}
	var hIDPtr *string
	if hotelID != "" {
		hIDPtr = &hotelID
	}
	database.DB.Create(&models.ActivityLog{
		HotelID: hIDPtr,
		UserID:  uid,
		Action:  "blacklist_remove",
		Details: fmt.Sprintf("Removed %s from guest blacklist", entry.Name),
	})

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Guest removed from blacklist successfully",
	})
}
