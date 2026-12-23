package scan

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockagentcorecontrol"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	elb "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancing"
	elbv2 "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/opensearch"
	"github.com/aws/aws-sdk-go-v2/service/opensearchserverless"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sagemaker"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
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

// S3API lists buckets (ListBuckets is filtered by region).
type S3API interface {
	ListBuckets(ctx context.Context, in *s3.ListBucketsInput, opts ...func(*s3.Options)) (*s3.ListBucketsOutput, error)
}

// CloudWatchAPI reads metrics, used for S3 bucket sizes.
type CloudWatchAPI interface {
	GetMetricStatistics(ctx context.Context, in *cloudwatch.GetMetricStatisticsInput, opts ...func(*cloudwatch.Options)) (*cloudwatch.GetMetricStatisticsOutput, error)
}

// ECRAPI is the subset of the ECR client used here.
type ECRAPI interface {
	DescribeRepositories(ctx context.Context, in *ecr.DescribeRepositoriesInput, opts ...func(*ecr.Options)) (*ecr.DescribeRepositoriesOutput, error)
	DescribeImages(ctx context.Context, in *ecr.DescribeImagesInput, opts ...func(*ecr.Options)) (*ecr.DescribeImagesOutput, error)
}

// DynamoDBAPI is the subset of the DynamoDB client used here.
type DynamoDBAPI interface {
	ListTables(ctx context.Context, in *dynamodb.ListTablesInput, opts ...func(*dynamodb.Options)) (*dynamodb.ListTablesOutput, error)
	DescribeTable(ctx context.Context, in *dynamodb.DescribeTableInput, opts ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error)
}

// SecretsAPI lists secrets. It never reads secret values.
type SecretsAPI interface {
	ListSecrets(ctx context.Context, in *secretsmanager.ListSecretsInput, opts ...func(*secretsmanager.Options)) (*secretsmanager.ListSecretsOutput, error)
}

// KMSAPI is the subset of the KMS client used here.
type KMSAPI interface {
	ListKeys(ctx context.Context, in *kms.ListKeysInput, opts ...func(*kms.Options)) (*kms.ListKeysOutput, error)
	DescribeKey(ctx context.Context, in *kms.DescribeKeyInput, opts ...func(*kms.Options)) (*kms.DescribeKeyOutput, error)
}

// AgentCoreAPI covers Amazon Bedrock AgentCore control plane listings.
type AgentCoreAPI interface {
	ListAgentRuntimes(ctx context.Context, in *bedrockagentcorecontrol.ListAgentRuntimesInput, opts ...func(*bedrockagentcorecontrol.Options)) (*bedrockagentcorecontrol.ListAgentRuntimesOutput, error)
	ListGateways(ctx context.Context, in *bedrockagentcorecontrol.ListGatewaysInput, opts ...func(*bedrockagentcorecontrol.Options)) (*bedrockagentcorecontrol.ListGatewaysOutput, error)
	ListMemories(ctx context.Context, in *bedrockagentcorecontrol.ListMemoriesInput, opts ...func(*bedrockagentcorecontrol.Options)) (*bedrockagentcorecontrol.ListMemoriesOutput, error)
	ListBrowsers(ctx context.Context, in *bedrockagentcorecontrol.ListBrowsersInput, opts ...func(*bedrockagentcorecontrol.Options)) (*bedrockagentcorecontrol.ListBrowsersOutput, error)
	ListCodeInterpreters(ctx context.Context, in *bedrockagentcorecontrol.ListCodeInterpretersInput, opts ...func(*bedrockagentcorecontrol.Options)) (*bedrockagentcorecontrol.ListCodeInterpretersOutput, error)
}

// SageMakerAPI is the subset of the SageMaker client used here.
type SageMakerAPI interface {
	ListNotebookInstances(ctx context.Context, in *sagemaker.ListNotebookInstancesInput, opts ...func(*sagemaker.Options)) (*sagemaker.ListNotebookInstancesOutput, error)
	DescribeNotebookInstance(ctx context.Context, in *sagemaker.DescribeNotebookInstanceInput, opts ...func(*sagemaker.Options)) (*sagemaker.DescribeNotebookInstanceOutput, error)
	ListEndpoints(ctx context.Context, in *sagemaker.ListEndpointsInput, opts ...func(*sagemaker.Options)) (*sagemaker.ListEndpointsOutput, error)
	DescribeEndpoint(ctx context.Context, in *sagemaker.DescribeEndpointInput, opts ...func(*sagemaker.Options)) (*sagemaker.DescribeEndpointOutput, error)
	DescribeEndpointConfig(ctx context.Context, in *sagemaker.DescribeEndpointConfigInput, opts ...func(*sagemaker.Options)) (*sagemaker.DescribeEndpointConfigOutput, error)
	ListApps(ctx context.Context, in *sagemaker.ListAppsInput, opts ...func(*sagemaker.Options)) (*sagemaker.ListAppsOutput, error)
}

// OpenSearchAPI is the subset of the OpenSearch Service client used here.
type OpenSearchAPI interface {
	ListDomainNames(ctx context.Context, in *opensearch.ListDomainNamesInput, opts ...func(*opensearch.Options)) (*opensearch.ListDomainNamesOutput, error)
	DescribeDomains(ctx context.Context, in *opensearch.DescribeDomainsInput, opts ...func(*opensearch.Options)) (*opensearch.DescribeDomainsOutput, error)
}

// AOSSAPI lists OpenSearch Serverless collections.
type AOSSAPI interface {
	ListCollections(ctx context.Context, in *opensearchserverless.ListCollectionsInput, opts ...func(*opensearchserverless.Options)) (*opensearchserverless.ListCollectionsOutput, error)
}

// Clients bundles the per-region clients.
type Clients struct {
	EC2        EC2API
	ELBv2      ELBv2API
	ELB        ELBAPI
	RDS        RDSAPI
	EKS        EKSAPI
	Logs       LogsAPI
	CFN        CFNAPI
	S3         S3API
	CloudWatch CloudWatchAPI
	ECR        ECRAPI
	DynamoDB   DynamoDBAPI
	Secrets    SecretsAPI
	KMS        KMSAPI
	AgentCore  AgentCoreAPI
	SageMaker  SageMakerAPI
	OpenSearch OpenSearchAPI
	AOSS       AOSSAPI

	// Generic returns an AWS SDK client for a service by name, for custom
	// checks. Custom checks may only call read operations on it; see
	// package custom for how that is enforced.
	Generic func(service string) (any, error)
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

		S3:         s3.NewFromConfig(cfg),
		CloudWatch: cloudwatch.NewFromConfig(cfg),
		ECR:        ecr.NewFromConfig(cfg),
		DynamoDB:   dynamodb.NewFromConfig(cfg),
		Secrets:    secretsmanager.NewFromConfig(cfg),
		KMS:        kms.NewFromConfig(cfg),
		AgentCore:  bedrockagentcorecontrol.NewFromConfig(cfg),
		SageMaker:  sagemaker.NewFromConfig(cfg),
		OpenSearch: opensearch.NewFromConfig(cfg),
		AOSS:       opensearchserverless.NewFromConfig(cfg),

		Generic: func(service string) (any, error) { return NewServiceClient(service, cfg) },
	}
}
