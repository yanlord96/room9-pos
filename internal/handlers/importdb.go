package handlers

import (
	"archive/zip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"room9/internal/db"
)

// Import merges another Room 9 database file (e.g. the Biznet server's, once it is
// reachable again) into this one, without losing anything entered here.
//
//   - Tables and menu items are matched by name, customers by phone (or name when
//     there is no phone), users by username. Matches keep this database's values
//     (prices, stock, modal); anything missing is added.
//   - Completed table sessions (with their orders), walk-in orders and expenses are
//     copied. Each copied row remembers its original id (import_ref), so importing
//     the same file again — or a newer snapshot of the same database — never
//     creates duplicates.
//   - Rows the file itself got from an import are skipped: when the two servers
//     swap databases back and forth, those are this server's own rows coming home.
//   - Sessions still running in the file are skipped and listed, since this
//     database's tables have moved on since then.
//   - Settings only fill in keys this database doesn't have yet.
//
// dry_run=true does the whole merge and rolls it back, to preview the counts.
// A real import first snapshots this database into the backups folder.

type importResult struct {
	DryRun          bool            `json:"dry_run"`
	Backup          string          `json:"backup,omitempty"`
	Users           int             `json:"users"`
	Tables          int             `json:"tables"`
	Customers       int             `json:"customers"`
	MenuItems       int             `json:"menu_items"`
	MenuItemNames   []string        `json:"menu_item_names"`
	Sessions        int             `json:"sessions"`
	Orders          int             `json:"orders"`
	WalkinOrders    int             `json:"walkin_orders"`
	Expenses        int             `json:"expenses"`
	AlreadyImported int             `json:"already_imported"`
	SkippedActive   []skippedActive `json:"skipped_active"`
}

type skippedActive struct {
	Table     string `json:"table"`
	Customer  string `json:"customer"`
	StartedAt string `json:"started_at"`
}

func dataDir() string {
	p := os.Getenv("DB_PATH")
	if p == "" {
		p = "/data/room9.db"
	}
	return filepath.Dir(p)
}

