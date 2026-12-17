package handlers

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"

	"room9/internal/middleware"
	"room9/internal/models"

	"github.com/gin-gonic/gin"
)

func calcTableCharge(started time.Time, hourlyRate float64, billingType string, durationMinutes int) float64 {
	var minutes float64
	if billingType == "fixed" {
		minutes = float64(durationMinutes)
	} else {
		minutes = time.Since(started).Minutes()
		if minutes < 0 {
			minutes = 0
		}
	}
	raw := (minutes / 60.0) * hourlyRate
	return math.Ceil(raw/1000) * 1000
}

func (h *Handler) APIBookingPage(c *gin.Context) {
	tableRows, _ := h.db.Query(`SELECT id, name, hourly_rate, price1, price2, price3, status FROM pool_tables WHERE archived=0 ORDER BY name`)
	defer tableRows.Close()
	tables := []models.PoolTable{}
	for tableRows.Next() {
		var t models.PoolTable
		tableRows.Scan(&t.ID, &t.Name, &t.HourlyRate, &t.Price1, &t.Price2, &t.Price3, &t.Status)
		tables = append(tables, t)
	}

	custRows, _ := h.db.Query(`SELECT id, name, phone FROM customers ORDER BY name`)
	defer custRows.Close()
	customers := []models.Customer{}
	for custRows.Next() {
		var cu models.Customer
		custRows.Scan(&cu.ID, &cu.Name, &cu.Phone)
		customers = append(customers, cu)
	}

	sessRows, _ := h.db.Query(`
		SELECT s.id, s.table_id, s.customer_id, s.started_at,
		       t.name, COALESCE(NULLIF(s.rate, 0), t.hourly_rate), cu.name, cu.phone,
		       s.billing_type, s.duration_minutes, s.rate_label
		FROM sessions s
		JOIN pool_tables t ON t.id = s.table_id
		JOIN customers cu ON cu.id = s.customer_id
		WHERE s.status = 'active'
		ORDER BY s.started_at DESC
	`)
	defer sessRows.Close()
	activeSessions := []models.Session{}
	for sessRows.Next() {
		var s models.Session
		s.Status = "active"
		sessRows.Scan(&s.ID, &s.TableID, &s.CustomerID, &s.StartedAt,
			&s.TableName, &s.HourlyRate, &s.CustomerName, &s.CustomerPhone,
			&s.BillingType, &s.DurationMinutes, &s.RateLabel)
		s.TableCharge = calcTableCharge(s.StartedAt, s.HourlyRate, s.BillingType, s.DurationMinutes)
		activeSessions = append(activeSessions, s)
	}

	c.JSON(http.StatusOK, gin.H{
		"tables":          tables,
		"customers":       customers,
		"active_sessions": activeSessions,
		"price_labels":    h.priceLabels(),
	})
}

