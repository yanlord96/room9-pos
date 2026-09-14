package handlers

import (
	"database/sql"

	"room9/internal/models"
)

// execQuerier is satisfied by both *sql.DB and *sql.Tx, so combo helpers work
// inside or outside a transaction.
type execQuerier interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// comboComponent is the request shape for one ingredient when creating/updating a combo.
type comboComponent struct {
	ComponentID int `json:"component_id"`
	Quantity    int `json:"quantity"`
}

// saveComponents replaces a parent item's ingredient links with the given set.
// Invalid entries (missing id, self-reference) are skipped; quantity defaults to 1.
func saveComponents(q execQuerier, parentID int, comps []comboComponent) {
	q.Exec(`DELETE FROM menu_item_components WHERE parent_id=?`, parentID)
	for _, cmp := range comps {
		if cmp.ComponentID <= 0 || cmp.ComponentID == parentID {
			continue
		}
		qty := cmp.Quantity
		if qty <= 0 {
			qty = 1
		}
		q.Exec(`INSERT INTO menu_item_components (parent_id, component_id, quantity) VALUES (?, ?, ?)`,
			parentID, cmp.ComponentID, qty)
	}
}

// componentsOf returns the ingredients of a combo menu item (empty for a simple item).
func componentsOf(q execQuerier, parentID int) []models.MenuComponent {
	rows, err := q.Query(`SELECT component_id, quantity FROM menu_item_components WHERE parent_id=?`, parentID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []models.MenuComponent
	for rows.Next() {
		var mc models.MenuComponent
		rows.Scan(&mc.ComponentID, &mc.Quantity)
		out = append(out, mc)
	}
	return out
}

// stockCheck reports whether `qty` of itemID can be ordered. For a combo it checks
// every ingredient; for a simple item it checks the item's own stock.
func stockCheck(q execQuerier, itemID, qty int) (ok bool, msg string) {
	comps := componentsOf(q, itemID)
	if len(comps) == 0 {
		var stock int
		if err := q.QueryRow(`SELECT stock FROM menu_items WHERE id=?`, itemID).Scan(&stock); err != nil {
			return false, "Menu item not found"
		}
		if stock != -1 && stock < qty {
			return false, "Insufficient stock"
		}
		return true, ""
	}
	for _, cmp := range comps {
		var stock int
		var name string
		q.QueryRow(`SELECT stock, name FROM menu_items WHERE id=?`, cmp.ComponentID).Scan(&stock, &name)
		if stock != -1 && stock < cmp.Quantity*qty {
			return false, "Insufficient stock for " + name
		}
	}
	return true, ""
}

// deductStock reduces stock for ordering `qty` of itemID (combo-aware). Run inside a tx.
func deductStock(q execQuerier, itemID, qty int) {
	comps := componentsOf(q, itemID)
	if len(comps) == 0 {
		q.Exec(`UPDATE menu_items SET stock=stock-?, updated_at=CURRENT_TIMESTAMP WHERE id=? AND stock != -1`, qty, itemID)
		return
	}
	for _, cmp := range comps {
		q.Exec(`UPDATE menu_items SET stock=stock-?, updated_at=CURRENT_TIMESTAMP WHERE id=? AND stock != -1`, cmp.Quantity*qty, cmp.ComponentID)
	}
}

// restoreStock reverses a deduction for `qty` of itemID (combo-aware). Run inside a tx.
func restoreStock(q execQuerier, itemID, qty int) {
	comps := componentsOf(q, itemID)
	if len(comps) == 0 {
		q.Exec(`UPDATE menu_items SET stock=stock+?, updated_at=CURRENT_TIMESTAMP WHERE id=? AND stock != -1`, qty, itemID)
		return
	}
	for _, cmp := range comps {
		q.Exec(`UPDATE menu_items SET stock=stock+?, updated_at=CURRENT_TIMESTAMP WHERE id=? AND stock != -1`, cmp.Quantity*qty, cmp.ComponentID)
	}
}

// applyComboInfo fills IsCombo, Components, and a derived Stock (how many can be made
// from current ingredient stock) for any combo items in the slice.
func applyComboInfo(q execQuerier, items []models.MenuItem) {
	// parentID -> ingredients (with names)
	comps := map[int][]models.MenuComponent{}
	rows, err := q.Query(`SELECT c.parent_id, c.component_id, m.name, c.quantity
		FROM menu_item_components c JOIN menu_items m ON m.id = c.component_id
		ORDER BY c.id`)
	if err != nil {
		return
	}
	for rows.Next() {
		var pid int
		var mc models.MenuComponent
		rows.Scan(&pid, &mc.ComponentID, &mc.Name, &mc.Quantity)
		comps[pid] = append(comps[pid], mc)
	}
	rows.Close()
	if len(comps) == 0 {
		return
	}

	// id -> current stock
	stocks := map[int]int{}
	srows, err := q.Query(`SELECT id, stock FROM menu_items`)
	if err == nil {
		for srows.Next() {
			var id, s int
			srows.Scan(&id, &s)
			stocks[id] = s
		}
		srows.Close()
	}

	for i := range items {
		cs, ok := comps[items[i].ID]
		if !ok || len(cs) == 0 {
			continue
		}
		items[i].IsCombo = true
		items[i].Components = cs
		items[i].Stock = comboStock(cs, stocks)
	}
}

// comboStock is how many combos can be made from current ingredient stock.
// -1 means unlimited (every ingredient is unlimited).
func comboStock(components []models.MenuComponent, stocks map[int]int) int {
	makeable := -1
	for _, cmp := range components {
		s, ok := stocks[cmp.ComponentID]
		if !ok || s == -1 {
			continue // missing or unlimited ingredient doesn't constrain
		}
		q := cmp.Quantity
		if q <= 0 {
			q = 1
		}
		canMake := s / q
		if makeable == -1 || canMake < makeable {
			makeable = canMake
		}
	}
	return makeable
}