func (h *Handler) APIImportDB(c *gin.Context) {
	if c.PostForm("password") != ownerPassword() {
		c.JSON(http.StatusForbidden, gin.H{"error": "Password salah"})
		return
	}
	dryRun := c.PostForm("dry_run") == "true"

	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pilih file database (.db)"})
		return
	}
	if file.Size > 500<<20 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File terlalu besar"})
		return
	}

	dir := filepath.Join(dataDir(), "imports")
	if err := os.MkdirAll(dir, 0755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Tidak bisa menyimpan file"})
		return
	}
	path := filepath.Join(dir, fmt.Sprintf("import-%d.db", time.Now().UnixNano()))
	if err := c.SaveUploadedFile(file, path); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Tidak bisa menyimpan file"})
		return
	}
	defer func() {
		os.Remove(path)
		os.Remove(path + "-wal")
		os.Remove(path + "-shm")
	}()

	// The daily email attaches the backup as a .zip; accept it as-is.
	if err := unzipDBInPlace(path); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !isSQLiteFile(path) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File ini bukan database Room 9 (.db)"})
		return
	}
	// Bring the uploaded copy up to this version's schema, so every column the merge
	// reads exists even if the file comes from an older version of the app.
	src, err := db.Init(path)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File database tidak bisa dibaca: " + err.Error()})
		return
	}
	src.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	src.Close()

	result := importResult{DryRun: dryRun, MenuItemNames: []string{}, SkippedActive: []skippedActive{}}
	if !dryRun {
		name := fmt.Sprintf("pre-import-%s.db", time.Now().Format("2006-01-02-150405.000"))
		backupDir := filepath.Join(dataDir(), "backups")
		os.MkdirAll(backupDir, 0755)
		if _, err := h.db.Exec(`VACUUM INTO ?`, filepath.Join(backupDir, name)); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Backup sebelum import gagal: " + err.Error()})
			return
		}
		result.Backup = name
	}

	// ATTACH is per connection, so pin one for the whole merge.
	ctx := context.Background()
	conn, err := h.db.Conn(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "DB error"})
		return
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS src`, path); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Tidak bisa membuka file: " + err.Error()})
		return
	}
	defer conn.ExecContext(ctx, `DETACH DATABASE src`)

	var ownID, srcID string
	conn.QueryRowContext(ctx, `SELECT value FROM main.settings WHERE key='db_id'`).Scan(&ownID)
	conn.QueryRowContext(ctx, `SELECT value FROM src.settings WHERE key='db_id'`).Scan(&srcID)
	if ownID != "" && ownID == srcID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Ini database server ini sendiri — pilih file dari server lain"})
		return
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "DB error"})
		return
	}
	if err := mergeFromSrc(tx, &result); err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Import gagal, tidak ada yang berubah: " + err.Error()})
		return
	}
	if dryRun {
		tx.Rollback()
	} else if err := tx.Commit(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Import gagal: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

// unzipDBInPlace replaces a zip file at path with the first .db file inside it.
// Anything that isn't a zip is left alone.
func unzipDBInPlace(path string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil // not a zip
	}
	defer zr.Close()
	for _, f := range zr.File {
		if !strings.HasSuffix(strings.ToLower(f.Name), ".db") || f.UncompressedSize64 > 1<<30 {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("zip tidak bisa dibuka: %v", err)
		}
		tmp := path + ".unzipped"
		out, err := os.Create(tmp)
		if err != nil {
			rc.Close()
			return fmt.Errorf("tidak bisa menyimpan file")
		}
		_, err = io.Copy(out, io.LimitReader(rc, 1<<30))
		rc.Close()
		out.Close()
		if err != nil {
			os.Remove(tmp)
			return fmt.Errorf("zip rusak: %v", err)
		}
		return os.Rename(tmp, path)
	}
	return fmt.Errorf("zip ini tidak berisi file database (.db)")
}

func isSQLiteFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 16)
	if _, err := io.ReadFull(f, head); err != nil {
		return false
	}
	return string(head) == "SQLite format 3\x00"
}

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// idMap reads "SELECT id, key FROM ..." into key → id.
func idMap(tx *sql.Tx, query string) (map[string]int64, error) {
	rows, err := tx.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]int64{}
	for rows.Next() {
		var id int64
		var key string
		if err := rows.Scan(&id, &key); err != nil {
			return nil, err
		}
		if _, seen := m[norm(key)]; !seen {
			m[norm(key)] = id
		}
	}
	return m, rows.Err()
}

func nullable(m map[int64]int64, v sql.NullInt64) any {
	if !v.Valid {
		return nil
	}
	if id, ok := m[v.Int64]; ok {
		return id
	}
	return nil
}

func mergeFromSrc(tx *sql.Tx, r *importResult) error {
	// ── Users (by username) ──────────────────────────────────────────────────
	users := map[int64]int64{}
	dstUsers, err := idMap(tx, `SELECT id, username FROM main.users`)
	if err != nil {
		return err
	}
	if err := eachRow(tx, `SELECT id, username, password_hash, name, role FROM src.users`, func(rows *sql.Rows) error {
		var id int64
		var username, hash, name, role string
		if err := rows.Scan(&id, &username, &hash, &name, &role); err != nil {
			return err
		}
		if dst, ok := dstUsers[norm(username)]; ok {
			users[id] = dst
			return nil
		}
		res, err := tx.Exec(`INSERT INTO main.users (username, password_hash, name, role) VALUES (?, ?, ?, ?)`, username, hash, name, role)
		if err != nil {
			return err
		}
		users[id], _ = res.LastInsertId()
		dstUsers[norm(username)] = users[id]
		r.Users++
		return nil
	}); err != nil {
		return fmt.Errorf("users: %w", err)
	}

	// ── Tables (by name) ─────────────────────────────────────────────────────
	tables := map[int64]int64{}
	tableNames := map[int64]string{}
	dstTables, err := idMap(tx, `SELECT id, name FROM main.pool_tables`)
	if err != nil {
		return err
	}
	if err := eachRow(tx, `SELECT id, name, hourly_rate, price1, price2, price3, archived FROM src.pool_tables`, func(rows *sql.Rows) error {
		var id int64
		var name string
		var hourly, p1, p2, p3 float64
		var archived int
		if err := rows.Scan(&id, &name, &hourly, &p1, &p2, &p3, &archived); err != nil {
			return err
		}
		tableNames[id] = name
		if dst, ok := dstTables[norm(name)]; ok {
			tables[id] = dst
			return nil
		}
		res, err := tx.Exec(`INSERT INTO main.pool_tables (name, hourly_rate, price1, price2, price3, archived, status) VALUES (?, ?, ?, ?, ?, ?, 'available')`,
			name, hourly, p1, p2, p3, archived)
		if err != nil {
			return err
		}
		tables[id], _ = res.LastInsertId()
		dstTables[norm(name)] = tables[id]
		r.Tables++
		return nil
	}); err != nil {
		return fmt.Errorf("tables: %w", err)
	}

	// ── Customers (by phone, or by name when there's no phone) ───────────────
	customers := map[int64]int64{}
	customerNames := map[int64]string{}
	dstByPhone, err := idMap(tx, `SELECT id, phone FROM main.customers WHERE TRIM(phone) != ''`)
	if err != nil {
		return err
	}
	dstByName, err := idMap(tx, `SELECT id, name FROM main.customers WHERE TRIM(phone) = ''`)
	if err != nil {
		return err
	}
	if err := eachRow(tx, `SELECT id, name, phone FROM src.customers`, func(rows *sql.Rows) error {
		var id int64
		var name, phone string
		if err := rows.Scan(&id, &name, &phone); err != nil {
			return err
		}
		customerNames[id] = name
		lookup, key := dstByName, norm(name)
		if strings.TrimSpace(phone) != "" {
			lookup, key = dstByPhone, norm(phone)
		}
		if dst, ok := lookup[key]; ok {
			customers[id] = dst
			return nil
		}
		res, err := tx.Exec(`INSERT INTO main.customers (name, phone) VALUES (?, ?)`, name, phone)
		if err != nil {
			return err
		}
		customers[id], _ = res.LastInsertId()
		lookup[key] = customers[id]
		r.Customers++
		return nil
	}); err != nil {
		return fmt.Errorf("customers: %w", err)
	}

	// ── Menu items (by name) + combo links for newly added items ─────────────
	menu := map[int64]int64{}
	var newMenu []int64 // src ids of items added here
	dstMenu, err := idMap(tx, `SELECT id, name FROM main.menu_items`)
	if err != nil {
		return err
	}
	if err := eachRow(tx, `SELECT id, name, category, price, is_available, stock, cost, kind, deleted FROM src.menu_items`, func(rows *sql.Rows) error {
		var id int64
		var name, category, kind string
		var price, cost float64
		var avail, stock, deleted int
		if err := rows.Scan(&id, &name, &category, &price, &avail, &stock, &cost, &kind, &deleted); err != nil {
			return err
		}
		if dst, ok := dstMenu[norm(name)]; ok {
			menu[id] = dst
			return nil
		}
		// deleted = archived: kept for the old sales, hidden from Menu/Retail.
		res, err := tx.Exec(`INSERT INTO main.menu_items (name, category, price, is_available, stock, cost, kind, deleted) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			name, category, price, avail, stock, cost, kind, deleted)
		if err != nil {
			return err
		}
		menu[id], _ = res.LastInsertId()
		dstMenu[norm(name)] = menu[id]
		newMenu = append(newMenu, id)
		r.MenuItems++
		r.MenuItemNames = append(r.MenuItemNames, name)
		return nil
	}); err != nil {
		return fmt.Errorf("menu: %w", err)
	}
	for _, srcID := range newMenu {
		if err := eachRow(tx, fmt.Sprintf(`SELECT component_id, quantity FROM src.menu_item_components WHERE parent_id = %d`, srcID), func(rows *sql.Rows) error {
			var comp int64
			var qty int
			if err := rows.Scan(&comp, &qty); err != nil {
				return err
			}
			if dst, ok := menu[comp]; ok {
				_, err := tx.Exec(`INSERT INTO main.menu_item_components (parent_id, component_id, quantity) VALUES (?, ?, ?)`, menu[srcID], dst, qty)
				return err
			}
			return nil
		}); err != nil {
			return fmt.Errorf("combo: %w", err)
		}
	}

	// ── Sessions + orders ────────────────────────────────────────────────────
	imported, err := idMap(tx, `SELECT id, import_ref FROM main.sessions WHERE import_ref != ''`)
	if err != nil {
		return err
	}
	type sess struct {
		id, table, customer int64
		createdBy           sql.NullInt64
		started             string
		ended               sql.NullString
		tc, fc, tot, rate   float64
		status, billing     string
		duration            int
		method, label, src  string
	}
	var sessions []sess
	if err := eachRow(tx, `
		SELECT id, table_id, customer_id, created_by, started_at, ended_at, table_charge, fnb_charge,
		       total_amount, rate, status, billing_type, duration_minutes, payment_method, rate_label, source
		FROM src.sessions WHERE import_ref = '' ORDER BY id`, func(rows *sql.Rows) error {
		var s sess
		var tc, fc, tot sql.NullFloat64
		if err := rows.Scan(&s.id, &s.table, &s.customer, &s.createdBy, &s.started, &s.ended, &tc, &fc, &tot,
			&s.rate, &s.status, &s.billing, &s.duration, &s.method, &s.label, &s.src); err != nil {
			return err
		}
		s.tc, s.fc, s.tot = tc.Float64, fc.Float64, tot.Float64
		sessions = append(sessions, s)
		return nil
	}); err != nil {
		return fmt.Errorf("sessions: %w", err)
	}
	for _, s := range sessions {
		ref := fmt.Sprintf("import:%d", s.id)
		if _, done := imported[ref]; done {
			r.AlreadyImported++
			continue
		}
		if s.status != "completed" {
			r.SkippedActive = append(r.SkippedActive, skippedActive{tableNames[s.table], customerNames[s.customer], s.started})
			continue
		}
		table, okT := tables[s.table]
		customer, okC := customers[s.customer]
		if !okT || !okC {
			return fmt.Errorf("session %d refers to a missing table or customer", s.id)
		}
		res, err := tx.Exec(`
			INSERT INTO main.sessions (table_id, customer_id, created_by, started_at, ended_at, table_charge, fnb_charge,
			                           total_amount, rate, status, billing_type, duration_minutes, payment_method, rate_label, source, import_ref)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'completed', ?, ?, ?, ?, ?, ?)`,
			table, customer, nullable(users, s.createdBy), s.started, s.ended, s.tc, s.fc, s.tot, s.rate,
			s.billing, s.duration, s.method, s.label, s.src, ref)
		if err != nil {
			return fmt.Errorf("session %d: %w", s.id, err)
		}
		newID, _ := res.LastInsertId()
		r.Sessions++

		if err := eachRow(tx, fmt.Sprintf(`SELECT menu_item_id, quantity, unit_price, note, created_at, kitchen_sent, unit_cost FROM src.orders WHERE session_id = %d`, s.id), func(rows *sql.Rows) error {
			var item int64
			var qty, sent int
			var price float64
			var note string
			var created sql.NullString
			var cost sql.NullFloat64
			if err := rows.Scan(&item, &qty, &price, &note, &created, &sent, &cost); err != nil {
				return err
			}
			dstItem, err := menuFor(tx, menu, item, "")
			if err != nil {
				return err
			}
			var costVal any
			if cost.Valid {
				costVal = cost.Float64
			}
			_, err = tx.Exec(`INSERT INTO main.orders (session_id, menu_item_id, quantity, unit_price, note, created_at, kitchen_sent, unit_cost)
				VALUES (?, ?, ?, ?, ?, COALESCE(?, CURRENT_TIMESTAMP), ?, ?)`, newID, dstItem, qty, price, note, created, sent, costVal)
			if err == nil {
				r.Orders++
			}
			return err
		}); err != nil {
			return fmt.Errorf("orders of session %d: %w", s.id, err)
		}
	}

	// ── Walk-in orders + items ───────────────────────────────────────────────
	importedW, err := idMap(tx, `SELECT id, import_ref FROM main.walkin_orders WHERE import_ref != ''`)
	if err != nil {
		return err
	}
	type walk struct {
		id        int64
		method    string
		total     float64
		note      string
		createdBy sql.NullInt64
		created   string
	}
	var walks []walk
	if err := eachRow(tx, `SELECT id, payment_method, total, note, created_by, created_at FROM src.walkin_orders WHERE import_ref = '' ORDER BY id`, func(rows *sql.Rows) error {
		var w walk
		if err := rows.Scan(&w.id, &w.method, &w.total, &w.note, &w.createdBy, &w.created); err != nil {
			return err
		}
		walks = append(walks, w)
		return nil
	}); err != nil {
		return fmt.Errorf("walk-in: %w", err)
	}
	for _, w := range walks {
		ref := fmt.Sprintf("import:%d", w.id)
		if _, done := importedW[ref]; done {
			r.AlreadyImported++
			continue
		}
		res, err := tx.Exec(`INSERT INTO main.walkin_orders (payment_method, total, note, created_by, created_at, import_ref) VALUES (?, ?, ?, ?, ?, ?)`,
			w.method, w.total, w.note, nullable(users, w.createdBy), w.created, ref)
		if err != nil {
			return fmt.Errorf("walk-in %d: %w", w.id, err)
		}
		newID, _ := res.LastInsertId()
		r.WalkinOrders++
		if err := eachRow(tx, fmt.Sprintf(`SELECT menu_item_id, item_name, item_category, quantity, unit_price, unit_cost FROM src.walkin_order_items WHERE order_id = %d`, w.id), func(rows *sql.Rows) error {
			var item int64
			var name, cat string
			var qty int
			var price float64
			var cost sql.NullFloat64
			if err := rows.Scan(&item, &name, &cat, &qty, &price, &cost); err != nil {
				return err
			}
			var costVal any
			if cost.Valid {
				costVal = cost.Float64
			}
			dstItem, err := menuFor(tx, menu, item, name)
			if err != nil {
				return err
			}
			_, err = tx.Exec(`INSERT INTO main.walkin_order_items (order_id, menu_item_id, item_name, item_category, quantity, unit_price, unit_cost)
				VALUES (?, ?, ?, ?, ?, ?, ?)`, newID, dstItem, name, cat, qty, price, costVal)
			return err
		}); err != nil {
			return fmt.Errorf("walk-in items %d: %w", w.id, err)
		}
	}

	// ── Expenses ─────────────────────────────────────────────────────────────
	importedE, err := idMap(tx, `SELECT id, import_ref FROM main.expenses WHERE import_ref != ''`)
	if err != nil {
		return err
	}
	type expense struct {
		id                   int64
		amount               float64
		category, desc, date string
		createdBy            sql.NullInt64
		created              sql.NullString
	}
	var expenses []expense
	if err := eachRow(tx, `SELECT id, amount, category, description, expense_date, created_by, created_at FROM src.expenses WHERE import_ref = '' ORDER BY id`, func(rows *sql.Rows) error {
		var e expense
		if err := rows.Scan(&e.id, &e.amount, &e.category, &e.desc, &e.date, &e.createdBy, &e.created); err != nil {
			return err
		}
		expenses = append(expenses, e)
		return nil
	}); err != nil {
		return fmt.Errorf("expenses: %w", err)
	}
	for _, e := range expenses {
		ref := fmt.Sprintf("import:%d", e.id)
		if _, done := importedE[ref]; done {
			r.AlreadyImported++
			continue
		}
		if _, err := tx.Exec(`INSERT INTO main.expenses (amount, category, description, expense_date, created_by, created_at, import_ref)
			VALUES (?, ?, ?, ?, ?, COALESCE(?, CURRENT_TIMESTAMP), ?)`,
			e.amount, e.category, e.desc, e.date, nullable(users, e.createdBy), e.created, ref); err != nil {
			return fmt.Errorf("expense %d: %w", e.id, err)
		}
		r.Expenses++
	}

	// ── Settings: only keys this database doesn't have ──────────────────────
	if _, err := tx.Exec(`INSERT OR IGNORE INTO main.settings (key, value) SELECT key, value FROM src.settings`); err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	return nil
}

