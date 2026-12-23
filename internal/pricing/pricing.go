// Package pricing holds rough, offline price estimates used to rank findings.
//
// All prices are approximate us-east-1 on-demand list prices in USD. Other
// regions are usually somewhat more expensive. The numbers are only meant to
// sort leftovers by "how much is this probably costing me", not to reproduce
// the bill. Data transfer, requests, LCU/NLCU and similar usage-based charges
// are not included.
package pricing

import "strings"

// HoursPerMonth is the number of hours AWS uses for a month in its examples.
const HoursPerMonth = 730

// Monthly converts an hourly price to a monthly price.
func Monthly(hourly float64) float64 { return hourly * HoursPerMonth }

// Fixed hourly prices.
const (
	NATGatewayHourly     = 0.045  // per NAT gateway, plus data processing
	ALBHourly            = 0.0225 // plus LCU
	NLBHourly            = 0.0225 // plus NLCU
	GWLBHourly           = 0.0125 // plus GLCU
	CLBHourly            = 0.025  // classic load balancer, plus data
	EKSClusterHourly     = 0.10   // standard support control plane
	PublicIPv4Hourly     = 0.005  // every public IPv4 address, attached or not
	InterfaceEndpointAZh = 0.01   // per interface VPC endpoint per AZ
)

// Per GB-month storage prices.
const (
	SnapshotGBMonth   = 0.05 // EBS snapshot standard tier
	LogsGBMonth       = 0.03 // CloudWatch Logs archived storage
	RDSStorageGBMonth = 0.115
)

var ebsGBMonth = map[string]float64{
	"gp3":      0.08,
	"gp2":      0.10,
	"io1":      0.125,
	"io2":      0.125,
	"st1":      0.045,
	"sc1":      0.015,
	"standard": 0.05,
}

// EBSVolumeMonthly returns the monthly storage price of a volume (IOPS and
// throughput charges are ignored). ok is false for unknown volume types.
func EBSVolumeMonthly(volumeType string, sizeGiB int32) (float64, bool) {
	p, ok := ebsGBMonth[volumeType]
	if !ok {
		return 0, false
	}
	return p * float64(sizeGiB), true
}

// Hourly price of the ".large" size of each family. Other sizes are derived
// with sizeFactor, which matches how AWS prices most families.
var ec2LargeHourly = map[string]float64{
	"t2": 0.0928, "t3": 0.0832, "t3a": 0.0752, "t4g": 0.0672,
	"m5": 0.096, "m5a": 0.086, "m6i": 0.096, "m6a": 0.0864, "m6g": 0.077,
	"m7i": 0.1008, "m7g": 0.0816, "m7a": 0.11592,
	"c5": 0.085, "c5a": 0.077, "c6i": 0.085, "c6a": 0.0765, "c6g": 0.068,
	"c7i": 0.08925, "c7g": 0.0725,
	"r5": 0.126, "r6i": 0.126, "r6g": 0.1008, "r7i": 0.1323, "r7g": 0.1071,
}

// Types that do not follow the family/size rule.
var ec2Exact = map[string]float64{
	"g4dn.xlarge": 0.526, "g4dn.2xlarge": 0.752,
	"g5.xlarge": 1.006, "g5.2xlarge": 1.212,
	"g6.xlarge":  0.8048,
	"p3.2xlarge": 3.06,
}

var sizeFactor = map[string]float64{
	"nano": 1.0 / 16, "micro": 1.0 / 8, "small": 1.0 / 4, "medium": 1.0 / 2,
	"large": 1, "xlarge": 2, "2xlarge": 4, "4xlarge": 8, "8xlarge": 16,
	"12xlarge": 24, "16xlarge": 32, "24xlarge": 48, "32xlarge": 64, "48xlarge": 96,
}

// EC2Hourly estimates the Linux on-demand hourly price of an instance type.
// ok is false when the type is not in the table.
func EC2Hourly(instanceType string) (float64, bool) {
	if p, ok := ec2Exact[instanceType]; ok {
		return p, true
	}
	return familySize(instanceType, ec2LargeHourly)
}

// Hourly price of the ".large" size of each RDS family (MySQL/PostgreSQL,
// single-AZ).
var rdsLargeHourly = map[string]float64{
	"db.t3": 0.136, "db.t4g": 0.129,
	"db.m5": 0.171, "db.m6i": 0.171, "db.m6g": 0.152, "db.m7g": 0.168,
	"db.r5": 0.25, "db.r6i": 0.25, "db.r6g": 0.225, "db.r7g": 0.239,
}

// RDSHourly estimates the hourly instance price of an RDS DB instance class.
// Multi-AZ deployments cost about twice as much.
func RDSHourly(class string, multiAZ bool) (float64, bool) {
	p, ok := familySize(class, rdsLargeHourly)
	if !ok {
		return 0, false
	}
	if multiAZ {
		p *= 2
	}
	return p, true
}

func familySize(t string, table map[string]float64) (float64, bool) {
	i := strings.LastIndex(t, ".")
	if i <= 0 {
		return 0, false
	}
	base, ok := table[t[:i]]
	if !ok {
		return 0, false
	}
	f, ok := sizeFactor[t[i+1:]]
	if !ok {
		return 0, false
	}
	return base * f, true
}
