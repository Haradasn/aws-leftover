package scan

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cfntypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	logtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	ekstypes "github.com/aws/aws-sdk-go-v2/service/eks/types"
	elb "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancing"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancing/types"
	elbv2 "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbv2types "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/aws/smithy-go"
)

func tag(name string) []ec2types.Tag {
	return []ec2types.Tag{{Key: aws.String("Name"), Value: aws.String(name)}}
}

// tokyo is a region full of typical leftovers from a hands-on session.
func tokyo() Clients {
	return Clients{
		EC2: &fakeEC2{
			instances: ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{Instances: []ec2types.Instance{
				{InstanceId: aws.String("i-running"), InstanceType: "t3.micro", State: &ec2types.InstanceState{Name: "running"}, Tags: tag("web")},
				{InstanceId: aws.String("i-stopped"), InstanceType: "m5.large", State: &ec2types.InstanceState{Name: "stopped"}},
				{InstanceId: aws.String("i-exotic"), InstanceType: "u-6tb1.metal", State: &ec2types.InstanceState{Name: "running"}},
			}}}},
			volumes: ec2.DescribeVolumesOutput{Volumes: []ec2types.Volume{
				{VolumeId: aws.String("vol-free"), VolumeType: "gp3", Size: aws.Int32(100), State: ec2types.VolumeStateAvailable},
				{VolumeId: aws.String("vol-used"), VolumeType: "gp2", Size: aws.Int32(8), State: ec2types.VolumeStateInUse,
					Attachments: []ec2types.VolumeAttachment{{InstanceId: aws.String("i-running")}}},
			}},
			snapshots: ec2.DescribeSnapshotsOutput{Snapshots: []ec2types.Snapshot{
				{SnapshotId: aws.String("snap-1"), VolumeSize: aws.Int32(20), Description: aws.String("before upgrade")},
			}},
			addresses: ec2.DescribeAddressesOutput{Addresses: []ec2types.Address{
				{AllocationId: aws.String("eipalloc-1"), PublicIp: aws.String("203.0.113.10")},
			}},
			nats: ec2.DescribeNatGatewaysOutput{NatGateways: []ec2types.NatGateway{
				{NatGatewayId: aws.String("nat-1"), State: "available", VpcId: aws.String("vpc-1")},
			}},
			endpoints: ec2.DescribeVpcEndpointsOutput{VpcEndpoints: []ec2types.VpcEndpoint{
				{VpcEndpointId: aws.String("vpce-s3"), VpcEndpointType: ec2types.VpcEndpointTypeGateway, State: "available"},
				{VpcEndpointId: aws.String("vpce-ssm"), VpcEndpointType: ec2types.VpcEndpointTypeInterface, State: "available",
					ServiceName: aws.String("com.amazonaws.ap-northeast-1.ssm"), SubnetIds: []string{"a", "b"}},
				{VpcEndpointId: aws.String("vpce-gone"), VpcEndpointType: ec2types.VpcEndpointTypeInterface, State: "deleted"},
			}},
		},
		ELBv2: &fakeELBv2{out: elbv2.DescribeLoadBalancersOutput{LoadBalancers: []elbv2types.LoadBalancer{
			{LoadBalancerArn: aws.String("arn:aws:elasticloadbalancing:ap-northeast-1:111122223333:loadbalancer/app/demo/abc"),
				LoadBalancerName: aws.String("demo"), Type: "application", State: &elbv2types.LoadBalancerState{Code: "active"}},
		}}},
		ELB: &fakeELB{out: elb.DescribeLoadBalancersOutput{LoadBalancerDescriptions: []elbtypes.LoadBalancerDescription{
			{LoadBalancerName: aws.String("old-clb")},
		}}},
		RDS: &fakeRDS{out: rds.DescribeDBInstancesOutput{DBInstances: []rdstypes.DBInstance{
			{DBInstanceIdentifier: aws.String("db-run"), DBInstanceClass: aws.String("db.t3.micro"), Engine: aws.String("mysql"),
				DBInstanceStatus: aws.String("available"), AllocatedStorage: aws.Int32(20), MultiAZ: aws.Bool(false)},
			{DBInstanceIdentifier: aws.String("db-stop"), DBInstanceClass: aws.String("db.t3.micro"), Engine: aws.String("postgres"),
				DBInstanceStatus: aws.String("stopped"), AllocatedStorage: aws.Int32(100), MultiAZ: aws.Bool(false)},
		}}},
		EKS: &fakeEKS{
			list: eks.ListClustersOutput{Clusters: []string{"lab"}},
			clusters: map[string]eks.DescribeClusterOutput{"lab": {Cluster: &ekstypes.Cluster{
				Name: aws.String("lab"), Status: "ACTIVE", Version: aws.String("1.31")}}},
		},
		Logs: &fakeLogs{out: cloudwatchlogs.DescribeLogGroupsOutput{LogGroups: []logtypes.LogGroup{
			{LogGroupName: aws.String("/aws/lambda/big"), StoredBytes: aws.Int64(10 << 30)},
			{LogGroupName: aws.String("/aws/lambda/empty"), StoredBytes: aws.Int64(0)},
		}}},
		CFN: &fakeCFN{out: cloudformation.DescribeStacksOutput{Stacks: []cfntypes.Stack{
			{StackName: aws.String("handson"), StackStatus: cfntypes.StackStatusCreateComplete},
			{StackName: aws.String("handson-nested"), StackStatus: cfntypes.StackStatusCreateComplete, ParentId: aws.String("x")},
		}}},
	}
}

