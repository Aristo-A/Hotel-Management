package util

import (
	"encoding/json"
	"math"
	"strings"
	"time"

	"hotel-backend/models"

	"gorm.io/gorm"
)

// NormalizeMealPlan normalizes and validates meal plan code (EP, CP, MAP, AP)
func NormalizeMealPlan(plan string) (string, bool) {
	p := strings.ToUpper(strings.TrimSpace(plan))
	if p == "" {
		return "EP", true
	}
	switch p {
	case "EP", "CP", "MAP", "AP":
		return p, true
	default:
		return "", false
	}
}

// MealPlanNightlyRate returns the per-adult nightly meal add-on from a room category
func MealPlanNightlyRate(cat *models.RoomCategory, planCode string) float64 {
	if cat == nil {
		switch planCode {
		case "CP":
			return 500
		case "MAP":
			return 1100
		case "AP":
			return 1600
		default:
			return 0
		}
	}
	switch planCode {
	case "EP":
		return math.Max(0, cat.EPRate)
	case "CP":
		if cat.CPRate > 0 {
			return cat.CPRate
		}
		return 500
	case "MAP":
		if cat.MAPRate > 0 {
			return cat.MAPRate
		}
		return 1100
	case "AP":
		if cat.APRate > 0 {
			return cat.APRate
		}
		return 1600
	default:
		return 0
	}
}

// GetSeasonForDate returns the season label and multiplier for a given check-in date
func GetSeasonForDate(t time.Time) (string, float64) {
	m := int(t.Month())
	if m == 12 || m == 1 || m == 4 || m == 5 {
		return "Peak / Festive Season (+25%)", 1.25
	}
	if m >= 7 && m <= 9 {
		return "Off-Peak / Monsoon (-15%)", 0.85
	}
	return "Standard Season", 1.0
}

// ParseStringList converts []string, []interface{}, JSON array string, or CSV string to JSON string and []string slice
func ParseStringList(val interface{}) (string, []string) {
	if val == nil {
		return "[]", []string{}
	}
	var out []string
	switch v := val.(type) {
	case []string:
		for _, s := range v {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
		}
	case []interface{}:
		for _, item := range v {
			if s, ok := item.(string); ok {
				if t := strings.TrimSpace(s); t != "" {
					out = append(out, t)
				}
			}
		}
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return "[]", []string{}
		}
		if strings.HasPrefix(trimmed, "[") {
			_ = json.Unmarshal([]byte(trimmed), &out)
		} else {
			for _, part := range strings.Split(trimmed, ",") {
				if t := strings.TrimSpace(part); t != "" {
					out = append(out, t)
				}
			}
		}
	}
	if out == nil {
		out = []string{}
	}
	b, _ := json.Marshal(out)
	return string(b), out
}

// DecodeStringList parses a stored JSON array or CSV string into []string
func DecodeStringList(raw string) []string {
	_, list := ParseStringList(raw)
	return list
}

// NormalizePhone strips spaces/dashes/punctuation for comparison
func NormalizePhone(phone string) string {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// FindBlacklistedGuest checks guest_blacklist by email or normalized phone
func FindBlacklistedGuest(db *gorm.DB, email, phone string) (*models.GuestBlacklist, error) {
	cleanEmail := strings.ToLower(strings.TrimSpace(email))
	cleanPhone := strings.TrimSpace(phone)
	digitsPhone := NormalizePhone(cleanPhone)

	if cleanEmail == "" && cleanPhone == "" {
		return nil, nil
	}

	var entries []models.GuestBlacklist
	if err := db.Find(&entries).Error; err != nil {
		return nil, err
	}

	for i := range entries {
		e := &entries[i]
		if cleanEmail != "" && strings.ToLower(strings.TrimSpace(e.Email)) == cleanEmail {
			return e, nil
		}
		if cleanPhone != "" && strings.TrimSpace(e.Phone) != "" {
			if strings.EqualFold(strings.TrimSpace(e.Phone), cleanPhone) {
				return e, nil
			}
			eDigits := NormalizePhone(e.Phone)
			if digitsPhone != "" && eDigits != "" && (digitsPhone == eDigits || (len(digitsPhone) >= 10 && len(eDigits) >= 10 && digitsPhone[len(digitsPhone)-10:] == eDigits[len(eDigits)-10:])) {
				return e, nil
			}
		}
	}
	return nil, nil
}
