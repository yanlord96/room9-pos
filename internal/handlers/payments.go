package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

var validPaymentMethods = map[string]bool{"cash": true, "qris": true, "transfer": true}

// APIPaymentMethodUpdate corrects the payment method of an already-paid
// transaction (e.g. a busy shift left everything on the default "cash").
// :type is "table" (completed session) or "walkin".
func (h *Handler) APIPaymentMethodUpdate(c *gin.Context) {
	var body struct {
		PaymentMethod string `json:"payment_method"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || !validPaymentMethods[body.PaymentMethod] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "payment_method must be cash, qris or transfer"})
		return
	}

	id := c.Param("id")
	var query string
	switch c.Param("type") {
	case "table":
		query = `UPDATE sessions SET payment_method = ? WHERE id = ? AND status = 'completed'`
	case "walkin":
		query = `UPDATE walkin_orders SET payment_method = ? WHERE id = ?`
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "type must be table or walkin"})
		return
	}

	res, err := h.db.Exec(query, body.PaymentMethod, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "DB error"})
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Transaksi tidak ditemukan"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "payment_method": body.PaymentMethod})
}
