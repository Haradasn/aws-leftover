// Package mcpserver exposes the scanner as Model Context Protocol tools.
package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Haradasn/aws-leftover/internal/report"
	"github.com/Haradasn/aws-leftover/internal/scan"
)

// ScanFunc runs a scan. It is scan.Run bound to a client factory.
type ScanFunc func(ctx context.Context, opts scan.Options) (*scan.Report, error)

// ScanInput is the input of the scan tool.
type ScanInput struct {
	Regions       []string `json:"regions,omitempty" jsonschema:"AWS regions to scan, e.g. ap-northeast-1. Omit to scan every enabled region."`
	Checks        []string `json:"checks,omitempty" jsonschema:"Check names to run (see list_checks). Omit to run all."`
	MinMonthlyUSD float64  `json:"min_monthly_usd,omitempty" jsonschema:"Hide findings estimated below this many US dollars per month."`
	HideFree      bool     `json:"hide_free,omitempty" jsonschema:"Hide findings that cost nothing by themselves, such as stopped instances and CloudFormation stacks."`
	MaxFindings   int      `json:"max_findings,omitempty" jsonschema:"Maximum number of findings to return, most expensive first. Default 50."`
}

// ScanOutput is the structured result of the scan tool.
type ScanOutput struct {
	Summary         string             `json:"summary"`
	TotalMonthlyUSD float64            `json:"total_monthly_usd"`
	ByService       map[string]float64 `json:"by_service_monthly_usd"`
	Regions         []string           `json:"regions"`
	Findings        []scan.Finding     `json:"findings"`
	OmittedFindings int                `json:"omitted_findings"`
	Errors          []scan.ScanError   `json:"errors,omitempty"`
	Disclaimer      string             `json:"disclaimer"`
}

// CheckInfo describes one check.
type CheckInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Custom      bool   `json:"custom"`
}

// ListChecksOutput is the result of the list_checks tool.
type ListChecksOutput struct {
	Checks []CheckInfo `json:"checks"`
}

// ListChecksInput is empty.
type ListChecksInput struct{}

// New builds an MCP server whose tools only read from AWS.
func New(run ScanFunc, base scan.Options, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "aws-leftover", Version: version}, &mcp.ServerOptions{
		Instructions: "Read-only tools that list AWS resources which are probably costing money " +
			"(forgotten test resources), with rough monthly estimates. They never change or delete anything. " +
			"Present amounts as estimates and suggest checking Cost Explorer for real charges.",
	})
	open := true
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &open}

	mcp.AddTool(s, &mcp.Tool{
		Name:  "scan_aws_cost_leftovers",
		Title: "Find AWS resources that are costing money",
		Description: "Scans the AWS account (all enabled regions by default) for resources that are probably " +
			"costing money, such as running EC2 instances, NAT gateways, load balancers, unattached EBS volumes, " +
			"Elastic IPs, RDS, EKS and CloudWatch Logs, and returns them sorted by estimated monthly cost. Read-only.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ScanInput) (*mcp.CallToolResult, ScanOutput, error) {
		opts := base
		if len(in.Regions) > 0 {
			opts.Regions = in.Regions
		}
		if len(in.Checks) > 0 {
			opts.Checks = in.Checks
		}
		if in.MinMonthlyUSD > 0 {
			opts.MinMonthlyUSD = in.MinMonthlyUSD
		}
		if in.HideFree {
			opts.HideFree = true
		}
		rep, err := run(ctx, opts)
		if err != nil {
			return nil, ScanOutput{}, err
		}
		return nil, toOutput(rep, in.MaxFindings), nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_checks",
		Title:       "List the resource checks",
		Description: "Lists the checks scan_aws_cost_leftovers can run, built-in and custom (from the config file), so a subset can be requested.",
		Annotations: readOnly,
	}, func(context.Context, *mcp.CallToolRequest, ListChecksInput) (*mcp.CallToolResult, ListChecksOutput, error) {
		var out ListChecksOutput
		for _, c := range append(append([]scan.Check{}, scan.Checks...), base.Extra...) {
			out.Checks = append(out.Checks, CheckInfo{Name: c.Name, Description: c.Description, Custom: c.Custom})
		}
		return nil, out, nil
	})
	return s
}

func toOutput(rep *scan.Report, max int) ScanOutput {
	if max <= 0 {
		max = 50
	}
	fs := rep.Findings
	omitted := 0
	if len(fs) > max {
		omitted = len(fs) - max
		fs = fs[:max]
	}
	return ScanOutput{
		Summary:         report.Summary(rep),
		TotalMonthlyUSD: rep.TotalMonthlyUSD,
		ByService:       rep.ByService,
		Regions:         rep.Regions,
		Findings:        fs,
		OmittedFindings: omitted,
		Errors:          rep.Errors,
		Disclaimer:      rep.Disclaimer,
	}
}