func (h *Handler) APIBookingStart(c *gin.Context) {
	var body struct {
		TableID         int    `json:"table_id" binding:"required"`
		CustomerID      int    `json:"customer_id"`
		WaitlistID      int    `json:"waitlist_id"` // seating someone from the waiting list
		BillingType     string `json:"billing_type"`
		DurationMinutes int    `json:"duration_minutes"`
		PriceTier       int    `json:"price_tier"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || (body.CustomerID <= 0 && body.WaitlistID <= 0) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "table_id and customer_id are required"})
		return
	}
	if body.BillingType == "" {
		body.BillingType = "open"
	}
	if body.BillingType == "fixed" && body.DurationMinutes <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "duration_minutes required for fixed billing"})
		return
	}
	if body.PriceTier < 1 || body.PriceTier > 3 {
		body.PriceTier = 1
	}

	var status string
	var prices [3]float64
	h.db.QueryRow(`SELECT status, price1, price2, price3 FROM pool_tables WHERE id=?`, body.TableID).
		Scan(&status, &prices[0], &prices[1], &prices[2])
	if status != "available" {
		c.JSON(http.StatusConflict, gin.H{"error": "Table not available"})
		return
	}

	// Snapshot the chosen price + its label onto the session.
	rate := prices[body.PriceTier-1]
	if rate <= 0 {
		rate = prices[0] // fall back to the first tier if the chosen one is unset
	}
	rateLabel := h.priceLabels()[body.PriceTier-1]

	u := middleware.CurrentUser(c)
	tx, err := h.db.Begin()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}

	// Seating from the waiting list: book the entry's customer (creating one from its
	// name + phone if needed) unless a customer was chosen explicitly.
	customerID := int64(body.CustomerID)
	if body.WaitlistID > 0 && customerID <= 0 {
		id, err := customerForWaitlist(tx, body.WaitlistID)
		if err != nil {
			tx.Rollback()
			c.JSON(http.StatusBadRequest, gin.H{"error": "Antrian tidak ditemukan atau sudah duduk"})
			return
		}
		customerID = id
	}

	now := time.Now().UTC().Format("2006-01-02 15:04:05")
	res, err := tx.Exec(
		`INSERT INTO sessions (table_id, customer_id, started_at, status, created_by, billing_type, duration_minutes, rate, rate_label)
		 VALUES (?, ?, ?, 'active', ?, ?, ?, ?, ?)`,
		body.TableID, customerID, now, u.ID, body.BillingType, body.DurationMinutes, rate, rateLabel,
	)
	if err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}
	sessionID, _ := res.LastInsertId()
	tx.Exec(`UPDATE pool_tables SET status='occupied', updated_at=CURRENT_TIMESTAMP WHERE id=?`, body.TableID)
	if body.WaitlistID > 0 {
		tx.Exec(`UPDATE waitlist SET status='seated', session_id=?, customer_id=?, done_at=CURRENT_TIMESTAMP
			WHERE id=? AND status='waiting'`, sessionID, customerID, body.WaitlistID)
	}
	tx.Commit()

	c.JSON(http.StatusCreated, gin.H{"session_id": sessionID})
}

func (h *Handler) APIBookingDetail(c *gin.Context) {
	id := c.Param("id")

	var s models.Session
	err := h.db.QueryRow(`
		SELECT s.id, s.table_id, s.customer_id, s.started_at, s.status,
		       t.name, COALESCE(NULLIF(s.rate, 0), t.hourly_rate), cu.name, cu.phone,
		       s.billing_type, s.duration_minutes, s.rate_label
		FROM sessions s
		JOIN pool_tables t ON t.id = s.table_id
		JOIN customers cu ON cu.id = s.customer_id
		WHERE s.id = ?
	`, id).Scan(&s.ID, &s.TableID, &s.CustomerID, &s.StartedAt, &s.Status,
		&s.TableName, &s.HourlyRate, &s.CustomerName, &s.CustomerPhone,
		&s.BillingType, &s.DurationMinutes, &s.RateLabel)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Session not found"})
		return
	}

	if s.Status == "active" {
		s.TableCharge = calcTableCharge(s.StartedAt, s.HourlyRate, s.BillingType, s.DurationMinutes)
	}

	orderRows, _ := h.db.Query(`
		SELECT o.id, o.quantity, o.unit_price, o.note, o.created_at, m.name, m.category
		FROM orders o JOIN menu_items m ON m.id = o.menu_item_id
		WHERE o.session_id = ? ORDER BY o.created_at
	`, id)
	defer orderRows.Close()
	orders := []models.Order{}
	var fnbTotal float64
	for orderRows.Next() {
		var o models.Order
		o.SessionID = s.ID
		orderRows.Scan(&o.ID, &o.Quantity, &o.UnitPrice, &o.Note, &o.CreatedAt, &o.ItemName, &o.ItemCategory)
		fnbTotal += float64(o.Quantity) * o.UnitPrice
		orders = append(orders, o)
	}
	s.FnbCharge = fnbTotal

	menuRows, _ := h.db.Query(`SELECT id, name, category, kind, price, stock FROM menu_items WHERE is_available=1 ORDER BY category, name`)
	defer menuRows.Close()
	menuItems := []models.MenuItem{}
	for menuRows.Next() {
		var m models.MenuItem
		menuRows.Scan(&m.ID, &m.Name, &m.Category, &m.Kind, &m.Price, &m.Stock)
		menuItems = append(menuItems, m)
	}
	applyComboInfo(h.db, menuItems) // combos show makeable-from-ingredients stock

	c.JSON(http.StatusOK, gin.H{
		"session":    s,
		"orders":     orders,
		"menu_items": menuItems,
	})
}

func (h *Handler) APIBookingEnd(c *gin.Context) {
	id := c.Param("id")

	var body struct {
		PaymentMethod string `json:"payment_method"`
	}
	c.ShouldBindJSON(&body)
	if body.PaymentMethod == "" {
		body.PaymentMethod = "cash"
	}

	var s models.Session
	err := h.db.QueryRow(`
		SELECT s.id, s.table_id, s.started_at, COALESCE(NULLIF(s.rate, 0), t.hourly_rate), s.billing_type, s.duration_minutes
		FROM sessions s JOIN pool_tables t ON t.id = s.table_id
		WHERE s.id = ? AND s.status = 'active'
	`, id).Scan(&s.ID, &s.TableID, &s.StartedAt, &s.HourlyRate, &s.BillingType, &s.DurationMinutes)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Session not found or already completed"})
		return
	}

	tableCharge := calcTableCharge(s.StartedAt, s.HourlyRate, s.BillingType, s.DurationMinutes)
	var fnbCharge float64
	h.db.QueryRow(`SELECT COALESCE(SUM(quantity*unit_price),0) FROM orders WHERE session_id=?`, id).Scan(&fnbCharge)
	total := tableCharge + fnbCharge
	now := time.Now().UTC().Format("2006-01-02 15:04:05")

	tx, _ := h.db.Begin()
	tx.Exec(`UPDATE sessions SET status='completed', ended_at=?, table_charge=?, fnb_charge=?, total_amount=?, payment_method=? WHERE id=?`,
		now, tableCharge, fnbCharge, total, body.PaymentMethod, id)
	tx.Exec(`UPDATE pool_tables SET status='available', updated_at=CURRENT_TIMESTAMP WHERE id=?`, s.TableID)
	tx.Commit()

	c.JSON(http.StatusOK, gin.H{"session_id": s.ID})
}

func (h *Handler) APIPaymentList(c *gin.Context) {
	type Payment struct {
		ID            int        `json:"id"`
		StartedAt     time.Time  `json:"started_at"`
		EndedAt       *time.Time `json:"ended_at"`
		TableCharge   float64    `json:"table_charge"`
		FnbCharge     float64    `json:"fnb_charge"` // food & drink only
		Retail        float64    `json:"retail"`
		TotalAmount   float64    `json:"total_amount"`
		PaymentMethod string     `json:"payment_method"`
		BillingType   string     `json:"billing_type"`
		TableName     string     `json:"table_name"`
		CustomerName  string     `json:"customer_name"`
		CustomerPhone string     `json:"customer_phone"`
		Type          string     `json:"type"`   // "table" or "walkin"
		Source        string     `json:"source"` // "manual" = entered afterwards by an admin
	}

	year := c.Query("year")
	month := c.Query("month")

	var sessionFilter, walkinFilter string
	var sessionArgs, walkinArgs []interface{}

	if year != "" && month != "" {
		sessionFilter = `AND strftime('%Y', s.ended_at, 'localtime', '-6 hours') = ? AND strftime('%m', s.ended_at, 'localtime', '-6 hours') = ?`
		sessionArgs = []interface{}{year, month}
		walkinFilter = `AND strftime('%Y', w.created_at, 'localtime', '-6 hours') = ? AND strftime('%m', w.created_at, 'localtime', '-6 hours') = ?`
		walkinArgs = []interface{}{year, month}
	} else if year != "" {
		sessionFilter = `AND strftime('%Y', s.ended_at, 'localtime', '-6 hours') = ?`
		sessionArgs = []interface{}{year}
		walkinFilter = `AND strftime('%Y', w.created_at, 'localtime', '-6 hours') = ?`
		walkinArgs = []interface{}{year}
	}

	payments := []Payment{}

	rows, err := h.db.Query(withRetail(fmt.Sprintf(`
		SELECT s.id, s.started_at, s.ended_at, s.table_charge, s.fnb_charge, {RS},
		       s.total_amount, s.payment_method, s.billing_type,
		       COALESCE(t.name,'(meja dihapus)'), COALESCE(cu.name,'(pelanggan dihapus)'), COALESCE(cu.phone,''), s.source
		FROM sessions s
		LEFT JOIN pool_tables t ON t.id = s.table_id
		LEFT JOIN customers cu ON cu.id = s.customer_id
		WHERE s.status = 'completed' %s
		ORDER BY s.ended_at DESC LIMIT 500
	`, sessionFilter)), sessionArgs...)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()
	for rows.Next() {
		var p Payment
		p.Type = "table"
		rows.Scan(&p.ID, &p.StartedAt, &p.EndedAt, &p.TableCharge, &p.FnbCharge, &p.Retail,
			&p.TotalAmount, &p.PaymentMethod, &p.BillingType,
			&p.TableName, &p.CustomerName, &p.CustomerPhone, &p.Source)
		p.FnbCharge -= p.Retail
		payments = append(payments, p)
	}

	wrows, err := h.db.Query(withRetail(fmt.Sprintf(`
		SELECT w.id, w.created_at, w.total, w.payment_method, COALESCE(u.name,''), {RW}
		FROM walkin_orders w
		LEFT JOIN users u ON u.id = w.created_by
		WHERE 1=1 %s
		ORDER BY w.created_at DESC LIMIT 500
	`, walkinFilter)), walkinArgs...)
	if err == nil {
		defer wrows.Close()
		for wrows.Next() {
			var p Payment
			p.Type = "walkin"
			p.TableName = "Walk-in"
			p.BillingType = "walkin"
			wrows.Scan(&p.ID, &p.StartedAt, &p.TotalAmount, &p.PaymentMethod, &p.CustomerName, &p.Retail)
			p.FnbCharge = p.TotalAmount - p.Retail
			payments = append(payments, p)
		}
	}

	sort.Slice(payments, func(i, j int) bool {
		return payments[i].StartedAt.After(payments[j].StartedAt)
	})

	c.JSON(http.StatusOK, gin.H{"payments": payments})
}

func (h *Handler) APIBookingReceipt(c *gin.Context) {
	id := c.Param("id")

	var s models.Session
	var endedAt *time.Time
	err := h.db.QueryRow(`
		SELECT s.id, s.table_id, s.customer_id, s.started_at, s.ended_at,
		       s.table_charge, s.fnb_charge, s.total_amount, s.status,
		       t.name, COALESCE(NULLIF(s.rate, 0), t.hourly_rate), cu.name, cu.phone,
		       s.billing_type, s.duration_minutes, s.rate_label
		FROM sessions s
		JOIN pool_tables t ON t.id = s.table_id
		JOIN customers cu ON cu.id = s.customer_id
		WHERE s.id = ?
	`, id).Scan(&s.ID, &s.TableID, &s.CustomerID, &s.StartedAt, &endedAt,
		&s.TableCharge, &s.FnbCharge, &s.TotalAmount, &s.Status,
		&s.TableName, &s.HourlyRate, &s.CustomerName, &s.CustomerPhone,
		&s.BillingType, &s.DurationMinutes, &s.RateLabel)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Session not found"})
		return
	}
	s.EndedAt = endedAt

	orderRows, _ := h.db.Query(`
		SELECT o.id, o.quantity, o.unit_price, o.note, m.name, m.category
		FROM orders o JOIN menu_items m ON m.id = o.menu_item_id
		WHERE o.session_id = ? ORDER BY o.created_at
	`, id)
	defer orderRows.Close()
	orders := []models.Order{}
	for orderRows.Next() {
		var o models.Order
		orderRows.Scan(&o.ID, &o.Quantity, &o.UnitPrice, &o.Note, &o.ItemName, &o.ItemCategory)
		orders = append(orders, o)
	}

	duration := ""
	if endedAt != nil {
		d := endedAt.Sub(s.StartedAt)
		h := int(d.Hours())
		m := int(d.Minutes()) % 60
		duration = fmt.Sprintf("%dh %dm", h, m)
	}

	c.JSON(http.StatusOK, gin.H{
		"session":  s,
		"orders":   orders,
		"duration": duration,
	})
}

func (h *Handler) APIOrderCreate(c *gin.Context) {
	var body struct {
		SessionID  int    `json:"session_id" binding:"required"`
		MenuItemID int    `json:"menu_item_id" binding:"required"`
		Quantity   int    `json:"quantity" binding:"required"`
		Note       string `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Quantity <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order fields"})
		return
	}

	var price float64
	if err := h.db.QueryRow(`SELECT price FROM menu_items WHERE id=?`, body.MenuItemID).Scan(&price); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Menu item not found"})
		return
	}
	if ok, msg := stockCheck(h.db, body.MenuItemID, body.Quantity); !ok {
		c.JSON(http.StatusConflict, gin.H{"error": msg})
		return
	}

	// Merge into existing unsent order for same item + note, otherwise insert new
	var existingID, existingQty int
	merging := h.db.QueryRow(
		`SELECT id, quantity FROM orders WHERE session_id=? AND menu_item_id=? AND note=? AND kitchen_sent=0`,
		body.SessionID, body.MenuItemID, body.Note,
	).Scan(&existingID, &existingQty) == nil

	// Look up the modal before the transaction: the DB allows a single connection,
	// so querying h.db while tx holds it would block forever.
	unitCost := costSnapshot(h.db, body.MenuItemID)

	tx, _ := h.db.Begin()
	var orderID int64
	if merging {
		tx.Exec(`UPDATE orders SET quantity=? WHERE id=?`, existingQty+body.Quantity, existingID)
		orderID = int64(existingID)
	} else {
		res, err := tx.Exec(
			`INSERT INTO orders (session_id, menu_item_id, quantity, unit_price, note, unit_cost) VALUES (?, ?, ?, ?, ?, ?)`,
			body.SessionID, body.MenuItemID, body.Quantity, price, body.Note, unitCost,
		)
		if err != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to add order"})
			return
		}
		orderID, _ = res.LastInsertId()
	}
	deductStock(tx, body.MenuItemID, body.Quantity)
	tx.Commit()

	var o models.Order
	h.db.QueryRow(`
		SELECT o.id, o.session_id, o.menu_item_id, o.quantity, o.unit_price, o.note, o.created_at, m.name, m.category
		FROM orders o JOIN menu_items m ON m.id=o.menu_item_id WHERE o.id=?`, orderID).
		Scan(&o.ID, &o.SessionID, &o.MenuItemID, &o.Quantity, &o.UnitPrice, &o.Note, &o.CreatedAt, &o.ItemName, &o.ItemCategory)
	c.JSON(http.StatusCreated, o)
}

