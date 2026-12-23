// Package scan collects AWS resources that are likely to cost money.
//
// Everything here is read-only: the AWS clients are only ever used through the
// narrow interfaces in clients.go, which contain Describe/List/Get calls only.
package scan

import "time"

// Finding is one resource that probably costs money.
type Finding struct {
	Service string `json:"service"` // e.g. "ec2", "elbv2"
	Kind    string `json:"kind"`    // e.g. "NAT Gateway"
	Region  string `json:"region"`
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	State   string `json:"state,omitempty"`
	// MonthlyUSD is a rough estimate of what the resource costs per month if
	// left as it is. Zero with PriceKnown=false means "costs money, but the
	// price is not in the built-in table".
	MonthlyUSD float64    `json:"monthly_usd"`
	PriceKnown bool       `json:"price_known"`
	Detail     string     `json:"detail,omitempty"` // instance type, size, ...
	Note       string     `json:"note,omitempty"`   // why it is listed / caveats
	CreatedAt  *time.Time `json:"created_at,omitempty"`
}

// ScanError records a check that could not run, e.g. because of missing IAM
// permissions. Scans continue past errors.
type ScanError struct {
	Region string `json:"region"`
	Check  string `json:"check"`
	Error  string `json:"error"`
}

// Report is the result of a scan.
type Report struct {
	GeneratedAt     time.Time          `json:"generated_at"`
	Regions         []string           `json:"regions"`
	TotalMonthlyUSD float64            `json:"total_monthly_usd"`
	ByService       map[string]float64 `json:"by_service_monthly_usd"`
	UnpricedCount   int                `json:"unpriced_count"`
	Findings        []Finding          `json:"findings"`
	Errors          []ScanError        `json:"errors,omitempty"`
	Disclaimer      string             `json:"disclaimer"`
}

// Disclaimer is attached to every report.
const Disclaimer = "Estimates use approximate us-east-1 on-demand list prices and 730 hours/month. " +
	"Usage-based charges (data transfer, requests, LCU, IOPS) and discounts are not included. " +
	"Check Cost Explorer for actual charges."