func find(t *testing.T, r *Report, id string) Finding {
	t.Helper()
	for _, f := range r.Findings {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("finding %q not in report", id)
	return Finding{}
}

func has(r *Report, id string) bool {
	for _, f := range r.Findings {
		if f.ID == id {
			return true
		}
	}
	return false
}

func TestRunFindsLeftoversAndSortsByCost(t *testing.T) {
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	f := fakeFactory{"ap-northeast-1": tokyo()}
	rep, err := Run(context.Background(), f, Options{
		Regions: []string{"ap-northeast-1"}, Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Errors) != 0 {
		t.Fatalf("unexpected errors: %+v", rep.Errors)
	}
	want := map[string]float64{
		"lab":     73,
		"nat-1":   32.85,
		"db-run":  14.71, // 0.017*730 + 20*0.115
		"old-clb": 18.25,
		"arn:aws:elasticloadbalancing:ap-northeast-1:111122223333:loadbalancer/app/demo/abc": 16.43,
		"vpce-ssm":        14.6,
		"db-stop":         11.5,
		"i-running":       7.59,
		"vol-free":        8,
		"eipalloc-1":      3.65,
		"/aws/lambda/big": 0.3,
		"snap-1":          1,
		"vol-used":        0.8,
		"i-stopped":       0,
		"handson":         0,
	}
	for id, usd := range want {
		f := find(t, rep, id)
		if f.MonthlyUSD != usd {
			t.Errorf("%s: monthly = %v, want %v", id, f.MonthlyUSD, usd)
		}
	}
	for _, id := range []string{"vpce-s3", "vpce-gone", "/aws/lambda/empty", "handson-nested"} {
		if has(rep, id) {
			t.Errorf("%s should not be listed", id)
		}
	}
	exotic := find(t, rep, "i-exotic")
	if exotic.PriceKnown {
		t.Error("u-6tb1.metal should be unpriced")
	}
	if rep.UnpricedCount != 1 {
		t.Errorf("UnpricedCount = %d", rep.UnpricedCount)
	}
	if find(t, rep, "vol-free").Note != "not attached to any instance" {
		t.Error("unattached volume note missing")
	}
	if find(t, rep, "i-running").Name != "web" {
		t.Error("Name tag not used")
	}

	// Order: priced descending, then unpriced, then free.
	if rep.Findings[0].ID != "lab" || rep.Findings[1].ID != "nat-1" {
		t.Errorf("unexpected top findings: %s, %s", rep.Findings[0].ID, rep.Findings[1].ID)
	}
	var seenUnpriced, seenFree bool
	for i := 1; i < len(rep.Findings); i++ {
		a, b := rep.Findings[i-1], rep.Findings[i]
		if a.MonthlyUSD > 0 && b.MonthlyUSD > 0 && a.MonthlyUSD < b.MonthlyUSD {
			t.Errorf("not sorted: %s (%v) before %s (%v)", a.ID, a.MonthlyUSD, b.ID, b.MonthlyUSD)
		}
		if !b.PriceKnown {
			seenUnpriced = true
			if seenFree {
				t.Error("unpriced finding after a free one")
			}
		}
		if b.PriceKnown && b.MonthlyUSD == 0 {
			seenFree = true
		}
	}
	if !seenUnpriced || !seenFree {
		t.Error("expected both unpriced and free findings")
	}

	var sum float64
	for _, f := range rep.Findings {
		sum += f.MonthlyUSD
	}
	if diff := sum - rep.TotalMonthlyUSD; diff > 0.01 || diff < -0.01 {
		t.Errorf("total %v != sum %v", rep.TotalMonthlyUSD, sum)
	}
	if rep.ByService["ec2"] == 0 || rep.ByService["eks"] != 73 {
		t.Errorf("ByService = %v", rep.ByService)
	}
	if !rep.GeneratedAt.Equal(now) {
		t.Errorf("GeneratedAt = %v", rep.GeneratedAt)
	}
	ec2c := f["ap-northeast-1"].EC2.(*fakeEC2)
	if strings.Contains(strings.Join(ec2c.gotInstanceFilters, ","), "terminated") {
		t.Error("terminated instances should be filtered out")
	}
}

func TestRunFilters(t *testing.T) {
	f := fakeFactory{"ap-northeast-1": tokyo()}
	rep, err := Run(context.Background(), f, Options{
		Regions: []string{"ap-northeast-1"}, MinMonthlyUSD: 10, HideFree: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, fd := range rep.Findings {
		if fd.PriceKnown && fd.MonthlyUSD < 10 {
			t.Errorf("%s ($%v) should be filtered", fd.ID, fd.MonthlyUSD)
		}
	}
	if !has(rep, "i-exotic") {
		t.Error("unpriced findings must survive the min-usd filter")
	}

	rep, err = Run(context.Background(), f, Options{Regions: []string{"ap-northeast-1"}, Checks: []string{"nat-gateways"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Findings) != 1 || rep.Findings[0].ID != "nat-1" {
		t.Errorf("checks filter: got %+v", rep.Findings)
	}

	if _, err := Run(context.Background(), f, Options{Regions: []string{"x"}, Checks: []string{"nope"}}); err == nil ||
		!strings.Contains(err.Error(), "nope") {
		t.Errorf("unknown check error = %v", err)
	}
}

func TestRunDiscoversRegionsAndKeepsGoingOnErrors(t *testing.T) {
	denied := &smithy.GenericAPIError{Code: "AccessDenied", Message: "not allowed"}
	home := emptyClients()
	home.EC2 = &fakeEC2{regions: ec2.DescribeRegionsOutput{Regions: []ec2types.Region{
		{RegionName: aws.String("us-east-1")}, {RegionName: aws.String("ap-northeast-1")},
	}}}
	tk := tokyo()
	tk.RDS = &fakeRDS{err: denied}
	f := fakeFactory{"us-east-1": home, "ap-northeast-1": tk}

	rep, err := Run(context.Background(), f, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(rep.Regions, ",") != "ap-northeast-1,us-east-1" {
		t.Errorf("regions = %v", rep.Regions)
	}
	if len(rep.Errors) != 1 || rep.Errors[0].Check != "rds" || !strings.HasPrefix(rep.Errors[0].Error, "AccessDenied") {
		t.Errorf("errors = %+v", rep.Errors)
	}
	if !has(rep, "nat-1") || has(rep, "db-run") {
		t.Error("other checks should still report; failed check should not")
	}
}

func TestRunCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, fakeFactory{}, Options{Regions: []string{"a", "b"}}); err == nil {
		t.Fatal("expected context error")
	}
}

// TestInterfacesAreReadOnly makes sure the only AWS calls this tool can make
// are reads. Adding a write method to an interface fails this test.
func TestInterfacesAreReadOnly(t *testing.T) {
	ifaces := []reflect.Type{
		reflect.TypeFor[EC2API](), reflect.TypeFor[ELBv2API](), reflect.TypeFor[ELBAPI](),
		reflect.TypeFor[RDSAPI](), reflect.TypeFor[EKSAPI](), reflect.TypeFor[LogsAPI](), reflect.TypeFor[CFNAPI](),
		reflect.TypeFor[S3API](), reflect.TypeFor[CloudWatchAPI](), reflect.TypeFor[ECRAPI](), reflect.TypeFor[DynamoDBAPI](),
		reflect.TypeFor[SecretsAPI](), reflect.TypeFor[KMSAPI](), reflect.TypeFor[AgentCoreAPI](),
		reflect.TypeFor[SageMakerAPI](), reflect.TypeFor[OpenSearchAPI](), reflect.TypeFor[AOSSAPI](),
	}
	for _, it := range ifaces {
		for i := 0; i < it.NumMethod(); i++ {
			name := it.Method(i).Name
			if !strings.HasPrefix(name, "Describe") && !strings.HasPrefix(name, "List") && !strings.HasPrefix(name, "Get") {
				t.Errorf("%s.%s is not a read-only call", it.Name(), name)
			}
		}
	}
	ct := reflect.TypeFor[Clients]()
	ifaceFields := 0
	for i := 0; i < ct.NumField(); i++ {
		if ct.Field(i).Type.Kind() == reflect.Interface {
			ifaceFields++
		}
	}
	if ifaceFields != len(ifaces) {
		t.Errorf("Clients has %d interface fields but %d interfaces are checked", ifaceFields, len(ifaces))
	}
}

// TestNoWriteCallsInSource is a second guard: no non-test Go file in the
// module calls an AWS-style mutating API, even through a concrete client.
func TestNoWriteCallsInSource(t *testing.T) {
	bad := []string{"Delete", "Terminate", "Stop", "Start", "Modify", "Create", "Put", "Update",
		"Release", "Associate", "Disassociate", "Attach", "Detach", "Reboot", "Revoke", "Authorize",
		"Deregister", "Cancel", "Reject", "Accept", "Enable", "Disable", "Restore", "Copy"}
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			for _, b := range bad {
				if strings.HasPrefix(sel.Sel.Name, b) {
					t.Errorf("%s calls %s", path, sel.Sel.Name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
