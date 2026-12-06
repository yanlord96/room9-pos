package handlers

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// Monthly worker targets. Targets 1 and 2 are met by table hours sold; target 3
// needs both its table hours AND its F&B revenue. Bonuses stack: reaching
// target 3 pays bonus 1 + bonus 2 + bonus 3. Each tier also requires the one
// before it. All thresholds and bonus amounts live in the settings table and are
// changed only with the owner password.

type targetTier struct {
	Hours float64 `json:"hours"`
	Fnb   float64 `json:"fnb"` // only used for target 3
	Bonus float64 `json:"bonus"`
}

var defaultTargets = [3]targetTier{
	{Hours: 150, Bonus: 300000},
	{Hours: 200, Bonus: 350000},
	{Hours: 250, Fnb: 5000000, Bonus: 400000},
}

func targetKey(i int, field string) string {
	return fmt.Sprintf("target%d_%s", i+1, field)
}

func (h *Handler) loadTargets() [3]targetTier {
	t := defaultTargets
	rows, err := h.db.Query(`SELECT key, value FROM settings WHERE key LIKE 'target%'`)
	if err != nil {
		return t
	}
	defer rows.Close()
	vals := map[string]float64{}
	for rows.Next() {
		var k, v string
		rows.Scan(&k, &v)
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			vals[k] = f
		}
	}
	for i := range t {
		if v, ok := vals[targetKey(i, "hours")]; ok {
			t[i].Hours = v
		}
		if v, ok := vals[targetKey(i, "bonus")]; ok {
			t[i].Bonus = v
		}
		if i == 2 {
			if v, ok := vals[targetKey(i, "fnb")]; ok {
				t[i].Fnb = v
			}
		}
	}
	return t
}

// APITargets returns the target settings and this month's progress.
func (h *Handler) APITargets(c *gin.Context) {
	now := time.Now()
	year, _ := strconv.Atoi(c.DefaultQuery("year", strconv.Itoa(now.Year())))
	month, _ := strconv.Atoi(c.DefaultQuery("month", strconv.Itoa(int(now.Month()))))
	y := fmt.Sprintf("%04d", year)
	m := fmt.Sprintf("%02d", month)

	// Table hours sold: fixed sessions count their booked duration, open sessions
	// count the real time played. Completed sessions only, by end date (local time).
	var minutes, sessionFnb, walkinFnb float64
	h.db.QueryRow(`
		SELECT COALESCE(SUM(CASE WHEN billing_type = 'fixed' THEN duration_minutes
		                    ELSE (julianday(ended_at) - julianday(started_at)) * 1440 END), 0),
		       COALESCE(SUM(fnb_charge), 0)
		FROM sessions
		WHERE status = 'completed'
		  AND strftime('%Y', ended_at, 'localtime') = ?
		  AND strftime('%m', ended_at, 'localtime') = ?
	`, y, m).Scan(&minutes, &sessionFnb)
	h.db.QueryRow(`
		SELECT COALESCE(SUM(total), 0) FROM walkin_orders
		WHERE strftime('%Y', created_at, 'localtime') = ?
		  AND strftime('%m', created_at, 'localtime') = ?
	`, y, m).Scan(&walkinFnb)

	hours := minutes / 60
	fnb := sessionFnb + walkinFnb
	targets := h.loadTargets()

	achieved := [3]bool{}
	var bonusTotal float64
	for i, t := range targets {
		ok := hours >= t.Hours
		if i == 2 {
			ok = ok && fnb >= t.Fnb
		}
		if i > 0 {
			ok = ok && achieved[i-1]
		}
		achieved[i] = ok
		if ok {
			bonusTotal += t.Bonus
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"year":        year,
		"month":       month,
		"targets":     targets,
		"hours":       hours,
		"fnb":         fnb,
		"achieved":    achieved,
		"bonus_total": bonusTotal,
	})
}

// APITargetsUpdate saves the three targets. Requires the owner password.
func (h *Handler) APITargetsUpdate(c *gin.Context) {
	var body struct {
		Password string       `json:"password"`
		Targets  []targetTier `json:"targets"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.Targets) != 3 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Exactly 3 targets required"})
		return
	}
	if body.Password != ownerPassword() {
		c.JSON(http.StatusForbidden, gin.H{"error": "Password salah"})
		return
	}
	for i, t := range body.Targets {
		if t.Hours <= 0 || t.Bonus < 0 || (i == 2 && t.Fnb < 0) {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Target %d: jam harus > 0, bonus dan F&B tidak boleh negatif", i+1)})
			return
		}
		if i > 0 && t.Hours < body.Targets[i-1].Hours {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Jam target %d tidak boleh lebih kecil dari target %d", i+1, i)})
			return
		}
	}

	tx, err := h.db.Begin()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "DB error"})
		return
	}
	upsert := `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`
	for i, t := range body.Targets {
		tx.Exec(upsert, targetKey(i, "hours"), strconv.FormatFloat(t.Hours, 'f', -1, 64))
		tx.Exec(upsert, targetKey(i, "bonus"), strconv.FormatFloat(t.Bonus, 'f', -1, 64))
		if i == 2 {
			tx.Exec(upsert, targetKey(i, "fnb"), strconv.FormatFloat(t.Fnb, 'f', -1, 64))
		}
	}
	if err := tx.Commit(); err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "DB error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"targets": h.loadTargets()})
}
