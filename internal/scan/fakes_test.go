package scan

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	elb "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancing"
	elbv2 "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/rds"
)

// fakeEC2 returns canned responses. A non-nil err is returned by every call.
type fakeEC2 struct {
	regions   ec2.DescribeRegionsOutput
	instances ec2.DescribeInstancesOutput
	volumes   ec2.DescribeVolumesOutput
	snapshots ec2.DescribeSnapshotsOutput
	addresses ec2.DescribeAddressesOutput
	nats      ec2.DescribeNatGatewaysOutput
	endpoints ec2.DescribeVpcEndpointsOutput
	err       error
	// gotInstanceFilters records the filter values sent to DescribeInstances.
	gotInstanceFilters []string
}

func (f *fakeEC2) DescribeRegions(context.Context, *ec2.DescribeRegionsInput, ...func(*ec2.Options)) (*ec2.DescribeRegionsOutput, error) {
	return &f.regions, f.err
}
func (f *fakeEC2) DescribeInstances(_ context.Context, in *ec2.DescribeInstancesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	for _, fl := range in.Filters {
		f.gotInstanceFilters = append(f.gotInstanceFilters, fl.Values...)
	}
	return &f.instances, f.err
}
func (f *fakeEC2) DescribeVolumes(context.Context, *ec2.DescribeVolumesInput, ...func(*ec2.Options)) (*ec2.DescribeVolumesOutput, error) {
	return &f.volumes, f.err
}
func (f *fakeEC2) DescribeSnapshots(context.Context, *ec2.DescribeSnapshotsInput, ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error) {
	return &f.snapshots, f.err
}
func (f *fakeEC2) DescribeAddresses(context.Context, *ec2.DescribeAddressesInput, ...func(*ec2.Options)) (*ec2.DescribeAddressesOutput, error) {
	return &f.addresses, f.err
}
func (f *fakeEC2) DescribeNatGateways(context.Context, *ec2.DescribeNatGatewaysInput, ...func(*ec2.Options)) (*ec2.DescribeNatGatewaysOutput, error) {
	return &f.nats, f.err
}
func (f *fakeEC2) DescribeVpcEndpoints(context.Context, *ec2.DescribeVpcEndpointsInput, ...func(*ec2.Options)) (*ec2.DescribeVpcEndpointsOutput, error) {
	return &f.endpoints, f.err
}

type fakeELBv2 struct {
	out elbv2.DescribeLoadBalancersOutput
	err error
}

func (f *fakeELBv2) DescribeLoadBalancers(context.Context, *elbv2.DescribeLoadBalancersInput, ...func(*elbv2.Options)) (*elbv2.DescribeLoadBalancersOutput, error) {
	return &f.out, f.err
}

type fakeELB struct {
	out elb.DescribeLoadBalancersOutput
	err error
}

func (f *fakeELB) DescribeLoadBalancers(context.Context, *elb.DescribeLoadBalancersInput, ...func(*elb.Options)) (*elb.DescribeLoadBalancersOutput, error) {
	return &f.out, f.err
}

type fakeRDS struct {
	out rds.DescribeDBInstancesOutput
	err error
}

func (f *fakeRDS) DescribeDBInstances(context.Context, *rds.DescribeDBInstancesInput, ...func(*rds.Options)) (*rds.DescribeDBInstancesOutput, error) {
	return &f.out, f.err
}

type fakeEKS struct {
	list     eks.ListClustersOutput
	clusters map[string]eks.DescribeClusterOutput
	err      error
}

func (f *fakeEKS) ListClusters(context.Context, *eks.ListClustersInput, ...func(*eks.Options)) (*eks.ListClustersOutput, error) {
	return &f.list, f.err
}
func (f *fakeEKS) DescribeCluster(_ context.Context, in *eks.DescribeClusterInput, _ ...func(*eks.Options)) (*eks.DescribeClusterOutput, error) {
	out := f.clusters[*in.Name]
	return &out, f.err
}

type fakeLogs struct {
	out cloudwatchlogs.DescribeLogGroupsOutput
	err error
}

func (f *fakeLogs) DescribeLogGroups(context.Context, *cloudwatchlogs.DescribeLogGroupsInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
	return &f.out, f.err
}

type fakeCFN struct {
	out cloudformation.DescribeStacksOutput
	err error
}

func (f *fakeCFN) DescribeStacks(context.Context, *cloudformation.DescribeStacksInput, ...func(*cloudformation.Options)) (*cloudformation.DescribeStacksOutput, error) {
	return &f.out, f.err
}

// emptyClients returns clients that report nothing.
func emptyClients() Clients {
	return Clients{
		EC2: &fakeEC2{}, ELBv2: &fakeELBv2{}, ELB: &fakeELB{}, RDS: &fakeRDS{},
		EKS: &fakeEKS{}, Logs: &fakeLogs{}, CFN: &fakeCFN{},
		S3: &fakeS3{}, CloudWatch: &fakeCW{}, ECR: &fakeECR{}, DynamoDB: &fakeDDB{},
		Secrets: &fakeSecrets{}, KMS: &fakeKMS{}, AgentCore: &fakeAgentCore{},
		SageMaker: &fakeSageMaker{}, OpenSearch: &fakeOpenSearch{}, AOSS: &fakeAOSS{},
	}
}

type fakeFactory map[string]Clients

func (f fakeFactory) ForRegion(r string) Clients {
	if c, ok := f[r]; ok {
		return fillEmpty(c)
	}
	return emptyClients()
}
