package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Haradasn/aws-leftover/internal/scan"
)

func sample() *scan.Report {
	return &scan.Report{
		Regions:         []string{"ap-northeast-1", "us-east-1"},
		TotalMonthlyUSD: 49.28,
		ByService:       map[string]float64{"ec2": 32.85, "elbv2": 16.43, "cloudformation": 0},
		UnpricedCount:   1,
		Findings: []scan.Finding{
			{Service: "ec2", Kind: "NAT Gateway", Region: "ap-northeast-1", ID: "nat-1", MonthlyUSD: 32.85, PriceKnown: true},
			{Service: "elbv2", Kind: "Application Load Balancer", Region: "us-east-1",
				ID: "arn:aws:elasticloadbalancing:us-east-1:111122223333:loadbalancer/app/demo/abc", Name: "demo", MonthlyUSD: 16.43, PriceKnown: true},
			{Service: "ec2", Kind: "EC2 Instance", Region: "us-east-1", ID: "i-1", Detail: "u-6tb1.metal"},
		},
		Errors:     []scan.ScanError{{Region: "us-east-1", Check: "rds", Error: "AccessDenied: no"}},
		Disclaimer: scan.Disclaimer,
	}
}

func TestText(t *testing.T) {
	var b bytes.Buffer
	if err := Text(&b, sample()); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"USD/MONTH", "32.85", "app/demo/abc", "?", "about $49.28/month",
		"ec2 $32.85, elbv2 $16.43", "1 finding(s) have no price", "us-east-1 rds: AccessDenied",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "cloudformation $") {
		t.Error("zero-cost services should not be in the by-service line")
	}
}

func TestJSON(t *testing.T) {
	var b bytes.Buffer
	if err := JSON(&b, sample()); err != nil {
		t.Fatal(err)
	}
	var back scan.Report
	if err := json.Unmarshal(b.Bytes(), &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Findings) != 3 || back.TotalMonthlyUSD != 49.28 {
		t.Errorf("round trip lost data: %+v", back)
	}
}
