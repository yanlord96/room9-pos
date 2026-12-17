package handlers

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Daily email report: every morning (07:00 WIB by default) the owner(s) get a
// summary of yesterday's transactions by email.
//
// Configured by environment variables; it stays off until all three are set:
//   SMTP_EMAIL     Gmail address that sends the report (also the login)
//   SMTP_PASSWORD  Gmail app password
//   REPORT_EMAILS  recipients, comma separated
// Optional: SMTP_HOST (smtp.gmail.com), SMTP_PORT (587), REPORT_HOUR (7, in WIB),
// REPORT_ATTACH_DB=false to stop attaching the zipped database backup (on by default,
// so the owners always have an off-site copy).
//
// Hosts that block SMTP (Railway Hobby): set BREVO_API_KEY instead of SMTP_PASSWORD.
// The report is then sent through Brevo's HTTPS API, from SMTP_EMAIL (which must be
// a verified sender in Brevo).

// wib is fixed UTC+7, so the report doesn't depend on the container's timezone.
var wib = time.FixedZone("WIB", 7*3600)

type mailConfig struct {
	Host, Port, User, Pass string
	BrevoKey, BrevoURL     string
	To                     []string
	Hour                   int
	AttachDB               bool
}

type mailAttachment struct {
	Name string
	Data []byte
}

// Attachments above this are left out (Brevo allows ~10 MB per email, Gmail 25 MB).
const maxAttachment = 8 << 20

func mailConfigFromEnv() mailConfig {
	cfg := mailConfig{
		Host: envOr("SMTP_HOST", "smtp.gmail.com"),
		Port: envOr("SMTP_PORT", "587"),
		User: strings.TrimSpace(os.Getenv("SMTP_EMAIL")),
		// Gmail shows app passwords in groups of 4 ("abcd efgh ..."); spaces aren't part of it.
		Pass: strings.ReplaceAll(os.Getenv("SMTP_PASSWORD"), " ", ""),
		Hour: 7,
		// Brevo (HTTPS) takes priority over SMTP when its key is set.
		BrevoKey: strings.TrimSpace(os.Getenv("BREVO_API_KEY")),
		BrevoURL: envOr("BREVO_API_URL", "https://api.brevo.com/v3/smtp/email"),
		AttachDB: strings.ToLower(strings.TrimSpace(os.Getenv("REPORT_ATTACH_DB"))) != "false",
	}
	for _, e := range strings.Split(os.Getenv("REPORT_EMAILS"), ",") {
		if e = strings.TrimSpace(e); e != "" {
			cfg.To = append(cfg.To, e)
		}
	}
	if n, err := strconv.Atoi(os.Getenv("REPORT_HOUR")); err == nil && n >= 0 && n <= 23 {
		cfg.Hour = n
	}
	return cfg
}

func (m mailConfig) missing() string {
	var miss []string
	if m.User == "" {
		miss = append(miss, "SMTP_EMAIL")
	}
	if m.Pass == "" && m.BrevoKey == "" {
		miss = append(miss, "SMTP_PASSWORD atau BREVO_API_KEY")
	}
	if len(m.To) == 0 {
		miss = append(miss, "REPORT_EMAILS")
	}
	return strings.Join(miss, ", ")
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// StartDailyReport checks every minute whether yesterday's report is due and not yet
// sent. The sent date is stored in settings, so restarts never send it twice. A failed
// send is retried every 30 minutes until it works or the day is over.
func (h *Handler) StartDailyReport() {
	cfg := mailConfigFromEnv()
	if miss := cfg.missing(); miss != "" {
		log.Printf("daily report: off (set %s to enable)", miss)
		return
	}
	via := "SMTP " + cfg.Host
	if cfg.BrevoKey != "" {
		via = "Brevo"
	}
	log.Printf("daily report: enabled — %d recipient(s) at %02d:00 WIB via %s", len(cfg.To), cfg.Hour, via)
	go func() {
		var lastFail time.Time
		for {
			now := time.Now().In(wib)
			// The last finished business day (06:00–06:00), e.g. at 07:00 on the 15th: the 14th.
			day := businessNow().AddDate(0, 0, -1).Format("2006-01-02")
			var sent string
			h.db.QueryRow(`SELECT value FROM settings WHERE key='daily_report_sent'`).Scan(&sent)
			if now.Hour() >= cfg.Hour && sent != day && time.Since(lastFail) > 30*time.Minute {
				if err := h.sendDailyReport(cfg, day); err != nil {
					lastFail = time.Now()
					log.Printf("daily report %s: %v (retrying in 30 min)", day, err)
				} else {
					h.db.Exec(`INSERT INTO settings (key, value) VALUES ('daily_report_sent', ?)
						ON CONFLICT(key) DO UPDATE SET value=excluded.value`, day)
					log.Printf("daily report %s: sent to %s", day, strings.Join(cfg.To, ", "))
				}
			}
			time.Sleep(time.Minute)
		}
	}()
}

// APIDailyReportSend sends a day's report now (default yesterday), to test the email
// setup. Owner password, like the other owner-only figures.
func (h *Handler) APIDailyReportSend(c *gin.Context) {
	var body struct {
		Password string `json:"password"`
		Date     string `json:"date"` // YYYY-MM-DD (WIB); empty = yesterday
	}
	c.ShouldBindJSON(&body)
	if body.Password != ownerPassword() {
		c.JSON(http.StatusForbidden, gin.H{"error": "Password salah"})
		return
	}
	day := body.Date
	if day == "" {
		day = businessNow().AddDate(0, 0, -1).Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", day); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Tanggal tidak valid"})
		return
	}
	cfg := mailConfigFromEnv()
	if miss := cfg.missing(); miss != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Email belum diatur — isi variabel " + miss})
		return
	}
	if err := h.sendDailyReport(cfg, day); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Gagal kirim email: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"sent_to": cfg.To, "date": day})
}

