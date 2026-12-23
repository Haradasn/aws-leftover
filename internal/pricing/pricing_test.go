package pricing

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestEC2Hourly(t *testing.T) {
	cases := map[string]float64{
		"t2.micro":    0.0116,
		"t3.nano":     0.0052,
		"t3.micro":    0.0104,
		"t3.2xlarge":  0.3328,
		"m5.large":    0.096,
		"g4dn.xlarge": 0.526,
	}
	for typ, want := range cases {
		got, ok := EC2Hourly(typ)
		if !ok || !near(got, want) {
			t.Errorf("EC2Hourly(%q) = %v, %v; want %v", typ, got, ok, want)
		}
	}
	for _, typ := range []string{"x2iedn.metal", "m5.metal", "weird", ""} {
		if _, ok := EC2Hourly(typ); ok {
			t.Errorf("EC2Hourly(%q) should be unknown", typ)
		}
	}
}

func TestRDSHourly(t *testing.T) {
	got, ok := RDSHourly("db.t3.micro", false)
	if !ok || !near(got, 0.017) {
		t.Fatalf("db.t3.micro = %v %v", got, ok)
	}
	got, _ = RDSHourly("db.t3.micro", true)
	if !near(got, 0.034) {
		t.Fatalf("multi-AZ db.t3.micro = %v", got)
	}
	if _, ok := RDSHourly("db.serverless", false); ok {
		t.Fatal("db.serverless should be unknown")
	}
}

func TestEBSVolumeMonthly(t *testing.T) {
	got, ok := EBSVolumeMonthly("gp3", 100)
	if !ok || !near(got, 8) {
		t.Fatalf("gp3 100GiB = %v %v", got, ok)
	}
	if _, ok := EBSVolumeMonthly("future-type", 1); ok {
		t.Fatal("unknown type should not be priced")
	}
}

func TestMonthly(t *testing.T) {
	if got := Monthly(NATGatewayHourly); !near(got, 32.85) {
		t.Fatalf("NAT monthly = %v", got)
	}
}

func TestMorePrices(t *testing.T) {
	if p, ok := SageMakerHourly("ml.t3.medium"); !ok || !near(p, 0.05) {
		t.Errorf("ml.t3.medium = %v %v", p, ok)
	}
	if p, ok := OpenSearchHourly("t3.small.search"); !ok || !near(p, 0.036) {
		t.Errorf("t3.small.search = %v %v", p, ok)
	}
	if p, ok := OpenSearchHourly("r6g.xlarge.search"); !ok || !near(p, 0.334) {
		t.Errorf("r6g.xlarge.search = %v %v", p, ok)
	}
	if _, ok := OpenSearchHourly("im4gn.large.search"); ok {
		t.Error("unknown OpenSearch type should be unpriced")
	}
}