func (h *Handler) APIBookingTransfer(c *gin.Context) {
	id := c.Param("id")
	var body struct {
		TableID int `json:"table_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.TableID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "table_id required"})
		return
	}

	var oldTableID int
	var status string
	err := h.db.QueryRow(`SELECT table_id, status FROM sessions WHERE id = ?`, id).Scan(&oldTableID, &status)
	if err != nil || status != "active" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sesi tidak aktif"})
		return
	}
	if oldTableID == body.TableID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sesi sudah di meja ini"})
		return
	}

	var targetStatus string
	if err := h.db.QueryRow(`SELECT status FROM pool_tables WHERE id = ?`, body.TableID).Scan(&targetStatus); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Meja tujuan tidak ada"})
		return
	}
	if targetStatus != "available" {
		c.JSON(http.StatusConflict, gin.H{"error": "Meja tujuan sedang terpakai"})
		return
	}

	tx, err := h.db.Begin()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "DB error"})
		return
	}
	tx.Exec(`UPDATE pool_tables SET status='available', updated_at=CURRENT_TIMESTAMP WHERE id=?`, oldTableID)
	tx.Exec(`UPDATE sessions SET table_id=? WHERE id=?`, body.TableID, id)
	tx.Exec(`UPDATE pool_tables SET status='occupied', updated_at=CURRENT_TIMESTAMP WHERE id=?`, body.TableID)
	if err := tx.Commit(); err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "DB error"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) APIKitchenSend(c *gin.Context) {
	id := c.Param("id")

	tx, err := h.db.Begin()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "DB error"})
		return
	}

	rows, err := tx.Query(`
		SELECT o.id, o.quantity, o.unit_price, o.note, o.created_at, m.name, m.category
		FROM orders o JOIN menu_items m ON m.id = o.menu_item_id
		WHERE o.session_id = ? AND o.kitchen_sent = 0
		ORDER BY o.created_at
	`, id)
	if err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "DB error"})
		return
	}

	orders := []models.Order{}
	for rows.Next() {
		var o models.Order
		rows.Scan(&o.ID, &o.Quantity, &o.UnitPrice, &o.Note, &o.CreatedAt, &o.ItemName, &o.ItemCategory)
		orders = append(orders, o)
	}
	rows.Close()

	// Same predicate as the SELECT above; serialized in one tx so it marks exactly those rows
	tx.Exec(`UPDATE orders SET kitchen_sent = 1 WHERE session_id = ? AND kitchen_sent = 0`, id)

	if err := tx.Commit(); err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "DB error"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"orders": orders})
}

func (h *Handler) APIBookingExtend(c *gin.Context) {
	id := c.Param("id")
	var body struct {
		AddMinutes int `json:"add_minutes" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.AddMinutes <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "add_minutes must be positive"})
		return
	}

	var billingType string
	h.db.QueryRow(`SELECT billing_type FROM sessions WHERE id = ? AND status = 'active'`, id).Scan(&billingType)
	if billingType != "fixed" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Only fixed sessions can be extended"})
		return
	}

	_, err := h.db.Exec(`UPDATE sessions SET duration_minutes = duration_minutes + ? WHERE id = ?`, body.AddMinutes, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to extend session"})
		return
	}

	var newDuration int
	h.db.QueryRow(`SELECT duration_minutes FROM sessions WHERE id = ?`, id).Scan(&newDuration)
	c.JSON(http.StatusOK, gin.H{"ok": true, "duration_minutes": newDuration})
}