// APIDailyReportPreview returns the report HTML without sending it.
func (h *Handler) APIDailyReportPreview(c *gin.Context) {
	var body struct {
		Password string `json:"password"`
		Date     string `json:"date"`
	}
	c.ShouldBindJSON(&body)
	if body.Password != ownerPassword() {
		c.JSON(http.StatusForbidden, gin.H{"error": "Password salah"})
		return
	}
	if body.Date == "" {
		body.Date = businessNow().AddDate(0, 0, -1).Format("2006-01-02")
	}
	subject, html, err := h.buildDailyReport(body.Date)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	cfg := mailConfigFromEnv()
	c.JSON(http.StatusOK, gin.H{"subject": subject, "html": html, "recipients": cfg.To, "missing": cfg.missing(), "hour": cfg.Hour})
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func (h *Handler) sendDailyReport(cfg mailConfig, day string) error {
	subject, body, err := h.buildDailyReport(day)
	if err != nil {
		return fmt.Errorf("build report: %w", err)
	}
	var files []mailAttachment
	if cfg.AttachDB {
		// A backup problem shouldn't stop the report itself; it says so in the email instead.
		att, err := h.zippedBackup()
		note := ""
		switch {
		case err != nil:
			log.Printf("daily report: backup attachment failed: %v", err)
			note = "Backup database gagal dilampirkan hari ini: " + html.EscapeString(err.Error())
		case len(att.Data) > maxAttachment:
			note = fmt.Sprintf("Backup database terlalu besar untuk email (%.1f MB) — download manual lewat Payments → Import.", float64(len(att.Data))/(1<<20))
		default:
			files = append(files, att)
			note = fmt.Sprintf("Lampiran: <b>%s</b> (%.0f KB) — backup lengkap database. Simpan email ini; file-nya bisa langsung di-import di server baru lewat Payments → Import.",
				att.Name, float64(len(att.Data))/1024)
		}
		body = strings.Replace(body, footerMarker,
			`<p style="margin:20px 0 0;color:#555;font-size:12px">`+note+`</p>`+footerMarker, 1)
	}
	if cfg.BrevoKey != "" {
		return sendBrevo(cfg, subject, body, files)
	}
	return sendMail(cfg, subject, body, files)
}

// zippedBackup makes a consistent copy of the database (VACUUM INTO, safe while the
// app is in use) and zips it.
func (h *Handler) zippedBackup() (mailAttachment, error) {
	dir := filepath.Join(dataDir(), "imports")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return mailAttachment{}, err
	}
	path := filepath.Join(dir, fmt.Sprintf("mail-backup-%d.db", time.Now().UnixNano()))
	defer os.Remove(path)
	if _, err := h.db.Exec(`VACUUM INTO ?`, path); err != nil {
		return mailAttachment{}, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return mailAttachment{}, err
	}
	stamp := time.Now().In(wib).Format("2006-01-02-1504")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "room9-" + stamp + ".db", Method: zip.Deflate, Modified: time.Now()})
	if err != nil {
		return mailAttachment{}, err
	}
	if _, err := w.Write(raw); err != nil {
		return mailAttachment{}, err
	}
	if err := zw.Close(); err != nil {
		return mailAttachment{}, err
	}
	return mailAttachment{Name: "room9-backup-" + stamp + ".zip", Data: buf.Bytes()}, nil
}