// menuFor maps a menu item id of the imported file to this database. An item that
// no longer exists in the file (deleted there) gets a hidden placeholder here, so its
// old sales are still imported.
func menuFor(tx *sql.Tx, menu map[int64]int64, srcID int64, name string) (int64, error) {
	if id, ok := menu[srcID]; ok {
		return id, nil
	}
	if name == "" {
		name = fmt.Sprintf("Menu lama #%d", srcID)
	}
	res, err := tx.Exec(`INSERT INTO main.menu_items (name, category, price, is_available) VALUES (?, 'Lainnya', 0, 0)`, name+" (impor)")
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	menu[srcID] = id
	return id, nil
}

// eachRow runs fn for every row of query, fully reading and closing the rows before
// returning.
func eachRow(tx *sql.Tx, query string, fn func(*sql.Rows) error) error {
	rows, err := tx.Query(query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// APIExportDB downloads a consistent copy of this database (owner password), e.g.
// to import Railway's transactions back into Biznet.
func (h *Handler) APIExportDB(c *gin.Context) {
	if c.PostForm("password") != ownerPassword() {
		c.JSON(http.StatusForbidden, gin.H{"error": "Password salah"})
		return
	}
	dir := filepath.Join(dataDir(), "imports")
	if err := os.MkdirAll(dir, 0755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Export gagal"})
		return
	}
	path := filepath.Join(dir, fmt.Sprintf("export-%d.db", time.Now().UnixNano()))
	defer os.Remove(path)
	if _, err := h.db.Exec(`VACUUM INTO ?`, path); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Export gagal: " + err.Error()})
		return
	}
	c.FileAttachment(path, fmt.Sprintf("room9-%s.db", time.Now().Format("2006-01-02-1504")))
}
