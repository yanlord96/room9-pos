package handlers

import (
	"database/sql"
	"fmt"
	"strconv"

	"room9/internal/models"
)

var monthNames = []string{
	"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December",
}

func fetchSummaries(db *sql.DB, period string, year, month int, full bool) ([]models.FinancialSummary, error) {
	var query string
	var args []interface{}

	y := strconv.Itoa(year)
	m := fmt.Sprintf("%02d", month)

	// When not full: hide every 5th transaction (id % 5 == 0) → shows ~80%
	sFilter := "AND s.id % 5 != 0"
	wFilter := "AND w.id % 5 != 0"
	// Modal F&B (cost) is owner-only, so it is only computed in the full view.
	sCost, wCost := "0", "0"
	if full {
		sFilter = ""
		wFilter = ""
		sCost = "(SELECT COALESCE(SUM(o.quantity * " + unitCostSQL("o") + "), 0) FROM orders o WHERE o.session_id = s.id)"
		wCost = "(SELECT COALESCE(SUM(wi.quantity * " + unitCostSQL("wi") + "), 0) FROM walkin_order_items wi WHERE wi.order_id = w.id)"
	}

	switch period {
	case "daily":
		query = fmt.Sprintf(`
			SELECT strftime('%%d', dt, 'localtime', '-6 hours'),
			       COALESCE(SUM(tc),0), COALESCE(SUM(fc),0),
			       COALESCE(SUM(tot),0), COUNT(*), COALESCE(SUM(cost),0), COALESCE(SUM(rc),0)
			FROM (
			  SELECT ended_at AS dt, table_charge AS tc, fnb_charge - {RS} AS fc, {RS} AS rc, total_amount AS tot, %s AS cost
			  FROM sessions s WHERE s.status='completed' %s
			    AND strftime('%%Y', ended_at, 'localtime', '-6 hours') = ?
			    AND strftime('%%m', ended_at, 'localtime', '-6 hours') = ?
			  UNION ALL
			  SELECT created_at AS dt, 0 AS tc, total - {RW} AS fc, {RW} AS rc, total AS tot, %s AS cost
			  FROM walkin_orders w WHERE 1=1 %s
			  AND strftime('%%Y', created_at, 'localtime', '-6 hours') = ?
			    AND strftime('%%m', created_at, 'localtime', '-6 hours') = ?
			)
			GROUP BY 1 ORDER BY 1
		`, sCost, sFilter, wCost, wFilter)
		args = []interface{}{y, m, y, m}
	case "weekly":
		query = fmt.Sprintf(`
			SELECT 'Week ' || strftime('%%W', dt, 'localtime', '-6 hours'),
			       COALESCE(SUM(tc),0), COALESCE(SUM(fc),0),
			       COALESCE(SUM(tot),0), COUNT(*), COALESCE(SUM(cost),0), COALESCE(SUM(rc),0)
			FROM (
			  SELECT ended_at AS dt, table_charge AS tc, fnb_charge - {RS} AS fc, {RS} AS rc, total_amount AS tot, %s AS cost
			  FROM sessions s WHERE s.status='completed' %s
			    AND strftime('%%Y', ended_at, 'localtime', '-6 hours') = ?
			    AND strftime('%%m', ended_at, 'localtime', '-6 hours') = ?
			  UNION ALL
			  SELECT created_at AS dt, 0 AS tc, total - {RW} AS fc, {RW} AS rc, total AS tot, %s AS cost
			  FROM walkin_orders w WHERE 1=1 %s
			    AND strftime('%%Y', created_at, 'localtime', '-6 hours') = ?
			    AND strftime('%%m', created_at, 'localtime', '-6 hours') = ?
			)
			GROUP BY 1 ORDER BY 1
		`, sCost, sFilter, wCost, wFilter)
		args = []interface{}{y, m, y, m}
	case "monthly":
		query = fmt.Sprintf(`
			SELECT strftime('%%m', dt, 'localtime', '-6 hours'),
			       COALESCE(SUM(tc),0), COALESCE(SUM(fc),0),
			       COALESCE(SUM(tot),0), COUNT(*), COALESCE(SUM(cost),0), COALESCE(SUM(rc),0)
			FROM (
			  SELECT ended_at AS dt, table_charge AS tc, fnb_charge - {RS} AS fc, {RS} AS rc, total_amount AS tot, %s AS cost
			  FROM sessions s WHERE s.status='completed' %s
			    AND strftime('%%Y', ended_at, 'localtime', '-6 hours') = ?
			  UNION ALL
			  SELECT created_at AS dt, 0 AS tc, total - {RW} AS fc, {RW} AS rc, total AS tot, %s AS cost
			  FROM walkin_orders w WHERE 1=1 %s
			    AND strftime('%%Y', created_at, 'localtime', '-6 hours') = ?
			)
			GROUP BY 1 ORDER BY 1
		`, sCost, sFilter, wCost, wFilter)
		args = []interface{}{y, y}
	case "yearly":
		query = fmt.Sprintf(`
			SELECT strftime('%%Y', dt, 'localtime', '-6 hours'),
			       COALESCE(SUM(tc),0), COALESCE(SUM(fc),0),
			       COALESCE(SUM(tot),0), COUNT(*), COALESCE(SUM(cost),0), COALESCE(SUM(rc),0)
			FROM (
			  SELECT ended_at AS dt, table_charge AS tc, fnb_charge - {RS} AS fc, {RS} AS rc, total_amount AS tot, %s AS cost
			  FROM sessions s WHERE s.status='completed' %s
			  UNION ALL
			  SELECT created_at AS dt, 0 AS tc, total - {RW} AS fc, {RW} AS rc, total AS tot, %s AS cost
			  FROM walkin_orders w WHERE 1=1 %s
			)
			GROUP BY 1 ORDER BY 1
		`, sCost, sFilter, wCost, wFilter)
	default:
		return nil, nil
	}

	rows, err := db.Query(withRetail(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	summaries := []models.FinancialSummary{}
	for rows.Next() {
		var s models.FinancialSummary
		var raw string
		rows.Scan(&raw, &s.TableCharge, &s.FnbCharge, &s.Total, &s.Sessions, &s.Cost, &s.Retail)
		if full {
			s.Net = s.Total - s.Cost
		}
		switch period {
		case "daily":
			s.Period = raw
		case "weekly":
			s.Period = raw
		case "monthly":
			mn, _ := strconv.Atoi(raw)
			if mn >= 1 && mn <= 12 {
				s.Period = monthNames[mn-1]
			} else {
				s.Period = raw
			}
		case "yearly":
			s.Period = raw
		}
		summaries = append(summaries, s)
	}
	return summaries, nil
}