// ── Report data ──────────────────────────────────────────────────────────────

type dailyReport struct {
	Day                      time.Time
	TableCount, WalkinCount  int
	ManualCount              int
	TableRevenue, SessionFnb float64
	WalkinRevenue            float64
	Retail                   float64 // retail part of the session + walk-in orders
	Cost, Expenses           float64
	Methods                  map[string]float64
	Tables                   []dailyTableRow
	Items                    []dailyItemRow
	ExpenseRows              []dailyExpenseRow
	MonthTable, MonthFnb     float64
	MonthRetail              float64
	RetailItems              []dailyItemRow
	Targets                  [3]targetTier
	StillRunning             int
}

type dailyTableRow struct {
	Name     string
	Sessions int
	Minutes  float64
	Revenue  float64
}

type dailyItemRow struct {
	Name    string
	Qty     int
	Revenue float64
}

type dailyExpenseRow struct {
	Category, Description string
	Amount                float64
}

// Fnb is food & drink only; retail items are reported separately.
func (r dailyReport) Fnb() float64   { return r.SessionFnb + r.WalkinRevenue - r.Retail }
func (r dailyReport) Total() float64 { return r.TableRevenue + r.Fnb() + r.Retail }

func (h *Handler) loadDailyReport(day string) (dailyReport, error) {
	// Business day: 06:00 that date to 06:00 the next morning.
	start, err := businessDayStart(day)
	if err != nil {
		return dailyReport{}, err
	}
	end := start.AddDate(0, 0, 1)
	from, to := start.UTC().Format(sqlTime), end.UTC().Format(sqlTime)
	monthFrom := time.Date(start.Year(), start.Month(), 1, businessDayStartHour, 0, 0, 0, wib).UTC().Format(sqlTime)

	r := dailyReport{Day: start, Methods: map[string]float64{}, Targets: h.loadTargets()}

	// Table sessions finished that day.
	err = h.db.QueryRow(`
		SELECT COUNT(*), COALESCE(SUM(table_charge),0), COALESCE(SUM(fnb_charge),0), COALESCE(SUM(source='manual'),0)
		FROM sessions WHERE status='completed' AND ended_at >= ? AND ended_at < ?`, from, to).
		Scan(&r.TableCount, &r.TableRevenue, &r.SessionFnb, &r.ManualCount)
	if err != nil {
		return r, err
	}
	if err := eachDBRow(h.db, `
		SELECT payment_method, SUM(total_amount) FROM sessions
		WHERE status='completed' AND ended_at >= ? AND ended_at < ? GROUP BY payment_method`, []any{from, to}, func(rows *sql.Rows) error {
		var m string
		var v float64
		if err := rows.Scan(&m, &v); err != nil {
			return err
		}
		r.Methods[m] += v
		return nil
	}); err != nil {
		return r, err
	}
	if err := eachDBRow(h.db, `
		SELECT COALESCE(t.name,'(meja dihapus)'), COUNT(*),
		       COALESCE(SUM(CASE WHEN s.billing_type='fixed' AND s.duration_minutes > 0 THEN s.duration_minutes
		                         ELSE (julianday(s.ended_at) - julianday(s.started_at)) * 1440 END),0), COALESCE(SUM(s.table_charge),0)
		FROM sessions s LEFT JOIN pool_tables t ON t.id = s.table_id
		WHERE s.status='completed' AND s.ended_at >= ? AND s.ended_at < ?
		GROUP BY s.table_id ORDER BY t.name`, []any{from, to}, func(rows *sql.Rows) error {
		var t dailyTableRow
		if err := rows.Scan(&t.Name, &t.Sessions, &t.Minutes, &t.Revenue); err != nil {
			return err
		}
		r.Tables = append(r.Tables, t)
		return nil
	}); err != nil {
		return r, err
	}

	// Walk-in orders that day.
	if err := h.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(total),0) FROM walkin_orders WHERE created_at >= ? AND created_at < ?`, from, to).
		Scan(&r.WalkinCount, &r.WalkinRevenue); err != nil {
		return r, err
	}
	if err := eachDBRow(h.db, `SELECT payment_method, SUM(total) FROM walkin_orders WHERE created_at >= ? AND created_at < ? GROUP BY payment_method`,
		[]any{from, to}, func(rows *sql.Rows) error {
			var m string
			var v float64
			if err := rows.Scan(&m, &v); err != nil {
				return err
			}
			r.Methods[m] += v
			return nil
		}); err != nil {
		return r, err
	}

	// Items sold (table orders + walk-in), split F&B / Retail, and their modal.
	items := map[string]*dailyItemRow{}
	retailItems := map[string]*dailyItemRow{}
	if err := eachDBRow(h.db, fmt.Sprintf(`
		SELECT COALESCE(m.name,'(menu dihapus)'), COALESCE(m.kind,'fnb'), o.quantity, o.unit_price, %s
		FROM orders o JOIN sessions s ON s.id = o.session_id
		LEFT JOIN menu_items m ON m.id = o.menu_item_id
		WHERE s.status='completed' AND s.ended_at >= ? AND s.ended_at < ?
		UNION ALL
		SELECT wi.item_name, COALESCE(wm.kind,'fnb'), wi.quantity, wi.unit_price, %s
		FROM walkin_order_items wi JOIN walkin_orders w ON w.id = wi.order_id
		LEFT JOIN menu_items wm ON wm.id = wi.menu_item_id
		WHERE w.created_at >= ? AND w.created_at < ?`, unitCostSQL("o"), unitCostSQL("wi")),
		[]any{from, to, from, to}, func(rows *sql.Rows) error {
			var name, kind string
			var qty int
			var price, cost float64
			if err := rows.Scan(&name, &kind, &qty, &price, &cost); err != nil {
				return err
			}
			group := items
			if kind == "retail" {
				group = retailItems
				r.Retail += price * float64(qty)
			}
			it := group[name]
			if it == nil {
				it = &dailyItemRow{Name: name}
				group[name] = it
			}
			it.Qty += qty
			it.Revenue += price * float64(qty)
			r.Cost += cost * float64(qty)
			return nil
		}); err != nil {
		return r, err
	}
	for _, it := range items {
		r.Items = append(r.Items, *it)
	}
	for _, it := range retailItems {
		r.RetailItems = append(r.RetailItems, *it)
	}
	sort.Slice(r.RetailItems, func(i, j int) bool { return r.RetailItems[i].Revenue > r.RetailItems[j].Revenue })
	sort.Slice(r.Items, func(i, j int) bool {
		if r.Items[i].Qty != r.Items[j].Qty {
			return r.Items[i].Qty > r.Items[j].Qty
		}
		return r.Items[i].Name < r.Items[j].Name
	})

	// Expenses dated that day.
	if err := eachDBRow(h.db, `SELECT category, description, amount FROM expenses WHERE date(expense_date) = ? ORDER BY amount DESC`,
		[]any{day}, func(rows *sql.Rows) error {
			var e dailyExpenseRow
			if err := rows.Scan(&e.Category, &e.Description, &e.Amount); err != nil {
				return err
			}
			r.ExpenseRows = append(r.ExpenseRows, e)
			r.Expenses += e.Amount
			return nil
		}); err != nil {
		return r, err
	}

	// Month to date (1st up to and including that day), for the worker targets.
	// Retail is left out of F&B (it doesn't count toward the F&B goal).
	var sessionFnb, walkin, sessionRetail, walkinRetail float64
	h.db.QueryRow(withRetail(`SELECT COALESCE(SUM(table_charge),0), COALESCE(SUM(fnb_charge),0), COALESCE(SUM({RS}),0) FROM sessions s
		WHERE status='completed' AND ended_at >= ? AND ended_at < ?`), monthFrom, to).Scan(&r.MonthTable, &sessionFnb, &sessionRetail)
	h.db.QueryRow(withRetail(`SELECT COALESCE(SUM(total),0), COALESCE(SUM({RW}),0) FROM walkin_orders w WHERE created_at >= ? AND created_at < ?`), monthFrom, to).Scan(&walkin, &walkinRetail)
	r.MonthRetail = sessionRetail + walkinRetail
	r.MonthFnb = sessionFnb + walkin - r.MonthRetail

	h.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE status='active'`).Scan(&r.StillRunning)
	return r, nil
}

