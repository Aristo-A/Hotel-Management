-- Phase 2 PostgreSQL Upgrade Migration Script
-- Mirrors BACKEND_INTEGRATION.md Section 4 for existing PostgreSQL deployments

-- 1. Add Meal Plan rates to room_categories
ALTER TABLE room_categories
    ADD COLUMN IF NOT EXISTS ep_rate NUMERIC(12,2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS cp_rate NUMERIC(12,2) NOT NULL DEFAULT 500,
    ADD COLUMN IF NOT EXISTS map_rate NUMERIC(12,2) NOT NULL DEFAULT 1100,
    ADD COLUMN IF NOT EXISTS ap_rate NUMERIC(12,2) NOT NULL DEFAULT 1600;

-- 2. Add Adults/Kids, Meal Plan, Channel, KYC, Preferences, Credit Limit & Staff Audit to reservations
ALTER TABLE reservations
    ADD COLUMN IF NOT EXISTS adults INT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS children INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS meal_plan VARCHAR(10) NOT NULL DEFAULT 'EP',
    ADD COLUMN IF NOT EXISTS booking_source VARCHAR(30) NOT NULL DEFAULT 'online',
    ADD COLUMN IF NOT EXISTS travel_agency_name VARCHAR(150),
    ADD COLUMN IF NOT EXISTS nationality VARCHAR(100) DEFAULT 'Indian',
    ADD COLUMN IF NOT EXISTS is_foreign_guest BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS id_type VARCHAR(30) DEFAULT 'Aadhaar',
    ADD COLUMN IF NOT EXISTS id_number VARCHAR(100),
    ADD COLUMN IF NOT EXISTS bags_count INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS food_preference VARCHAR(50) DEFAULT 'No Preference',
    ADD COLUMN IF NOT EXISTS extra_services JSONB DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS payment_mode VARCHAR(30),
    ADD COLUMN IF NOT EXISTS advance_percent NUMERIC(5,2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS credit_limit NUMERIC(12,2) NOT NULL DEFAULT 25000,
    ADD COLUMN IF NOT EXISTS registered_by VARCHAR(150);

-- 3. Add Front Desk dispatch timestamp and room_id to facility_charges
ALTER TABLE facility_charges
    ADD COLUMN IF NOT EXISTS room_id UUID REFERENCES rooms(id),
    ADD COLUMN IF NOT EXISTS sent_to_front_desk_at TIMESTAMPTZ;

-- Ensure facility category constraint includes bar, swimming, gym
ALTER TABLE facility_charges DROP CONSTRAINT IF EXISTS facility_charges_category_check;
ALTER TABLE facility_charges ADD CONSTRAINT facility_charges_category_check
    CHECK (category IN ('bar','swimming','swimming_pool','restaurant','room_service','minibar','laundry','spa','gym','transport','other'));

-- 4. Ensure payments.method supports cheque, upi, online, bank_transfer, credit_card, cash
ALTER TABLE payments DROP CONSTRAINT IF EXISTS payments_method_check;
ALTER TABLE payments ADD CONSTRAINT payments_method_check
    CHECK (method IN ('cash','credit_card','debit_card','upi','online','online_banking','net_banking','bank_transfer','cheque'));

-- 5. Cross-property Guest Blacklist table
CREATE TABLE IF NOT EXISTS guest_blacklist (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name VARCHAR(150) NOT NULL,
    email VARCHAR(150),
    phone VARCHAR(50),
    reason TEXT NOT NULL,
    hotel_location VARCHAR(150) DEFAULT 'All Group Properties',
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_guest_blacklist_email ON guest_blacklist(LOWER(email));
CREATE INDEX IF NOT EXISTS idx_guest_blacklist_phone ON guest_blacklist(phone);