func (h *Handler) APIOrderDelete(c *gin.Context) {
	id := c.Param("id")
	var sessionID, menuItemID, quantity int
	h.db.QueryRow(`SELECT session_id, menu_item_id, quantity FROM orders WHERE id=?`, id).Scan(&sessionID, &menuItemID, &quantity)

	tx, _ := h.db.Begin()
	tx.Exec(`DELETE FROM orders WHERE id=?`, id)
	// restore stock (combo-aware — restores each ingredient for a combo)
	restoreStock(tx, menuItemID, quantity)
	tx.Commit()

	c.JSON(http.StatusOK, gin.H{"ok": true, "session_id": sessionID})
}

func (h *Handler) APICharts(c *gin.Context) {
	yearStr := c.DefaultQuery("year", strconv.Itoa(businessNow().Year()))
	monthStr := c.DefaultQuery("month", strconv.Itoa(int(businessNow().Month())))
	year, _ := strconv.Atoi(yearStr)
	month, _ := strconv.Atoi(monthStr)
	yy := fmt.Sprintf("%04d", year)
	mm := fmt.Sprintf("%02d", month)

	// Revenue per table for the given month
	type TableStat struct {
		TableName string  `json:"table_name"`
		Total     float64 `json:"total"`
		Sessions  int     `json:"sessions"`
	}
	tableRows, _ := h.db.Query(`
		SELECT t.name, COALESCE(SUM(s.total_amount), 0), COUNT(s.id)
		FROM pool_tables t
		LEFT JOIN sessions s ON s.table_id = t.id
			AND s.status = 'completed'
			AND strftime('%Y', s.ended_at) = ?
			AND strftime('%m', s.ended_at) = ?
		GROUP BY t.id, t.name
		ORDER BY t.name
	`, yy, mm)
	defer tableRows.Close()
	perTable := []TableStat{}
	for tableRows.Next() {
		var ts TableStat
		tableRows.Scan(&ts.TableName, &ts.Total, &ts.Sessions)
		perTable = append(perTable, ts)
	}

	// Sessions per hour of day
	type HourStat struct {
		Hour     int     `json:"hour"`
		Sessions int     `json:"sessions"`
		Total    float64 `json:"total"`
	}
	hourRows, _ := h.db.Query(`
		SELECT CAST(strftime('%H', started_at) AS INTEGER), COUNT(*), COALESCE(SUM(total_amount), 0)
		FROM sessions
		WHERE status = 'completed'
			AND strftime('%Y', ended_at) = ?
			AND strftime('%m', ended_at) = ?
		GROUP BY strftime('%H', started_at)
		ORDER BY 1
	`, yy, mm)
	defer hourRows.Close()
	perHour := []HourStat{}
	for hourRows.Next() {
		var hs HourStat
		hourRows.Scan(&hs.Hour, &hs.Sessions, &hs.Total)
		perHour = append(perHour, hs)
	}

	c.JSON(http.StatusOK, gin.H{
		"per_table": perTable,
		"per_hour":  perHour,
		"year":      year,
		"month":     month,
	})
}