func eachDBRow(db *sql.DB, query string, args []any, fn func(*sql.Rows) error) error {
	rows, err := db.Query(query, args...)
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

// ── Email HTML ───────────────────────────────────────────────────────────────

var idDays = []string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}
var idMonths = []string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

func idDate(t time.Time) string {
	return fmt.Sprintf("%s, %d %s %d", idDays[t.Weekday()], t.Day(), idMonths[t.Month()], t.Year())
}

// rp formats like the app: Rp 1.250.000
func rp(v float64) string {
	neg := v < 0
	n := int64(v + 0.5)
	if neg {
		n = int64(-v + 0.5)
	}
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-Rp " + b.String()
	}
	return "Rp " + b.String()
}

func minus(v float64) string {
	if v == 0 {
		return rp(0)
	}
	return "-" + rp(v)
}

func hoursLabel(min float64) string {
	m := int(min + 0.5)
	if m%60 == 0 {
		return fmt.Sprintf("%dj", m/60)
	}
	return fmt.Sprintf("%dj %dm", m/60, m%60)
}

// footerMarker is where sendDailyReport inserts the backup-attachment note.
const footerMarker = "<!--footer-->"

func (h *Handler) buildDailyReport(day string) (string, string, error) {
	r, err := h.loadDailyReport(day)
	if err != nil {
		return "", "", err
	}
	esc := html.EscapeString
	var b strings.Builder
	row := func(label, value string, bold bool) {
		w := "normal"
		if bold {
			w = "bold"
		}
		fmt.Fprintf(&b, `<tr><td style="padding:4px 0;color:#555">%s</td><td style="padding:4px 0;text-align:right;font-weight:%s">%s</td></tr>`, label, w, value)
	}
	section := func(title string) {
		fmt.Fprintf(&b, `<h3 style="margin:22px 0 6px;font-size:14px;color:#111;border-bottom:1px solid #eee;padding-bottom:4px">%s</h3>`, title)
	}

	b.WriteString(`<div style="font-family:-apple-system,Segoe UI,Roboto,Arial,sans-serif;max-width:560px;margin:0 auto;color:#222;font-size:14px">`)
	fmt.Fprintf(&b, `<h2 style="margin:0 0 2px;font-size:18px">Laporan Harian Room 9</h2><p style="margin:0;color:#777">%s</p><p style="margin:2px 0 0;color:#aaa;font-size:12px">%s – %s</p>`,
		idDate(r.Day), r.Day.Format("02/01 15:04"), r.Day.AddDate(0, 0, 1).Format("02/01 15:04"))

	fmt.Fprintf(&b, `<p style="margin:18px 0 4px;color:#777;font-size:12px">TOTAL PENDAPATAN</p><p style="margin:0;font-size:26px;font-weight:bold">%s</p>`, rp(r.Total()))
	fmt.Fprintf(&b, `<p style="margin:2px 0 0;color:#777">%d transaksi meja · %d walk-in</p>`, r.TableCount, r.WalkinCount)

	section("Ringkasan")
	b.WriteString(`<table style="width:100%;border-collapse:collapse">`)
	row("Meja", rp(r.TableRevenue), false)
	row("F&amp;B (meja + walk-in)", rp(r.Fnb()), false)
	row("Retail (aksesoris &amp; barang)", rp(r.Retail), false)
	row("Modal F&amp;B &amp; retail", minus(r.Cost), false)
	row("Pendapatan bersih", rp(r.Total()-r.Cost), true)
	row("Pengeluaran", minus(r.Expenses), false)
	row("Sisa setelah pengeluaran", rp(r.Total()-r.Cost-r.Expenses), true)
	b.WriteString(`</table>`)

	section("Metode pembayaran")
	b.WriteString(`<table style="width:100%;border-collapse:collapse">`)
	for _, m := range []struct{ key, label string }{{"cash", "Cash"}, {"qris", "QRIS"}, {"transfer", "Transfer"}} {
		row(m.label, rp(r.Methods[m.key]), false)
	}
	b.WriteString(`</table>`)

	if len(r.Tables) > 0 {
		section("Per meja")
		b.WriteString(`<table style="width:100%;border-collapse:collapse"><tr style="color:#999;font-size:12px"><td>Meja</td><td style="text-align:right">Sesi</td><td style="text-align:right">Jam</td><td style="text-align:right">Pendapatan</td></tr>`)
		for _, t := range r.Tables {
			fmt.Fprintf(&b, `<tr><td style="padding:3px 0">%s</td><td style="text-align:right">%d</td><td style="text-align:right">%s</td><td style="text-align:right">%s</td></tr>`,
				esc(t.Name), t.Sessions, hoursLabel(t.Minutes), rp(t.Revenue))
		}
		b.WriteString(`</table>`)
	}

	if len(r.Items) > 0 {
		section("F&amp;B terlaris")
		b.WriteString(`<table style="width:100%;border-collapse:collapse">`)
		for i, it := range r.Items {
			if i == 8 {
				fmt.Fprintf(&b, `<tr><td style="padding:3px 0;color:#999" colspan="3">+ %d menu lainnya</td></tr>`, len(r.Items)-8)
				break
			}
			fmt.Fprintf(&b, `<tr><td style="padding:3px 0">%s</td><td style="text-align:right">%d×</td><td style="text-align:right">%s</td></tr>`, esc(it.Name), it.Qty, rp(it.Revenue))
		}
		b.WriteString(`</table>`)
	}

	if len(r.RetailItems) > 0 {
		section("Retail terjual")
		b.WriteString(`<table style="width:100%;border-collapse:collapse">`)
		for _, it := range r.RetailItems {
			fmt.Fprintf(&b, `<tr><td style="padding:3px 0">%s</td><td style="text-align:right">%d×</td><td style="text-align:right">%s</td></tr>`, esc(it.Name), it.Qty, rp(it.Revenue))
		}
		b.WriteString(`</table>`)
	}

	if len(r.ExpenseRows) > 0 {
		section("Pengeluaran")
		b.WriteString(`<table style="width:100%;border-collapse:collapse">`)
		for _, e := range r.ExpenseRows {
			label := esc(e.Category)
			if e.Description != "" {
				label += ` <span style="color:#999">· ` + esc(e.Description) + `</span>`
			}
			row(label, rp(e.Amount), false)
		}
		b.WriteString(`</table>`)
	}

	section(fmt.Sprintf("Target bulan %s (s/d tanggal %d)", idMonths[r.Day.Month()], r.Day.Day()))
	b.WriteString(`<table style="width:100%;border-collapse:collapse">`)
	row("Pendapatan meja", rp(r.MonthTable), false)
	row("F&amp;B", rp(r.MonthFnb), false)
	if r.MonthRetail > 0 {
		row(`Retail <span style="color:#999">(tidak dihitung ke target)</span>`, rp(r.MonthRetail), false)
	}
	achieved := true
	for i, t := range r.Targets {
		ok := achieved && r.MonthTable >= t.Table && r.MonthFnb >= t.Fnb
		achieved = ok
		goal := rp(t.Table) + " meja"
		if t.Fnb > 0 {
			goal += " + " + rp(t.Fnb) + " F&amp;B"
		}
		status := fmt.Sprintf(`<span style="color:#999">%d%%</span>`, int(min(r.MonthTable/t.Table, 1)*100))
		if ok {
			status = `<span style="color:#16a34a">✓ tercapai</span>`
		}
		row(fmt.Sprintf("Target %d <span style=\"color:#999\">(%s)</span>", i+1, goal), status, false)
	}
	b.WriteString(`</table>`)

	var notes []string
	if r.ManualCount > 0 {
		notes = append(notes, fmt.Sprintf("%d transaksi meja diinput manual.", r.ManualCount))
	}
	if r.StillRunning > 0 {
		notes = append(notes, fmt.Sprintf("%d meja masih berjalan saat laporan dikirim (belum masuk laporan).", r.StillRunning))
	}
	if len(notes) > 0 {
		fmt.Fprintf(&b, `<p style="margin:20px 0 0;color:#777;font-size:12px">%s</p>`, strings.Join(notes, "<br>"))
	}
	b.WriteString(footerMarker + `<p style="margin:20px 0 0;color:#aaa;font-size:11px">Dikirim otomatis oleh Room 9 POS. Satu hari = 06:00 sampai 06:00 besoknya; transaksi meja dihitung saat sesi selesai.</p></div>`)

	subject := fmt.Sprintf("Room 9 — %s — %s", idDate(r.Day), rp(r.Total()))
	return subject, b.String(), nil
}

