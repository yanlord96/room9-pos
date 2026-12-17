package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

func Init(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	// modernc.org/sqlite uses _pragma=... DSN params (NOT mattn's _journal_mode=...).
	// WAL lets reads run concurrently with writes; busy_timeout avoids "database is locked".
	dsn := path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	database, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	database.SetMaxOpenConns(1)

	// Fold any bloated WAL from before back into the main db file
	database.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)

	if err := migrate(database); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	alterSessions(database)
	if err := seed(database); err != nil {
		return nil, fmt.Errorf("seed: %w", err)
	}
	// A brand-new database seeds its tables after the price backfill above ran, so
	// fill price1 again here; otherwise fresh tables would cost Rp 0 until a restart.
	database.Exec(`UPDATE pool_tables SET price1 = hourly_rate WHERE price1 = 0`)
	// Random identity of this database, so importing a server's own download into
	// itself (which would duplicate everything) can be refused.
	database.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES ('db_id', lower(hex(randomblob(8))))`)

	// Drop expired login sessions so the table doesn't grow unbounded
	database.Exec(`DELETE FROM app_sessions WHERE expires_at < ?`, time.Now().UTC().Format("2006-01-02 15:04:05"))

	return database, nil
}

func migrate(db *sql.DB) error {
	_, err := db.Exec(`
	CREATE TABLE IF NOT EXISTS users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT UNIQUE NOT NULL,
		password_hash TEXT NOT NULL,
		name TEXT NOT NULL,
		role TEXT NOT NULL CHECK(role IN ('admin','staff')),
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS customers (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		phone TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS menu_items (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		category TEXT NOT NULL,
		price REAL NOT NULL,
		is_available INTEGER NOT NULL DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS pool_tables (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		hourly_rate REAL NOT NULL,
		status TEXT NOT NULL DEFAULT 'available' CHECK(status IN ('available','occupied','maintenance')),
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS sessions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		table_id INTEGER NOT NULL,
		customer_id INTEGER NOT NULL,
		started_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		ended_at DATETIME,
		table_charge REAL DEFAULT 0,
		fnb_charge REAL DEFAULT 0,
		total_amount REAL DEFAULT 0,
		status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','completed')),
		created_by INTEGER,
		FOREIGN KEY (table_id) REFERENCES pool_tables(id),
		FOREIGN KEY (customer_id) REFERENCES customers(id),
		FOREIGN KEY (created_by) REFERENCES users(id)
	);

	CREATE TABLE IF NOT EXISTS orders (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id INTEGER NOT NULL,
		menu_item_id INTEGER NOT NULL,
		quantity INTEGER NOT NULL DEFAULT 1,
		unit_price REAL NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (session_id) REFERENCES sessions(id),
		FOREIGN KEY (menu_item_id) REFERENCES menu_items(id)
	);

	CREATE TABLE IF NOT EXISTS app_sessions (
		id TEXT PRIMARY KEY,
		user_id INTEGER NOT NULL,
		expires_at DATETIME NOT NULL,
		FOREIGN KEY (user_id) REFERENCES users(id)
	);
	`)
	return err
}

func alterSessions(db *sql.DB) {
	// ignore errors — columns may already exist
	db.Exec(`ALTER TABLE sessions ADD COLUMN billing_type TEXT NOT NULL DEFAULT 'open'`)
	db.Exec(`ALTER TABLE sessions ADD COLUMN duration_minutes INTEGER NOT NULL DEFAULT 0`)
	db.Exec(`ALTER TABLE sessions ADD COLUMN payment_method TEXT NOT NULL DEFAULT 'cash'`)
	// NOTE: SQLite forbids ADD COLUMN with a non-constant default (CURRENT_TIMESTAMP),
	// so this must be a plain column — the UPDATE statements set updated_at explicitly.
	db.Exec(`ALTER TABLE users ADD COLUMN updated_at DATETIME`)
	db.Exec(`ALTER TABLE menu_items ADD COLUMN stock INTEGER NOT NULL DEFAULT -1`)
	db.Exec(`ALTER TABLE orders ADD COLUMN note TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE orders ADD COLUMN kitchen_sent INTEGER NOT NULL DEFAULT 0`)

	// 3-tier per-table pricing: each table carries three price options; the one the
	// admin picks at booking is snapshotted onto the session (rate + rate_label) so
	// later price edits never rewrite history.
	db.Exec(`ALTER TABLE pool_tables ADD COLUMN price1 REAL NOT NULL DEFAULT 0`)
	db.Exec(`ALTER TABLE pool_tables ADD COLUMN price2 REAL NOT NULL DEFAULT 0`)
	db.Exec(`ALTER TABLE pool_tables ADD COLUMN price3 REAL NOT NULL DEFAULT 0`)
	// archived=1 hides a table from booking/management/dashboard while keeping its
	// past sessions intact for reports (a hard delete is blocked by the FK anyway).
	db.Exec(`ALTER TABLE pool_tables ADD COLUMN archived INTEGER NOT NULL DEFAULT 0`)
	db.Exec(`ALTER TABLE sessions ADD COLUMN rate REAL NOT NULL DEFAULT 0`)
	db.Exec(`ALTER TABLE sessions ADD COLUMN rate_label TEXT NOT NULL DEFAULT ''`)
	// Modal (cost price) per menu item, snapshotted onto each order line at sale.
	// unit_cost stays NULL on older lines; reports fall back to the item's current cost.
	db.Exec(`ALTER TABLE menu_items ADD COLUMN cost REAL NOT NULL DEFAULT 0`)
	db.Exec(`ALTER TABLE orders ADD COLUMN unit_cost REAL`)
	// Seed the first tier from the legacy single rate for any table not yet configured.
	db.Exec(`UPDATE pool_tables SET price1 = hourly_rate WHERE price1 = 0`)

	// Global key-value settings (price-tier labels live here — shared across all tables).
	db.Exec(`CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
	db.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES
		('price1_label', 'Siang'),
		('price2_label', 'Malam'),
		('price3_label', 'Open')`)
	// One-time rename of the original shipped defaults (only touches rows still at the old value).
	db.Exec(`UPDATE settings SET value='Siang' WHERE key='price1_label' AND value='Reguler'`)
	db.Exec(`UPDATE settings SET value='Malam' WHERE key='price2_label' AND value='Happy Hour'`)
	db.Exec(`UPDATE settings SET value='Open'  WHERE key='price3_label' AND value='Member'`)
	db.Exec(`CREATE TABLE IF NOT EXISTS expenses (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		amount REAL NOT NULL,
		category TEXT NOT NULL,
		description TEXT NOT NULL,
		expense_date DATE NOT NULL DEFAULT (date('now')),
		created_by INTEGER,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (created_by) REFERENCES users(id)
	)`)
	// Combo menu items: a parent menu item is made of one or more ingredient menu
	// items; ordering the combo deducts each ingredient's stock instead of its own.
	db.Exec(`CREATE TABLE IF NOT EXISTS menu_item_components (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		parent_id INTEGER NOT NULL,
		component_id INTEGER NOT NULL,
		quantity INTEGER NOT NULL DEFAULT 1,
		FOREIGN KEY (parent_id) REFERENCES menu_items(id),
		FOREIGN KEY (component_id) REFERENCES menu_items(id)
	)`)
	db.Exec(`CREATE TABLE IF NOT EXISTS walkin_orders (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		payment_method TEXT NOT NULL DEFAULT 'cash',
		total REAL NOT NULL DEFAULT 0,
		note TEXT NOT NULL DEFAULT '',
		created_by INTEGER,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (created_by) REFERENCES users(id)
	)`)
	db.Exec(`CREATE TABLE IF NOT EXISTS walkin_order_items (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		order_id INTEGER NOT NULL,
		menu_item_id INTEGER NOT NULL,
		item_name TEXT NOT NULL,
		item_category TEXT NOT NULL,
		quantity INTEGER NOT NULL,
		unit_price REAL NOT NULL,
		FOREIGN KEY (order_id) REFERENCES walkin_orders(id),
		FOREIGN KEY (menu_item_id) REFERENCES menu_items(id)
	)`)
	db.Exec(`ALTER TABLE walkin_order_items ADD COLUMN unit_cost REAL`)
	// 'manual' = entered afterwards by an admin (e.g. from the notebook during an outage).
	db.Exec(`ALTER TABLE sessions ADD COLUMN source TEXT NOT NULL DEFAULT ''`)
	// 'fnb' or 'retail' (gloves, vapes, cues, chalk…): retail is its own income stream.
	db.Exec(`ALTER TABLE menu_items ADD COLUMN kind TEXT NOT NULL DEFAULT 'fnb'`)
	// A sold item can't be removed (past orders point to it), so "delete" hides it instead.
	db.Exec(`ALTER TABLE menu_items ADD COLUMN deleted INTEGER NOT NULL DEFAULT 0`)
	// import_ref = "import:<id in the imported file>", so re-importing never duplicates.
	db.Exec(`ALTER TABLE sessions ADD COLUMN import_ref TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE walkin_orders ADD COLUMN import_ref TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE expenses ADD COLUMN import_ref TEXT NOT NULL DEFAULT ''`)
	// Dashboard waiting list. status: waiting → seated (session_id set) or removed.
	db.Exec(`CREATE TABLE IF NOT EXISTS waitlist (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		phone TEXT NOT NULL DEFAULT '',
		customer_id INTEGER,
		party_size INTEGER NOT NULL DEFAULT 0,
		pref_table_id INTEGER,
		pref_tier INTEGER,
		note TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'waiting',
		session_id INTEGER,
		created_by INTEGER,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		done_at DATETIME
	)`)
}

func seed(db *sql.DB) error {
	var count int
	db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count)
	if count > 0 {
		return nil
	}

	// default password for both accounts: admin123
	hash := "$2a$10$QdjRCq3hU22eQgtMd0Wc2ebtYmWgw7moxf7lynY1.7iuRwNbG9apS"
	_, err := db.Exec(`
		INSERT INTO users (username, password_hash, name, role) VALUES
		(?, ?, 'Administrator', 'admin'),
		(?, ?, 'Staff', 'staff')
	`, "admin", hash, "staff", hash)
	if err != nil {
		return err
	}

	_, err = db.Exec(`
		INSERT INTO customers (name, phone) VALUES
		('Budi Santoso', '08123456789'),
		('Siti Rahayu', '08987654321')
	`)
	if err != nil {
		return err
	}

	_, err = db.Exec(`
		INSERT INTO pool_tables (name, hourly_rate) VALUES
		('Table 1', 30000),
		('Table 2', 30000),
		('Table 3', 30000),
		('Table 4', 30000),
		('Table 5', 40000),
		('Table 6', 40000),
		('Table 7', 50000),
		('Table 8', 50000)
	`)
	if err != nil {
		return err
	}

	_, err = db.Exec(`
		INSERT INTO menu_items (name, category, price) VALUES
		('Nasi Goreng', 'Food', 20000),
		('Mie Goreng', 'Food', 18000),
		('Ayam Geprek', 'Food', 22000),
		('Kentang Goreng', 'Snacks', 12000),
		('Cireng Isi', 'Snacks', 10000),
		('Tahu Crispy', 'Snacks', 8000),
		('Es Teh Manis', 'Drinks', 5000),
		('Es Jeruk', 'Drinks', 8000),
		('Air Mineral', 'Drinks', 5000),
		('Kopi Hitam', 'Drinks', 8000),
		('Kopi Susu', 'Drinks', 12000),
		('Jus Alpukat', 'Drinks', 15000)
	`)
	return err
}
