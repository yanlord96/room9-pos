package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// defaultPriceLabels are used when the settings table has no override yet.
var defaultPriceLabels = [3]string{"Reguler", "Happy Hour", "Member"}

// priceLabels returns the three global price-tier labels, falling back to defaults.
func (h *Handler) priceLabels() [3]string {
	labels := defaultPriceLabels
	rows, err := h.db.Query(`SELECT key, value FROM settings WHERE key IN ('price1_label','price2_label','price3_label')`)
	if err != nil {
		return labels
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		rows.Scan(&k, &v)
		switch k {
		case "price1_label":
			labels[0] = v
		case "price2_label":
			labels[1] = v
		case "price3_label":
			labels[2] = v
		}
	}
	return labels
}

func (h *Handler) APISettingsGet(c *gin.Context) {
	labels := h.priceLabels()
	c.JSON(http.StatusOK, gin.H{"price_labels": labels})
}

func (h *Handler) APISettingsUpdate(c *gin.Context) {
	var body struct {
		PriceLabels []string `json:"price_labels"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.PriceLabels) != 3 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "price_labels must have exactly 3 entries"})
		return
	}
	keys := [3]string{"price1_label", "price2_label", "price3_label"}
	for i, key := range keys {
		label := strings.TrimSpace(body.PriceLabels[i])
		if label == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Price labels cannot be empty"})
			return
		}
		h.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, label)
	}
	c.JSON(http.StatusOK, gin.H{"price_labels": h.priceLabels()})
}