// ── Brevo (HTTPS email API) ──────────────────────────────────────────────────

func sendBrevo(cfg mailConfig, subject, htmlBody string, files []mailAttachment) error {
	type addr struct {
		Email string `json:"email"`
		Name  string `json:"name,omitempty"`
	}
	type attachment struct {
		Content string `json:"content"` // base64
		Name    string `json:"name"`
	}
	payload := struct {
		Sender      addr         `json:"sender"`
		To          []addr       `json:"to"`
		Subject     string       `json:"subject"`
		HTMLContent string       `json:"htmlContent"`
		Attachment  []attachment `json:"attachment,omitempty"`
	}{Sender: addr{cfg.User, "Room 9 POS"}, Subject: subject, HTMLContent: htmlBody}
	for _, f := range files {
		payload.Attachment = append(payload.Attachment, attachment{base64.StdEncoding.EncodeToString(f.Data), f.Name})
	}
	for _, t := range cfg.To {
		payload.To = append(payload.To, addr{Email: t})
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, cfg.BrevoURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("api-key", cfg.BrevoKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("tidak bisa terhubung ke Brevo: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		var e struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		json.Unmarshal(raw, &e)
		msg := e.Message
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return fmt.Errorf("Brevo menolak API key — cek BREVO_API_KEY (%s)", msg)
		}
		return fmt.Errorf("Brevo error %d: %s (pastikan %s sudah diverifikasi sebagai sender di Brevo)", resp.StatusCode, msg, cfg.User)
	}
	return nil
}

// ── SMTP ─────────────────────────────────────────────────────────────────────

func sendMail(cfg mailConfig, subject, htmlBody string, files []mailAttachment) error {
	var msg strings.Builder
	fmt.Fprintf(&msg, "From: Room 9 POS <%s>\r\n", cfg.User)
	fmt.Fprintf(&msg, "To: %s\r\n", strings.Join(cfg.To, ", "))
	fmt.Fprintf(&msg, "Subject: =?UTF-8?B?%s?=\r\n", b64(subject))
	fmt.Fprintf(&msg, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	writeB64 := func(data []byte) {
		enc := base64.StdEncoding.EncodeToString(data)
		for len(enc) > 76 {
			msg.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		msg.WriteString(enc + "\r\n")
	}
	boundary := fmt.Sprintf("room9-%d", time.Now().UnixNano())
	msg.WriteString("MIME-Version: 1.0\r\n")
	if len(files) > 0 {
		fmt.Fprintf(&msg, "Content-Type: multipart/mixed; boundary=%q\r\n\r\n--%s\r\n", boundary, boundary)
	}
	msg.WriteString("Content-Type: text/html; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	writeB64([]byte(htmlBody))
	for _, f := range files {
		fmt.Fprintf(&msg, "--%s\r\nContent-Type: application/zip; name=%q\r\nContent-Transfer-Encoding: base64\r\nContent-Disposition: attachment; filename=%q\r\n\r\n", boundary, f.Name, f.Name)
		writeB64(f.Data)
	}
	if len(files) > 0 {
		fmt.Fprintf(&msg, "--%s--\r\n", boundary)
	}

	addr := net.JoinHostPort(cfg.Host, cfg.Port)
	auth := smtp.PlainAuth("", cfg.User, cfg.Pass, cfg.Host)
	// Fail fast instead of hanging when the host blocks SMTP (e.g. Railway Hobby).
	conn, err := net.DialTimeout("tcp", addr, 15*time.Second)
	if err != nil {
		return fmt.Errorf("tidak bisa terhubung ke %s (%v) — server mungkin memblokir SMTP", addr, err)
	}
	if cfg.Port == "465" {
		conn = tls.Client(conn, &tls.Config{ServerName: cfg.Host})
	}
	conn.SetDeadline(time.Now().Add(60 * time.Second))
	c, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: cfg.Host}); err != nil {
			return err
		}
	}
	if err := c.Auth(auth); err != nil {
		return fmt.Errorf("login gagal — cek SMTP_EMAIL dan app password (%v)", err)
	}
	if err := c.Mail(cfg.User); err != nil {
		return err
	}
	for _, to := range cfg.To {
		if err := c.Rcpt(to); err != nil {
			return fmt.Errorf("penerima %s ditolak: %v", to, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(msg.String())); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
