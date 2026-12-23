package scan

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	elb "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancing"
	elbv2 "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/rds"
)

// The interfaces below are deliberately narrow. They list the only AWS API
// calls this tool makes, and every one of them is a read (Describe*/List*/Get*).
// TestInterfacesAreReadOnly enforces this.

// EC2API is the subset of the EC2 client used here.
type EC2API interface {
	DescribeRegions(ctx context.Context, in *ec2.DescribeRegionsInput, opts ...func(*ec2.Options)) (*ec2.DescribeRegionsOutput, error)
	DescribeInstances(ctx context.Context, in *ec2.DescribeInstancesInput, opts ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error)
	DescribeVolumes(ctx context.Context, in *ec2.DescribeVolumesInput, opts ...func(*ec2.Options)) (*ec2.DescribeVolumesOutput, error)
	DescribeSnapshots(ctx context.Context, in *ec2.DescribeSnapshotsInput, opts ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error)
	DescribeAddresses(ctx context.Context, in *ec2.DescribeAddressesInput, opts ...func(*ec2.Options)) (*ec2.DescribeAddressesOutput, error)
	DescribeNatGateways(ctx context.Context, in *ec2.DescribeNatGatewaysInput, opts ...func(*ec2.Options)) (*ec2.DescribeNatGatewaysOutput, error)
	DescribeVpcEndpoints(ctx context.Context, in *ec2.DescribeVpcEndpointsInput, opts ...func(*ec2.Options)) (*ec2.DescribeVpcEndpointsOutput, error)
}

// ELBv2API covers Application, Network and Gateway Load Balancers.
type ELBv2API interface {
	DescribeLoadBalancers(ctx context.Context, in *elbv2.DescribeLoadBalancersInput, opts ...func(*elbv2.Options)) (*elbv2.DescribeLoadBalancersOutput, error)
}

// ELBAPI covers Classic Load Balancers.
type ELBAPI interface {
	DescribeLoadBalancers(ctx context.Context, in *elb.DescribeLoadBalancersInput, opts ...func(*elb.Options)) (*elb.DescribeLoadBalancersOutput, error)
}

// RDSAPI is the subset of the RDS client used here.
type RDSAPI interface {
	DescribeDBInstances(ctx context.Context, in *rds.DescribeDBInstancesInput, opts ...func(*rds.Options)) (*rds.DescribeDBInstancesOutput, error)
}

// EKSAPI is the subset of the EKS client used here.
type EKSAPI interface {
	ListClusters(ctx context.Context, in *eks.ListClustersInput, opts ...func(*eks.Options)) (*eks.ListClustersOutput, error)
	DescribeCluster(ctx context.Context, in *eks.DescribeClusterInput, opts ...func(*eks.Options)) (*eks.DescribeClusterOutput, error)
}

// LogsAPI is the subset of the CloudWatch Logs client used here.
type LogsAPI interface {
	DescribeLogGroups(ctx context.Context, in *cloudwatchlogs.DescribeLogGroupsInput, opts ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error)
}

// CFNAPI is the subset of the CloudFormation client used here.
type CFNAPI interface {
	DescribeStacks(ctx context.Context, in *cloudformation.DescribeStacksInput, opts ...func(*cloudformation.Options)) (*cloudformation.DescribeStacksOutput, error)
}

// Clients bundles the per-region clients.
type Clients struct {
	EC2   EC2API
	ELBv2 ELBv2API
	ELB   ELBAPI
	RDS   RDSAPI
	EKS   EKSAPI
	Logs  LogsAPI
	CFN   CFNAPI
}

// ClientFactory returns clients for a region.
type ClientFactory interface {
	ForRegion(region string) Clients
}

// AWSFactory builds real AWS SDK clients from a shared config.
type AWSFactory struct{ Config aws.Config }

// ForRegion implements ClientFactory.
func (f AWSFactory) ForRegion(region string) Clients {
	cfg := f.Config // aws.Config is a value; only Region is changed
	cfg.Region = region
	return Clients{
		EC2:   ec2.NewFromConfig(cfg),
		ELBv2: elbv2.NewFromConfig(cfg),
		ELB:   elb.NewFromConfig(cfg),
		RDS:   rds.NewFromConfig(cfg),
		EKS:   eks.NewFromConfig(cfg),
		Logs:  cloudwatchlogs.NewFromConfig(cfg),
		CFN:   cloudformation.NewFromConfig(cfg),
	}
}
