package handlers

import (
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"room9/internal/middleware"
)

// Waiting list shown on the dashboard. An entry is "waiting" until it is seated
// (a booking is started from it, see APIBookingStart's waitlist_id) or removed.
// People added by name only are saved to Customers when they are seated.

type waitlistEntry struct {
	ID            int       `json:"id"`
	Name          string    `json:"name"`
	Phone         string    `json:"phone"`
	CustomerID    *int      `json:"customer_id"`
	PartySize     int       `json:"party_size"`
	PrefTableID   *int      `json:"pref_table_id"`
	PrefTableName string    `json:"pref_table_name"`
	PrefTier      *int      `json:"pref_tier"`
	Note          string    `json:"note"`
	CreatedAt     time.Time `json:"created_at"`
}

func (h *Handler) APIWaitlistList(c *gin.Context) {
	rows, err := h.db.Query(`
		SELECT w.id, w.name, w.phone, w.customer_id, w.party_size, w.pref_table_id,
		       COALESCE(t.name, ''), w.pref_tier, w.note, w.created_at
		FROM waitlist w
		LEFT JOIN pool_tables t ON t.id = w.pref_table_id
		WHERE w.status = 'waiting'
		ORDER BY w.created_at, w.id
	`)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	entries := []waitlistEntry{}
	for rows.Next() {
		var e waitlistEntry
		var custID, tableID, tier sql.NullInt64
		rows.Scan(&e.ID, &e.Name, &e.Phone, &custID, &e.PartySize, &tableID, &e.PrefTableName, &tier, &e.Note, &e.CreatedAt)
		e.CustomerID = nullIntPtr(custID)
		e.PrefTableID = nullIntPtr(tableID)
		e.PrefTier = nullIntPtr(tier)
		entries = append(entries, e)
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries})
}

func (h *Handler) APIWaitlistAdd(c *gin.Context) {
	var body struct {
		Name        string `json:"name"`
		Phone       string `json:"phone"`
		CustomerID  int    `json:"customer_id"`
		PartySize   int    `json:"party_size"`
		PrefTableID int    `json:"pref_table_id"`
		PrefTier    int    `json:"pref_tier"`
		Note        string `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}

	// Picking an existing customer fills in their name and phone.
	if body.CustomerID > 0 {
		if err := h.db.QueryRow(`SELECT name, phone FROM customers WHERE id = ?`, body.CustomerID).
			Scan(&body.Name, &body.Phone); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Customer tidak ditemukan"})
			return
		}
	}
	body.Name = strings.TrimSpace(body.Name)
	body.Phone = strings.TrimSpace(body.Phone)
	body.Note = strings.TrimSpace(body.Note)
	// Phone is needed for WhatsApp and to save them as a customer when seated.
	if body.Name == "" || body.Phone == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Nama dan nomor HP wajib diisi"})
		return
	}
	if body.PartySize < 0 {
		body.PartySize = 0
	}
	if body.PrefTier < 1 || body.PrefTier > 3 {
		body.PrefTier = 0
	}

	u := middleware.CurrentUser(c)
	res, err := h.db.Exec(`
		INSERT INTO waitlist (name, phone, customer_id, party_size, pref_table_id, pref_tier, note, created_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		body.Name, body.Phone, nullIfZero(body.CustomerID), body.PartySize,
		nullIfZero(body.PrefTableID), nullIfZero(body.PrefTier), body.Note, u.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menambah antrian"})
		return
	}
	id, _ := res.LastInsertId()
	c.JSON(http.StatusCreated, gin.H{"id": id})
}

func (h *Handler) APIWaitlistRemove(c *gin.Context) {
	res, err := h.db.Exec(`UPDATE waitlist SET status = 'removed', done_at = CURRENT_TIMESTAMP
		WHERE id = ? AND status = 'waiting'`, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "DB error"})
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Antrian tidak ditemukan"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// customerForWaitlist returns the customer to book for a waiting entry: the one it
// was added with, else an existing customer with the same phone, else a new
// customer created from the entry's name and phone.
func customerForWaitlist(tx *sql.Tx, waitlistID int) (int64, error) {
	var name, phone string
	var custID sql.NullInt64
	if err := tx.QueryRow(`SELECT name, phone, customer_id FROM waitlist WHERE id = ? AND status = 'waiting'`, waitlistID).
		Scan(&name, &phone, &custID); err != nil {
		return 0, err
	}
	if custID.Valid {
		return custID.Int64, nil
	}
	var existing int64
	if err := tx.QueryRow(`SELECT id FROM customers WHERE phone = ? ORDER BY id LIMIT 1`, phone).Scan(&existing); err == nil {
		return existing, nil
	}
	res, err := tx.Exec(`INSERT INTO customers (name, phone) VALUES (?, ?)`, name, phone)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func nullIntPtr(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int64)
	return &i
}

func nullIfZero(v int) any {
	if v == 0 {
		return nil
	}
	return v
}
