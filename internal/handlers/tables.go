package handlers

import (
	"net/http"
	"strconv"

	"room9/internal/models"

	"github.com/gin-gonic/gin"
)

func (h *Handler) APITableList(c *gin.Context) {
	rows, err := h.db.Query(`SELECT id, name, hourly_rate, price1, price2, price3, status FROM pool_tables WHERE archived=0 ORDER BY name`)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	tables := []models.PoolTable{}
	for rows.Next() {
		var t models.PoolTable
		rows.Scan(&t.ID, &t.Name, &t.HourlyRate, &t.Price1, &t.Price2, &t.Price3, &t.Status)
		tables = append(tables, t)
	}
	c.JSON(http.StatusOK, gin.H{"tables": tables})
}

func (h *Handler) APITableCreate(c *gin.Context) {
	var body struct {
		Name   string  `json:"name" binding:"required"`
		Price1 float64 `json:"price1" binding:"required"`
		Price2 float64 `json:"price2"`
		Price3 float64 `json:"price3"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Name and at least the first price are required"})
		return
	}

	// hourly_rate mirrors the first tier for backward compatibility.
	res, err := h.db.Exec(
		`INSERT INTO pool_tables (name, hourly_rate, price1, price2, price3) VALUES (?, ?, ?, ?, ?)`,
		body.Name, body.Price1, body.Price1, body.Price2, body.Price3,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create table"})
		return
	}
	id, _ := res.LastInsertId()
	t := models.PoolTable{
		ID: int(id), Name: body.Name, HourlyRate: body.Price1,
		Price1: body.Price1, Price2: body.Price2, Price3: body.Price3, Status: "available",
	}
	c.JSON(http.StatusCreated, t)
}

func (h *Handler) APITableUpdate(c *gin.Context) {
	id := c.Param("id")
	var body struct {
		Name   string  `json:"name" binding:"required"`
		Price1 float64 `json:"price1" binding:"required"`
		Price2 float64 `json:"price2"`
		Price3 float64 `json:"price3"`
		Status string  `json:"status"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Name and at least the first price are required"})
		return
	}

	if body.Status == "" {
		body.Status = "available"
	}
	// hourly_rate mirrors the first tier for backward compatibility.
	res, err := h.db.Exec(
		`UPDATE pool_tables SET name=?, hourly_rate=?, price1=?, price2=?, price3=?, status=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`,
		body.Name, body.Price1, body.Price1, body.Price2, body.Price3, body.Status, id,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update"})
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Table not found"})
		return
	}

	idInt, _ := strconv.Atoi(id)
	t := models.PoolTable{
		ID: idInt, Name: body.Name, HourlyRate: body.Price1,
		Price1: body.Price1, Price2: body.Price2, Price3: body.Price3, Status: body.Status,
	}
	c.JSON(http.StatusOK, t)
}

// APITableBulkPrice sets one or more price tiers across every active table at once.
// Tiers left null are untouched, so you can bump just one tier venue-wide.
func (h *Handler) APITableBulkPrice(c *gin.Context) {
	var body struct {
		Price1 *float64 `json:"price1"`
		Price2 *float64 `json:"price2"`
		Price3 *float64 `json:"price3"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	if body.Price1 == nil && body.Price2 == nil && body.Price3 == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Provide at least one price to update"})
		return
	}
	// hourly_rate mirrors tier 1 for backward compatibility.
	if body.Price1 != nil {
		h.db.Exec(`UPDATE pool_tables SET price1=?, hourly_rate=?, updated_at=CURRENT_TIMESTAMP WHERE archived=0`, *body.Price1, *body.Price1)
	}
	if body.Price2 != nil {
		h.db.Exec(`UPDATE pool_tables SET price2=?, updated_at=CURRENT_TIMESTAMP WHERE archived=0`, *body.Price2)
	}
	if body.Price3 != nil {
		h.db.Exec(`UPDATE pool_tables SET price3=?, updated_at=CURRENT_TIMESTAMP WHERE archived=0`, *body.Price3)
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) APITableDelete(c *gin.Context) {
	id := c.Param("id")

	var activeCount int
	h.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE table_id=? AND status='active'`, id).Scan(&activeCount)
	if activeCount > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Cannot delete an occupied table"})
		return
	}

	// A table with any booking history can't be hard-deleted — the foreign key from
	// sessions would block it, and deleting it would erase that revenue history. So
	// archive it (hide everywhere) instead, keeping past sessions intact for reports.
	var historyCount int
	h.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE table_id=?`, id).Scan(&historyCount)
	if historyCount > 0 {
		res, err := h.db.Exec(`UPDATE pool_tables SET archived=1, updated_at=CURRENT_TIMESTAMP WHERE id=?`, id)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to archive table: " + err.Error()})
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "Table not found"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true, "archived": true})
		return
	}

	// No history — safe to remove permanently.
	res, err := h.db.Exec(`DELETE FROM pool_tables WHERE id=?`, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete table: " + err.Error()})
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Table not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "archived": false})
}
