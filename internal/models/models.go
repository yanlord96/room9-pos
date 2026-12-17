package models

import "time"

type User struct {
	ID           int       `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	Name         string    `json:"name"`
	Role         string    `json:"role"`
	CreatedAt    time.Time `json:"created_at"`
}

type Customer struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Phone     string    `json:"phone"`
	CreatedAt time.Time `json:"created_at"`
}

type MenuItem struct {
	ID          int             `json:"id"`
	Name        string          `json:"name"`
	Category    string          `json:"category"`
	Kind        string          `json:"kind"` // "fnb" or "retail"
	Price       float64         `json:"price"`
	IsAvailable bool            `json:"is_available"`
	Stock       int             `json:"stock"` // -1 = unlimited, 0 = out of stock, >0 = available
	IsCombo     bool            `json:"is_combo"`
	Cost        *float64        `json:"cost,omitempty"` // modal; admins only (combo = sum of ingredients)
	Components  []MenuComponent `json:"components,omitempty"`
}

// MenuComponent is one ingredient of a combo menu item.
type MenuComponent struct {
	ComponentID int    `json:"component_id"`
	Name        string `json:"name"`
	Quantity    int    `json:"quantity"`
}

type PoolTable struct {
	ID         int     `json:"id"`
	Name       string  `json:"name"`
	HourlyRate float64 `json:"hourly_rate"`
	Price1     float64 `json:"price1"`
	Price2     float64 `json:"price2"`
	Price3     float64 `json:"price3"`
	Status     string  `json:"status"`
}

type Session struct {
	ID              int        `json:"id"`
	TableID         int        `json:"table_id"`
	CustomerID      int        `json:"customer_id"`
	StartedAt       time.Time  `json:"started_at"`
	EndedAt         *time.Time `json:"ended_at,omitempty"`
	TableCharge     float64    `json:"table_charge"`
	FnbCharge       float64    `json:"fnb_charge"`
	TotalAmount     float64    `json:"total_amount"`
	Status          string     `json:"status"`
	TableName       string     `json:"table_name"`
	CustomerName    string     `json:"customer_name"`
	CustomerPhone   string     `json:"customer_phone"`
	HourlyRate      float64    `json:"hourly_rate"`
	RateLabel       string     `json:"rate_label"`
	BillingType     string     `json:"billing_type"`
	DurationMinutes int        `json:"duration_minutes"`
	PaymentMethod   string     `json:"payment_method"`
}

type Order struct {
	ID           int       `json:"id"`
	SessionID    int       `json:"session_id"`
	MenuItemID   int       `json:"menu_item_id"`
	Quantity     int       `json:"quantity"`
	UnitPrice    float64   `json:"unit_price"`
	Note         string    `json:"note"`
	CreatedAt    time.Time `json:"created_at"`
	ItemName     string    `json:"item_name"`
	ItemCategory string    `json:"item_category"`
}

type FinancialSummary struct {
	Period      string  `json:"period"`
	TableCharge float64 `json:"table_charge"`
	FnbCharge   float64 `json:"fnb_charge"` // food & drink only
	Retail      float64 `json:"retail"`     // retail items (gloves, vapes, cues…)
	Total       float64 `json:"total"`
	Sessions    int     `json:"sessions"`
	Cost        float64 `json:"cost"` // modal F&B; only filled in the owner (full) view
	Net         float64 `json:"net"`  // total - cost; only filled in the owner (full) view
}

type WalkinOrder struct {
	ID            int       `json:"id"`
	PaymentMethod string    `json:"payment_method"`
	Total         float64   `json:"total"`
	Note          string    `json:"note"`
	CreatedBy     int       `json:"created_by"`
	CreatedAt     time.Time `json:"created_at"`
	CreatedName   string    `json:"created_name"`
}

type WalkinOrderItem struct {
	ID           int     `json:"id"`
	OrderID      int     `json:"order_id"`
	MenuItemID   int     `json:"menu_item_id"`
	ItemName     string  `json:"item_name"`
	ItemCategory string  `json:"item_category"`
	Quantity     int     `json:"quantity"`
	UnitPrice    float64 `json:"unit_price"`
}

type Expense struct {
	ID          int       `json:"id"`
	Amount      float64   `json:"amount"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
	ExpenseDate string    `json:"expense_date"`
	CreatedBy   int       `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
	CreatedName string    `json:"created_name"`
}

type AppSession struct {
	ID        string    `json:"id"`
	UserID    int       `json:"user_id"`
	ExpiresAt time.Time `json:"expires_at"`
}
