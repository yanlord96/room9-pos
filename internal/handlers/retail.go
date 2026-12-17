package handlers

import (
	"fmt"
	"strings"
)

// Retail: menu items with kind='retail' (gloves, vapes, cues, chalk, …) are sold the
// same way as F&B — on a table session or as a walk-in — but reported as their own
// income stream. sessions.fnb_charge and walkin_orders.total still hold everything
// ordered; the retail part is worked out from the order lines by the item's current
// kind, so marking an item as Retail also moves its past sales out of F&B.
// F&B = fnb_charge - retail. Retail never counts toward the F&B target or PB1.

// retailOfSessionSQL is the retail amount of the session row aliased `s`.
func retailOfSessionSQL(s string) string {
	return fmt.Sprintf(`(SELECT COALESCE(SUM(ro.quantity * ro.unit_price), 0) FROM orders ro
		JOIN menu_items rm ON rm.id = ro.menu_item_id WHERE ro.session_id = %s.id AND rm.kind = 'retail')`, s)
}

// retailOfWalkinSQL is the retail amount of the walk-in order row aliased `w`.
func retailOfWalkinSQL(w string) string {
	return fmt.Sprintf(`(SELECT COALESCE(SUM(rwi.quantity * rwi.unit_price), 0) FROM walkin_order_items rwi
		JOIN menu_items rm ON rm.id = rwi.menu_item_id WHERE rwi.order_id = %s.id AND rm.kind = 'retail')`, w)
}

// withRetail fills the {RS} / {RW} placeholders in a query (kept out of the query
// text so fmt verbs and SQL stay readable).
func withRetail(q string) string {
	return strings.NewReplacer("{RS}", retailOfSessionSQL("s"), "{RW}", retailOfWalkinSQL("w")).Replace(q)
}

var validKinds = map[string]bool{"fnb": true, "retail": true}
