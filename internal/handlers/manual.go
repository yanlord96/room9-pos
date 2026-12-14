package handlers

import (
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"room9/internal/middleware"
)

// APIManualSession lets an admin enter a table transaction after the fact (e.g. from
// the paper notebook kept during an outage). It can be:
//   - finished: started_at + ended_at, table charge (auto from time × rate unless
//     overridden), F&B items and payment method; recorded as a completed session.
//   - ongoing: started_at in the past, no end; becomes the table's active session,
//     so staff carry on with it normally (add food, end and pay).
//
// Entered sessions are marked source='manual'. Items are saved as orders (marked as
// already sent to the kitchen) with the menu price and modal, and stock is deducted.
func (h *Handler) APIManualSession(c *gin.Context) {
	var body struct {
		TableID         int      `json:"table_id"`
		CustomerID      int      `json:"customer_id"`
		CustomerName    string   `json:"customer_name"`
		CustomerPhone   string   `json:"customer_phone"`
		PriceTier       int      `json:"price_tier"`
		BillingType     string   `json:"billing_type"`
		DurationMinutes int      `json:"duration_minutes"`
		StartedAt       string   `json:"started_at"`   // RFC3339
		Status          string   `json:"status"`       // "completed" or "active"
		EndedAt         string   `json:"ended_at"`     // RFC3339, completed only
		TableCharge     *float64 `json:"table_charge"` // completed only; nil = calculate
		PaymentMethod   string   `json:"payment_method"`
		Items           []struct {
			MenuItemID int `json:"menu_item_id"`
			Quantity   int `json:"quantity"`
		} `json:"items"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Data tidak valid"})
		return
	}
	bad := func(msg string) { c.JSON(http.StatusBadRequest, gin.H{"error": msg}) }

	if body.Status != "completed" && body.Status != "active" {
		bad("Status harus selesai atau berjalan")
		return
	}
	if body.BillingType == "" {
		body.BillingType = "open"
	}
	if body.BillingType != "open" && body.BillingType != "fixed" {
		bad("Billing type tidak valid")
		return
	}
	if body.BillingType == "fixed" && body.DurationMinutes <= 0 {
		bad("Durasi wajib diisi untuk fixed")
		return
	}
	if body.PriceTier < 1 || body.PriceTier > 3 {
		body.PriceTier = 1
	}

	now := time.Now().UTC()
	started, err := time.Parse(time.RFC3339, body.StartedAt)
	if err != nil {
		bad("Jam mulai tidak valid")
		return
	}
	started = started.UTC()
	if started.After(now.Add(time.Minute)) {
		bad("Jam mulai tidak boleh di masa depan")
		return
	}
	var ended time.Time
	if body.Status == "completed" {
		if ended, err = time.Parse(time.RFC3339, body.EndedAt); err != nil {
			bad("Jam selesai tidak valid")
			return
		}
		ended = ended.UTC()
		if !ended.After(started) {
			bad("Jam selesai harus setelah jam mulai")
			return
		}
		if ended.After(now.Add(time.Minute)) {
			bad("Jam selesai tidak boleh di masa depan")
			return
		}
		if !validPaymentMethods[body.PaymentMethod] {
			bad("Pilih metode pembayaran")
			return
		}
	}

	// Table and its chosen price tier.
	var tableName, tableStatus string
	var prices [3]float64
	if err := h.db.QueryRow(`SELECT name, status, price1, price2, price3 FROM pool_tables WHERE id = ?`, body.TableID).
		Scan(&tableName, &tableStatus, &prices[0], &prices[1], &prices[2]); err != nil {
		bad("Meja tidak ditemukan")
		return
	}
	rate := prices[body.PriceTier-1]
	if rate <= 0 {
		rate = prices[0]
	}
	rateLabel := h.priceLabels()[body.PriceTier-1]

	// The same table can't have two sessions at the same time. This also stops the
	// same notebook line being entered twice.
	endForOverlap := ended
	if body.Status == "active" {
		if tableStatus != "available" {
			bad(fmt.Sprintf("%s sedang dipakai — selesaikan sesi itu dulu", tableName))
			return
		}
		endForOverlap = now
	}
	var clash int
	h.db.QueryRow(`
		SELECT COUNT(*) FROM sessions
		WHERE table_id = ?
		  AND started_at < ?
		  AND COALESCE(ended_at, ?) > ?`,
		body.TableID, endForOverlap.Format(sqlTime), now.Format(sqlTime), started.Format(sqlTime)).Scan(&clash)
	if clash > 0 {
		bad(fmt.Sprintf("%s sudah ada sesi di jam itu — cek apakah transaksi ini sudah diinput", tableName))
		return
	}

	// Items: menu price and modal, looked up before the transaction (single DB connection).
	type line struct {
		id, qty int
		price   float64
		cost    any
	}
	var lines []line
	var fnb float64
	for _, it := range body.Items {
		if it.Quantity <= 0 {
			continue
		}
		var price float64
		if err := h.db.QueryRow(`SELECT price FROM menu_items WHERE id = ?`, it.MenuItemID).Scan(&price); err != nil {
			bad(fmt.Sprintf("Menu %d tidak ditemukan", it.MenuItemID))
			return
		}
		lines = append(lines, line{it.MenuItemID, it.Quantity, price, costSnapshot(h.db, it.MenuItemID)})
		fnb += price * float64(it.Quantity)
	}

	// Table charge for a finished session: what the app would have charged, unless
	// the admin typed the amount actually paid.
	var tableCharge float64
	if body.Status == "completed" {
		if body.TableCharge != nil {
			if *body.TableCharge < 0 {
				bad("Biaya meja tidak boleh negatif")
				return
			}
			tableCharge = *body.TableCharge
		} else {
			minutes := ended.Sub(started).Minutes()
			if body.BillingType == "fixed" {
				minutes = float64(body.DurationMinutes)
			}
			tableCharge = math.Ceil((minutes/60.0)*rate/1000) * 1000
		}
	}

	u := middleware.CurrentUser(c)
	tx, err := h.db.Begin()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}

	// Customer: chosen one, else reuse by phone, else create from the typed name.
	customerID := int64(body.CustomerID)
	if customerID <= 0 {
		name := strings.TrimSpace(body.CustomerName)
		phone := strings.TrimSpace(body.CustomerPhone)
		if name == "" {
			tx.Rollback()
			bad("Isi nama customer")
			return
		}
		if phone == "" || tx.QueryRow(`SELECT id FROM customers WHERE phone = ? ORDER BY id LIMIT 1`, phone).Scan(&customerID) != nil {
			res, err := tx.Exec(`INSERT INTO customers (name, phone) VALUES (?, ?)`, name, phone)
			if err != nil {
				tx.Rollback()
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menyimpan customer"})
				return
			}
			customerID, _ = res.LastInsertId()
		}
	}

	var res sql.Result
	if body.Status == "completed" {
		res, err = tx.Exec(`
			INSERT INTO sessions (table_id, customer_id, started_at, ended_at, status, created_by,
			                      billing_type, duration_minutes, rate, rate_label,
			                      table_charge, fnb_charge, total_amount, payment_method, source)
			VALUES (?, ?, ?, ?, 'completed', ?, ?, ?, ?, ?, ?, ?, ?, ?, 'manual')`,
			body.TableID, customerID, started.Format(sqlTime), ended.Format(sqlTime), u.ID,
			body.BillingType, body.DurationMinutes, rate, rateLabel,
			tableCharge, fnb, tableCharge+fnb, body.PaymentMethod)
	} else {
		res, err = tx.Exec(`
			INSERT INTO sessions (table_id, customer_id, started_at, status, created_by,
			                      billing_type, duration_minutes, rate, rate_label, source)
			VALUES (?, ?, ?, 'active', ?, ?, ?, ?, ?, 'manual')`,
			body.TableID, customerID, started.Format(sqlTime), u.ID,
			body.BillingType, body.DurationMinutes, rate, rateLabel)
	}
	if err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menyimpan transaksi"})
		return
	}
	sessionID, _ := res.LastInsertId()

	for _, l := range lines {
		tx.Exec(`INSERT INTO orders (session_id, menu_item_id, quantity, unit_price, note, kitchen_sent, unit_cost, created_at)
			VALUES (?, ?, ?, ?, '', 1, ?, ?)`, sessionID, l.id, l.qty, l.price, l.cost, started.Format(sqlTime))
		deductStockClamped(tx, l.id, l.qty)
	}
	if body.Status == "active" {
		tx.Exec(`UPDATE pool_tables SET status='occupied', updated_at=CURRENT_TIMESTAMP WHERE id=?`, body.TableID)
	}
	if err := tx.Commit(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menyimpan transaksi"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"session_id":   sessionID,
		"table_charge": tableCharge,
		"fnb_charge":   fnb,
	})
}

const sqlTime = "2006-01-02 15:04:05"

// deductStockClamped is deductStock for sales that already happened: it never
// blocks and never takes tracked stock below zero.
func deductStockClamped(q execQuerier, itemID, qty int) {
	comps := componentsOf(q, itemID)
	if len(comps) == 0 {
		q.Exec(`UPDATE menu_items SET stock = MAX(stock - ?, 0), updated_at=CURRENT_TIMESTAMP WHERE id=? AND stock != -1`, qty, itemID)
		return
	}
	for _, cmp := range comps {
		q.Exec(`UPDATE menu_items SET stock = MAX(stock - ?, 0), updated_at=CURRENT_TIMESTAMP WHERE id=? AND stock != -1`, cmp.Quantity*qty, cmp.ComponentID)
	}
}
