package gpu

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// ExportFinOps serves GET /gpu/finops/export (?format=csv|json, default csv).
// It reuses the exact report build (and its RBAC/cluster checks) and wraps the
// result in a download response: UTF-8 BOM'd CSV with per-section rows, or the
// raw report JSON. Every CSV cell is neutralized against formula injection so
// a hostile pod/namespace/label name cannot execute in Excel or Sheets.
func (h *Handler) ExportFinOps(c *gin.Context) {
	cs, ok := clusterFrom(c)
	if !ok {
		return
	}
	window, threshold, currency, hourlyRate, ok := parseFinOpsParams(c)
	if !ok {
		return
	}
	format := c.DefaultQuery("format", "csv")
	if format != "csv" && format != "json" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "format must be csv or json"})
		return
	}
	// Exports intentionally serve the cached snapshot: the page the user is
	// looking at was built from it, and refresh= would re-list the cluster
	// on every download.
	report, err := BuildFinOpsWithOptions(c.Request.Context(), cs, cs.Name, FinOpsOptions{
		Window:        window,
		UtilThreshold: threshold,
		Currency:      currency,
		HourlyRate:    hourlyRate,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	base := "gpu-finops-" + exportFilename(cs.Name)
	if format == "json" {
		payload, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", base+".json"))
		c.Data(http.StatusOK, "application/json", payload)
		return
	}
	body := buildFinOpsCSV(report)
	// The BOM makes Excel decode the file as UTF-8 instead of CP1252.
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", base+".csv"))
	c.Data(http.StatusOK, "text/csv; charset=utf-8", append([]byte{0xEF, 0xBB, 0xBF}, body...))
}

// finOpsCSVHeaderBase is the shared flat schema without pricing; each section
// fills the columns it owns and leaves the rest empty.
var finOpsCSVHeaderBase = []string{
	"section", "name", "namespaces", "pod", "node", "gpu", "model", "reason",
	"requested_gpus", "pods", "share_pct", "waste_gpus", "util_avg_pct", "mem_used_mib",
}

// finOpsCSVHeader is the full cost-enabled schema: the base columns plus the
// four pricing columns that cost-disabled exports drop.
var finOpsCSVHeader = append(append([]string{}, finOpsCSVHeaderBase...),
	"estimated_hourly_cost", "estimated_monthly_cost", "estimated_monthly_waste", "currency")

// buildFinOpsCSV renders the report as one flat table with section rows:
// namespace allocation, team allocation and waste candidates. When the report
// has cost display off, both the header and every row omit the pricing
// columns and only topology, card counts, teams, utilization and
// recommendations remain.
func buildFinOpsCSV(report *FinOpsReport) []byte {
	var buf strings.Builder
	writer := csv.NewWriter(&buf)
	row := func(cells ...string) {
		escaped := make([]string, len(cells))
		for i, cell := range cells {
			escaped[i] = csvCell(cell)
		}
		_ = writer.Write(escaped)
	}

	header := finOpsCSVHeaderBase
	if report.CostEnabled {
		header = finOpsCSVHeader
	}
	row(header...)

	num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	cash := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }

	for _, ns := range report.Namespaces {
		cells := []string{"namespace", ns.Namespace, ns.Namespace, "", "", "", strings.Join(ns.Models, ";"), "",
			strconv.Itoa(ns.RequestedGPUs), strconv.Itoa(ns.Pods), num(ns.SharePct), "", "", ""}
		if report.CostEnabled {
			cells = append(cells, cash(ns.EstimatedHourlyCost), cash(ns.EstimatedMonthlyCost), "", report.Summary.Currency)
		}
		row(cells...)
	}
	for _, team := range report.Teams {
		cells := []string{"team", team.Team, strings.Join(team.Namespaces, ";"), "", "", "", "", "",
			strconv.Itoa(team.RequestedGPUs), strconv.Itoa(team.Pods), num(team.SharePct), strconv.Itoa(team.WasteGPUs), "", ""}
		if report.CostEnabled {
			cells = append(cells, cash(team.EstimatedHourlyCost), cash(team.EstimatedMonthlyCost), "", report.Summary.Currency)
		}
		row(cells...)
	}
	for _, item := range report.WasteCandidates {
		card := item.Card
		cells := []string{"waste", card.Pod, card.Namespace, card.Pod, card.Node, card.GPU, card.Model, item.Reason,
			"", "", "", "", num(card.UtilAvg), num(card.MemUsedMiB)}
		if report.CostEnabled {
			cells = append(cells, "", "", cash(item.EstimatedMonthlyWaste), report.Summary.Currency)
		}
		row(cells...)
	}
	writer.Flush()
	return []byte(buf.String())
}

// csvCell neutralizes CSV formula injection: a cell whose first character
// could start a formula (=, +, -, @, tab, CR) is prefixed with a single quote,
// which spreadsheet apps render as literal text.
func csvCell(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	}
	return value
}

// exportFilename reduces a cluster name to header-safe characters so it can
// never break (or inject into) the Content-Disposition value or the filename.
func exportFilename(cluster string) string {
	var b strings.Builder
	for _, r := range cluster {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "cluster"
	}
	return b.String()
}
