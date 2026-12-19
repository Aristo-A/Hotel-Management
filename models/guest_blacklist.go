package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// GuestBlacklist represents a cross-property restricted guest record
type GuestBlacklist struct {
	ID            string    `gorm:"type:uuid;primaryKey" json:"id"`
	Name          string    `gorm:"size:150;not null" json:"name"`
	Email         string    `gorm:"size:150;index" json:"email"`
	Phone         string    `gorm:"size:50;index" json:"phone"`
	Reason        string    `gorm:"type:text;not null" json:"reason"`
	HotelLocation string    `gorm:"size:150;default:'All Group Properties'" json:"hotelLocation"`
	CreatedBy     *string   `gorm:"type:uuid" json:"createdBy,omitempty"`
	CreatedAt     time.Time `gorm:"autoCreateTime" json:"createdAt"`
}

func (g *GuestBlacklist) BeforeCreate(tx *gorm.DB) error {
	if g.ID == "" {
		g.ID = uuid.New().String()
	}
	if g.HotelLocation == "" {
		g.HotelLocation = "All Group Properties"
	}
	return nil
}

func (GuestBlacklist) TableName() string {
	return "guest_blacklist"
}
