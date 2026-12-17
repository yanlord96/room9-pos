package handlers

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

func (h *Handler) APIAnalytics(c *gin.Context) {
	yearStr := c.DefaultQuery("year", strconv.Itoa(businessNow().Year()))
	monthStr := c.DefaultQuery("month", strconv.Itoa(int(businessNow().Month())))
	year, _ := strconv.Atoi(yearStr)
	month, _ := strconv.Atoi(monthStr)
	yy := fmt.Sprintf("%04d", year)
	mm := fmt.Sprintf("%02d", month)

	// ── Table utilization ────────────────────────────────────────────────
	type TableUsage struct {
		TableName      string  `json:"table_name"`
		Sessions       int     `json:"sessions"`
		TotalHours     float64 `json:"total_hours"`
		AvgHoursPerUse float64 `json:"avg_hours_per_use"`
		ActiveDays     int     `json:"active_days"`
		AvgHoursPerDay float64 `json:"avg_hours_per_day"`
	}
	usageRows, _ := h.db.Query(`
		SELECT t.name,
		       COUNT(s.id),
		       COALESCE(SUM((julianday(s.ended_at) - julianday(s.started_at)) * 24), 0),
		       COUNT(DISTINCT strftime('%Y-%m-%d', s.ended_at, 'localtime', '-6 hours'))
		FROM pool_tables t
		LEFT JOIN sessions s ON s.table_id = t.id
			AND s.status = 'completed'
			AND s.ended_at IS NOT NULL
			AND strftime('%Y', s.ended_at, 'localtime', '-6 hours') = ?
			AND strftime('%m', s.ended_at, 'localtime', '-6 hours') = ?
		GROUP BY t.id, t.name
		ORDER BY 3 DESC
	`, yy, mm)
	tableUsage := []TableUsage{}
	for usageRows.Next() {
		var u TableUsage
		usageRows.Scan(&u.TableName, &u.Sessions, &u.TotalHours, &u.ActiveDays)
		if u.Sessions > 0 {
			u.AvgHoursPerUse = u.TotalHours / float64(u.Sessions)
		}
		if u.ActiveDays > 0 {
			u.AvgHoursPerDay = u.TotalHours / float64(u.ActiveDays)
		}
		tableUsage = append(tableUsage, u)
	}
	usageRows.Close()

	// ── Best-selling F&B products ────────────────────────────────────────
	type ProductSale struct {
		ItemName     string  `json:"item_name"`
		ItemCategory string  `json:"item_category"`
		Kind         string  `json:"kind"` // "fnb" or "retail"
		QtySold      int     `json:"qty_sold"`
		Revenue      float64 `json:"revenue"`
	}
	saleRows, _ := h.db.Query(`
		SELECT item_name, item_category, MAX(kind), SUM(qty), SUM(revenue)
		FROM (
			SELECT m.name AS item_name, m.category AS item_category, m.kind AS kind,
			       o.quantity AS qty, o.quantity * o.unit_price AS revenue
			FROM orders o JOIN menu_items m ON m.id = o.menu_item_id
			WHERE strftime('%Y', o.created_at, 'localtime', '-6 hours') = ?
			  AND strftime('%m', o.created_at, 'localtime', '-6 hours') = ?
			UNION ALL
			SELECT wi.item_name, wi.item_category, COALESCE(wm.kind, 'fnb'),
			       wi.quantity AS qty, wi.quantity * wi.unit_price AS revenue
			FROM walkin_order_items wi JOIN walkin_orders w ON w.id = wi.order_id
			LEFT JOIN menu_items wm ON wm.id = wi.menu_item_id
			WHERE strftime('%Y', w.created_at, 'localtime', '-6 hours') = ?
			  AND strftime('%m', w.created_at, 'localtime', '-6 hours') = ?
		)
		GROUP BY item_name
		ORDER BY SUM(qty) DESC
	`, yy, mm, yy, mm)
	productSales := []ProductSale{}
	for saleRows.Next() {
		var p ProductSale
		saleRows.Scan(&p.ItemName, &p.ItemCategory, &p.Kind, &p.QtySold, &p.Revenue)
		productSales = append(productSales, p)
	}
	saleRows.Close()

	// ── Customer spending (table sessions finished this month) ───────────
	// Walk-in orders have no customer, so only table sessions count here.
	type CustomerSpend struct {
		CustomerID int     `json:"customer_id"`
		Name       string  `json:"name"`
		Phone      string  `json:"phone"`
		Visits     int     `json:"visits"`
		Hours      float64 `json:"hours"`
		Table      float64 `json:"table"`
		Fnb        float64 `json:"fnb"` // food & drink only
		Retail     float64 `json:"retail"`
		Total      float64 `json:"total"`
		LastVisit  string  `json:"last_visit"`
	}
	custRows, _ := h.db.Query(withRetail(`
		SELECT s.customer_id, COALESCE(cu.name, '(pelanggan dihapus)'), COALESCE(cu.phone, ''),
		       COUNT(*),
		       COALESCE(SUM(CASE WHEN s.billing_type = 'fixed' AND s.duration_minutes > 0 THEN s.duration_minutes / 60.0
		                         ELSE (julianday(s.ended_at) - julianday(s.started_at)) * 24 END), 0),
		       COALESCE(SUM(s.table_charge), 0), COALESCE(SUM(s.fnb_charge), 0), COALESCE(SUM(s.total_amount), 0),
		       MAX(s.ended_at), COALESCE(SUM({RS}), 0)
		FROM sessions s LEFT JOIN customers cu ON cu.id = s.customer_id
		WHERE s.status = 'completed'
		  AND strftime('%Y', s.ended_at, 'localtime', '-6 hours') = ?
		  AND strftime('%m', s.ended_at, 'localtime', '-6 hours') = ?
		GROUP BY s.customer_id
		ORDER BY 8 DESC, 4 DESC
	`), yy, mm)
	customers := []CustomerSpend{}
	if custRows != nil {
		for custRows.Next() {
			var cs CustomerSpend
			custRows.Scan(&cs.CustomerID, &cs.Name, &cs.Phone, &cs.Visits, &cs.Hours, &cs.Table, &cs.Fnb, &cs.Total, &cs.LastVisit, &cs.Retail)
			cs.Fnb -= cs.Retail
			customers = append(customers, cs)
		}
		custRows.Close()
	}

	c.JSON(http.StatusOK, gin.H{
		"year":           year,
		"month":          month,
		"table_usage":    tableUsage,
		"product_sales":  productSales,
		"customer_spend": customers,
	})
}
