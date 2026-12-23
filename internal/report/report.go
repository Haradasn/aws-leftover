// Package report renders scan reports for people and programs.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/Haradasn/aws-leftover/internal/scan"
)

// JSON writes the report as indented JSON.
func JSON(w io.Writer, r *scan.Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

// Text writes the report as a table followed by a summary.
func Text(w io.Writer, r *scan.Report) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "USD/MONTH\tREGION\tKIND\tID\tNAME\tSTATE\tDETAIL\tNOTE")
	for _, f := range r.Findings {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			Price(f), f.Region, f.Kind, shortID(f.ID), dash(f.Name), dash(f.State), dash(f.Detail), f.Note)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(w)
	fmt.Fprint(w, Summary(r))
	return nil
}

// Summary returns a short plain-text summary of the report.
func Summary(r *scan.Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Scanned %d region(s): %d finding(s), about $%.2f/month in total.\n",
		len(r.Regions), len(r.Findings), r.TotalMonthlyUSD)
	if len(r.ByService) > 0 {
		type kv struct {
			k string
			v float64
		}
		var s []kv
		for k, v := range r.ByService {
			if v > 0 {
				s = append(s, kv{k, v})
			}
		}
		sort.Slice(s, func(i, j int) bool { return s[i].v > s[j].v })
		var parts []string
		for _, e := range s {
			parts = append(parts, fmt.Sprintf("%s $%.2f", e.k, e.v))
		}
		if len(parts) > 0 {
			fmt.Fprintf(&b, "By service: %s\n", strings.Join(parts, ", "))
		}
	}
	if r.UnpricedCount > 0 {
		fmt.Fprintf(&b, "%d finding(s) have no price estimate (marked ?), so the real total is higher.\n", r.UnpricedCount)
	}
	if len(r.Errors) > 0 {
		fmt.Fprintf(&b, "%d check(s) failed:\n", len(r.Errors))
		for _, e := range r.Errors {
			fmt.Fprintf(&b, "  %s %s: %s\n", e.Region, e.Check, e.Error)
		}
	}
	fmt.Fprintf(&b, "Note: %s\n", r.Disclaimer)
	return b.String()
}

// Price formats a finding's estimate.
func Price(f scan.Finding) string {
	if !f.PriceKnown {
		return "?"
	}
	return fmt.Sprintf("%.2f", f.MonthlyUSD)
}

// shortID trims ARNs down to their last part so the table stays readable.
func shortID(id string) string {
	if strings.HasPrefix(id, "arn:") {
		if i := strings.Index(id, "loadbalancer/"); i >= 0 {
			return id[i+len("loadbalancer/"):]
		}
	}
	return id
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
