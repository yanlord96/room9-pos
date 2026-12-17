package handlers

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// Monthly worker targets. Each target needs its table revenue AND its F&B
// revenue; an F&B goal of 0 means that target has no F&B requirement. Bonuses stack: reaching
// target 3 pays bonus 1 + bonus 2 + bonus 3. Each tier also requires the one
// before it. All thresholds and bonus amounts live in the settings table and are
// changed only with the owner password.

type targetTier struct {
	Table float64 `json:"table"` // table revenue goal (Rp)
	Fnb   float64 `json:"fnb"`   // 0 = no F&B requirement
	Bonus float64 `json:"bonus"`
}

var defaultTargets = [3]targetTier{
	{Table: 35000000, Bonus: 300000},
	{Table: 42000000, Bonus: 350000},
	{Table: 49000000, Fnb: 17000000, Bonus: 400000},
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
		// New key ("table"): older "hours" settings are ignored since they measured something else.
		if v, ok := vals[targetKey(i, "table")]; ok {
			t[i].Table = v
		}
		if v, ok := vals[targetKey(i, "bonus")]; ok {
			t[i].Bonus = v
		}
		if v, ok := vals[targetKey(i, "fnb")]; ok {
			t[i].Fnb = v
		}
	}
	return t
}

// APITargets returns the target settings and this month's progress.
func (h *Handler) APITargets(c *gin.Context) {
	now := businessNow()
	year, _ := strconv.Atoi(c.DefaultQuery("year", strconv.Itoa(now.Year())))
	month, _ := strconv.Atoi(c.DefaultQuery("month", strconv.Itoa(int(now.Month()))))
	y := fmt.Sprintf("%04d", year)
	m := fmt.Sprintf("%02d", month)

	// Table revenue and F&B revenue of completed sessions, by end date (local time),
	// plus walk-in F&B. All transactions count (same as the unlocked Reports view).
	// Retail items (gloves, vapes, cues…) are left out of F&B: they don't count toward
	// the F&B goal.
	var tableRevenue, sessionFnb, walkinFnb, sessionRetail, walkinRetail float64
	h.db.QueryRow(withRetail(`
		SELECT COALESCE(SUM(table_charge), 0),
		       COALESCE(SUM(fnb_charge), 0),
		       COALESCE(SUM({RS}), 0)
		FROM sessions s
		WHERE status = 'completed'
		  AND strftime('%Y', ended_at, 'localtime', '-6 hours') = ?
		  AND strftime('%m', ended_at, 'localtime', '-6 hours') = ?
	`), y, m).Scan(&tableRevenue, &sessionFnb, &sessionRetail)
	h.db.QueryRow(withRetail(`
		SELECT COALESCE(SUM(total), 0), COALESCE(SUM({RW}), 0) FROM walkin_orders w
		WHERE strftime('%Y', created_at, 'localtime', '-6 hours') = ?
		  AND strftime('%m', created_at, 'localtime', '-6 hours') = ?
	`), y, m).Scan(&walkinFnb, &walkinRetail)

	retail := sessionRetail + walkinRetail
	fnb := sessionFnb + walkinFnb - retail
	targets := h.loadTargets()

	achieved := [3]bool{}
	var bonusTotal float64
	for i, t := range targets {
		ok := tableRevenue >= t.Table && fnb >= t.Fnb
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
		"table":       tableRevenue,
		"fnb":         fnb,
		"retail":      retail,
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
		if t.Table <= 0 || t.Bonus < 0 || t.Fnb < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Target %d: revenue meja harus > 0, bonus dan F&B tidak boleh negatif", i+1)})
			return
		}
		if i > 0 && t.Table < body.Targets[i-1].Table {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Revenue meja target %d tidak boleh lebih kecil dari target %d", i+1, i)})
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
		tx.Exec(upsert, targetKey(i, "table"), strconv.FormatFloat(t.Table, 'f', -1, 64))
		tx.Exec(upsert, targetKey(i, "bonus"), strconv.FormatFloat(t.Bonus, 'f', -1, 64))
		tx.Exec(upsert, targetKey(i, "fnb"), strconv.FormatFloat(t.Fnb, 'f', -1, 64))
	}
	if err := tx.Commit(); err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "DB error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"targets": h.loadTargets()})
}
