package handlers

import (
	"fmt"

	"github.com/gin-gonic/gin"

	"room9/internal/middleware"
)

// Modal (cost price) of menu items, used for pendapatan bersih on Reports.
//
// A simple item has its own cost. A combo's cost is the sum of its ingredients'
// costs. When an order is placed, the item's cost is snapshotted onto the order
// (orders.unit_cost / walkin_order_items.unit_cost) so later cost edits don't
// rewrite history. Orders placed before a cost was set keep unit_cost NULL and
// fall back to the item's current cost at report time.

// itemCost returns the current cost of a menu item and whether it is fully known
// (a simple item with cost > 0, or a combo whose every ingredient has cost > 0).
func itemCost(q execQuerier, itemID int) (float64, bool) {
	comps := componentsOf(q, itemID)
	if len(comps) == 0 {
		var cost float64
		q.QueryRow(`SELECT cost FROM menu_items WHERE id=?`, itemID).Scan(&cost)
		return cost, cost > 0
	}
	var total float64
	known := true
	for _, cmp := range comps {
		var cost float64
		q.QueryRow(`SELECT cost FROM menu_items WHERE id=?`, cmp.ComponentID).Scan(&cost)
		if cost <= 0 {
			known = false
		}
		total += cost * float64(cmp.Quantity)
	}
	return total, known
}

// costSnapshot is the value stored on a new order line: the cost if known,
// otherwise NULL so the report keeps using the item's current cost until one is set.
func costSnapshot(q execQuerier, itemID int) any {
	if cost, ok := itemCost(q, itemID); ok {
		return cost
	}
	return nil
}

// unitCostSQL is a SQL expression for one order line's unit cost: the snapshot if
// present, else the item's current cost (sum of ingredients for a combo).
func unitCostSQL(alias string) string {
	return fmt.Sprintf(`COALESCE(%[1]s.unit_cost,
		(SELECT SUM(mc.quantity * ci.cost) FROM menu_item_components mc
		 JOIN menu_items ci ON ci.id = mc.component_id WHERE mc.parent_id = %[1]s.menu_item_id),
		(SELECT cost FROM menu_items WHERE id = %[1]s.menu_item_id), 0)`, alias)
}

func isAdmin(c *gin.Context) bool {
	u := middleware.CurrentUser(c)
	return u != nil && u.Role == "admin"
}
