package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Haradasn/aws-leftover/internal/scan"
)

func connect(t *testing.T, run ScanFunc, extra ...scan.Check) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	srv := New(run, scan.Options{HomeRegion: "us-east-1", Extra: extra}, "test")
	st, ct := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test-client"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func fakeReport(n int) *scan.Report {
	r := &scan.Report{Regions: []string{"ap-northeast-1"}, ByService: map[string]float64{"ec2": 0}, Disclaimer: scan.Disclaimer}
	for i := 0; i < n; i++ {
		usd := float64(n - i)
		r.Findings = append(r.Findings, scan.Finding{
			Service: "ec2", Kind: "NAT Gateway", Region: "ap-northeast-1",
			ID: fmt.Sprintf("nat-%d", i), MonthlyUSD: usd, PriceKnown: true,
		})
		r.TotalMonthlyUSD += usd
		r.ByService["ec2"] += usd
	}
	return r
}

func TestToolsAreAnnotatedReadOnly(t *testing.T) {
	cs := connect(t, nil)
	res, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range res.Tools {
		names[tool.Name] = true
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
	if !names["scan_aws_cost_leftovers"] || !names["list_checks"] {
		t.Errorf("tools = %v", names)
	}
}

func TestScanToolPassesOptionsAndCapsFindings(t *testing.T) {
	var got scan.Options
	run := func(_ context.Context, o scan.Options) (*scan.Report, error) {
		got = o
		return fakeReport(5), nil
	}
	cs := connect(t, run)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "scan_aws_cost_leftovers",
		Arguments: map[string]any{
			"regions": []string{"ap-northeast-1"}, "min_monthly_usd": 1.5, "hide_free": true, "max_findings": 2,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("tool error: %+v", res.Content)
	}
	if strings.Join(got.Regions, ",") != "ap-northeast-1" || got.MinMonthlyUSD != 1.5 || !got.HideFree || got.HomeRegion != "us-east-1" {
		t.Errorf("options not passed through: %+v", got)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	var out ScanOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Findings) != 2 || out.OmittedFindings != 3 || out.Findings[0].ID != "nat-0" {
		t.Errorf("findings = %+v omitted=%d", out.Findings, out.OmittedFindings)
	}
	if out.TotalMonthlyUSD != 15 || !strings.Contains(out.Summary, "5 finding(s)") {
		t.Errorf("summary/total wrong: %v %q", out.TotalMonthlyUSD, out.Summary)
	}
}

func TestScanToolReportsErrors(t *testing.T) {
	cs := connect(t, func(context.Context, scan.Options) (*scan.Report, error) {
		return nil, errors.New("no credentials")
	})
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "scan_aws_cost_leftovers", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatal("expected a tool error")
	}
}

func TestListChecks(t *testing.T) {
	extra := scan.Check{Name: "my-custom", Description: "custom: x", Custom: true}
	var got scan.Options
	cs := connect(t, func(_ context.Context, o scan.Options) (*scan.Report, error) {
		got = o
		return fakeReport(0), nil
	}, extra)
	if _, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "scan_aws_cost_leftovers",
		Arguments: map[string]any{"checks": []string{"my-custom"}}}); err != nil {
		t.Fatal(err)
	}
	if len(got.Extra) != 1 || got.Extra[0].Name != "my-custom" || got.Checks[0] != "my-custom" {
		t.Errorf("custom checks not passed to the scan: %+v", got)
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_checks", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	var out ListChecksOutput
	_ = json.Unmarshal(raw, &out)
	if len(out.Checks) != len(scan.Checks)+1 || !out.Checks[len(out.Checks)-1].Custom {
		t.Errorf("got %+v", out.Checks)
	}
}
