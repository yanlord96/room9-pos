package handlers

import (
	"net/http"
	"strconv"

	"room9/internal/models"

	"github.com/gin-gonic/gin"
)

func (h *Handler) APIMenuList(c *gin.Context) {
	rows, err := h.db.Query(`SELECT id, name, category, kind, price, is_available, stock, cost FROM menu_items WHERE deleted = 0 ORDER BY category, name`)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	items := []models.MenuItem{}
	costs := []float64{}
	for rows.Next() {
		var item models.MenuItem
		var cost float64
		rows.Scan(&item.ID, &item.Name, &item.Category, &item.Kind, &item.Price, &item.IsAvailable, &item.Stock, &cost)
		items = append(items, item)
		costs = append(costs, cost)
	}
	rows.Close()
	applyComboInfo(h.db, items) // fill combo flag + derived stock for composite items
	if isAdmin(c) {
		for i := range items {
			cost := costs[i]
			if items[i].IsCombo {
				cost, _ = itemCost(h.db, items[i].ID)
			}
			items[i].Cost = &cost
		}
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) APIMenuCreate(c *gin.Context) {
	var body struct {
		Name       string           `json:"name" binding:"required"`
		Category   string           `json:"category" binding:"required"`
		Price      float64          `json:"price" binding:"required"`
		Stock      int              `json:"stock"`
		Cost       *float64         `json:"cost"`
		Kind       string           `json:"kind"` // "fnb" (default) or "retail" (added from the Retail page)
		Components []comboComponent `json:"components"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Name, category, and price are required"})
		return
	}
	if body.Stock == 0 {
		body.Stock = -1 // default unlimited
	}
	// A combo has no stock of its own — availability is derived from its ingredients.
	if len(body.Components) > 0 {
		body.Stock = -1
	}

	// Only admins set modal; a combo's modal comes from its ingredients.
	cost := 0.0
	if isAdmin(c) && body.Cost != nil && *body.Cost > 0 && len(body.Components) == 0 {
		cost = *body.Cost
	}

	tx, _ := h.db.Begin()
	kind := "fnb"
	if validKinds[body.Kind] {
		kind = body.Kind
	}
	res, err := tx.Exec(`INSERT INTO menu_items (name, category, kind, price, stock, cost) VALUES (?, ?, ?, ?, ?, ?)`,
		body.Name, body.Category, kind, body.Price, body.Stock, cost)
	if err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create item"})
		return
	}
	id, _ := res.LastInsertId()
	saveComponents(tx, int(id), body.Components)
	tx.Commit()

	items := []models.MenuItem{{ID: int(id), Name: body.Name, Category: body.Category, Kind: kind, Price: body.Price, IsAvailable: true, Stock: body.Stock}}
	applyComboInfo(h.db, items)
	c.JSON(http.StatusCreated, items[0])
}

func (h *Handler) APIMenuUpdate(c *gin.Context) {
	id := c.Param("id")
	var body struct {
		Name        string           `json:"name" binding:"required"`
		Category    string           `json:"category" binding:"required"`
		Price       float64          `json:"price" binding:"required"`
		IsAvailable bool             `json:"is_available"`
		Stock       int              `json:"stock"`
		Cost        *float64         `json:"cost"`
		Kind        string           `json:"kind"` // "fnb" or "retail"; admin only, empty = unchanged
		Components  []comboComponent `json:"components"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "All fields required"})
		return
	}

	avail := 0
	if body.IsAvailable {
		avail = 1
	}
	// A combo has no stock of its own — availability is derived from its ingredients.
	if len(body.Components) > 0 {
		body.Stock = -1
	}

	idInt, _ := strconv.Atoi(id)
	tx, _ := h.db.Begin()
	res, err := tx.Exec(
		`UPDATE menu_items SET name=?, category=?, price=?, is_available=?, stock=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`,
		body.Name, body.Category, body.Price, avail, body.Stock, id,
	)
	if err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update"})
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		tx.Rollback()
		c.JSON(http.StatusNotFound, gin.H{"error": "Item not found"})
		return
	}
	saveComponents(tx, idInt, body.Components) // replaces existing ingredient links
	// Only admins change modal; staff edits leave it as is. A combo has no own modal.
	if len(body.Components) > 0 {
		tx.Exec(`UPDATE menu_items SET cost=0 WHERE id=?`, id)
	} else if isAdmin(c) && body.Cost != nil && *body.Cost >= 0 {
		tx.Exec(`UPDATE menu_items SET cost=? WHERE id=?`, *body.Cost, id)
	}
	// Changing F&B ↔ Retail also moves this item's past sales between the two in reports.
	if isAdmin(c) && validKinds[body.Kind] {
		tx.Exec(`UPDATE menu_items SET kind=? WHERE id=?`, body.Kind, id)
	}
	tx.Commit()

	items := []models.MenuItem{{ID: idInt, Name: body.Name, Category: body.Category, Price: body.Price, IsAvailable: body.IsAvailable, Stock: body.Stock}}
	h.db.QueryRow(`SELECT kind FROM menu_items WHERE id=?`, idInt).Scan(&items[0].Kind)
	applyComboInfo(h.db, items)
	c.JSON(http.StatusOK, items[0])
}

func (h *Handler) APIMenuDelete(c *gin.Context) {
	id := c.Param("id")
	tx, err := h.db.Begin()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	// Drop this item's combo links (both as a parent and as an ingredient of others).
	if _, err := tx.Exec(`DELETE FROM menu_item_components WHERE parent_id=? OR component_id=?`, id, id); err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	// An item that was ever sold stays in the database for the old reports and
	// receipts; it's hidden from the menu and can't be ordered any more.
	var sold int
	tx.QueryRow(`SELECT (SELECT COUNT(*) FROM orders WHERE menu_item_id=?) + (SELECT COUNT(*) FROM walkin_order_items WHERE menu_item_id=?)`, id, id).Scan(&sold)
	q := `DELETE FROM menu_items WHERE id=?`
	if sold > 0 {
		q = `UPDATE menu_items SET deleted=1, is_available=0, updated_at=CURRENT_TIMESTAMP WHERE id=?`
	}
	if _, err := tx.Exec(q, id); err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if err := tx.Commit(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// APIMenuSetKind moves menu items between the Menu (F&B) and Retail sections.
// Their past sales move with them in the reports. Admin only.
func (h *Handler) APIMenuSetKind(c *gin.Context) {
	if !isAdmin(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Hanya admin yang bisa memindahkan barang"})
		return
	}
	var body struct {
		IDs  []int  `json:"ids"`
		Kind string `json:"kind"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || !validKinds[body.Kind] || len(body.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pilih barang dan bagian tujuan"})
		return
	}
	tx, err := h.db.Begin()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	moved := 0
	for _, id := range body.IDs {
		res, err := tx.Exec(`UPDATE menu_items SET kind=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`, body.Kind, id)
		if err != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		n, _ := res.RowsAffected()
		moved += int(n)
	}
	if err := tx.Commit(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"moved": moved})
}