func (h *Handler) APIReportData(c *gin.Context) {
	period := c.DefaultQuery("period", "monthly")
	yearStr := c.DefaultQuery("year", strconv.Itoa(businessNow().Year()))
	monthStr := c.DefaultQuery("month", strconv.Itoa(int(businessNow().Month())))
	year, _ := strconv.Atoi(yearStr)
	month, _ := strconv.Atoi(monthStr)

	full := c.Query("full") == "true"
	summaries, err := fetchSummaries(h.db, period, year, month, full)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var grandTable, grandFnb, grandRetail, grandTotal, grandCost, grandNet float64
	var grandSessions int
	for _, s := range summaries {
		grandTable += s.TableCharge
		grandFnb += s.FnbCharge
		grandRetail += s.Retail
		grandTotal += s.Total
		grandCost += s.Cost
		grandNet += s.Net
		grandSessions += s.Sessions
	}

	c.JSON(http.StatusOK, gin.H{
		"period":    period,
		"year":      year,
		"month":     month,
		"summaries": summaries,
		"grand": gin.H{
			"table_charge": grandTable,
			"fnb_charge":   grandFnb,
			"retail":       grandRetail,
			"total":        grandTotal,
			"sessions":     grandSessions,
			"cost":         grandCost,
			"net":          grandNet,
		},
	})
}
