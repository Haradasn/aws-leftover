package scan

import (
	"context"

	agentcore "github.com/aws/aws-sdk-go-v2/service/bedrockagentcorecontrol"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/opensearch"
	"github.com/aws/aws-sdk-go-v2/service/opensearchserverless"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sagemaker"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

type fakeS3 struct {
	out       s3.ListBucketsOutput
	gotRegion string
}

func (f *fakeS3) ListBuckets(_ context.Context, in *s3.ListBucketsInput, _ ...func(*s3.Options)) (*s3.ListBucketsOutput, error) {
	if in.BucketRegion != nil {
		f.gotRegion = *in.BucketRegion
	}
	return &f.out, nil
}

type fakeCW struct {
	byBucket map[string]cloudwatch.GetMetricStatisticsOutput
}

func (f *fakeCW) GetMetricStatistics(_ context.Context, in *cloudwatch.GetMetricStatisticsInput, _ ...func(*cloudwatch.Options)) (*cloudwatch.GetMetricStatisticsOutput, error) {
	for _, d := range in.Dimensions {
		if *d.Name == "BucketName" {
			out := f.byBucket[*d.Value]
			return &out, nil
		}
	}
	return &cloudwatch.GetMetricStatisticsOutput{}, nil
}

type fakeECR struct {
	repos  ecr.DescribeRepositoriesOutput
	images map[string]ecr.DescribeImagesOutput
}

func (f *fakeECR) DescribeRepositories(context.Context, *ecr.DescribeRepositoriesInput, ...func(*ecr.Options)) (*ecr.DescribeRepositoriesOutput, error) {
	return &f.repos, nil
}
func (f *fakeECR) DescribeImages(_ context.Context, in *ecr.DescribeImagesInput, _ ...func(*ecr.Options)) (*ecr.DescribeImagesOutput, error) {
	out := f.images[*in.RepositoryName]
	return &out, nil
}

type fakeDDB struct {
	list   dynamodb.ListTablesOutput
	tables map[string]dynamodb.DescribeTableOutput
}

func (f *fakeDDB) ListTables(context.Context, *dynamodb.ListTablesInput, ...func(*dynamodb.Options)) (*dynamodb.ListTablesOutput, error) {
	return &f.list, nil
}
func (f *fakeDDB) DescribeTable(_ context.Context, in *dynamodb.DescribeTableInput, _ ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error) {
	out := f.tables[*in.TableName]
	return &out, nil
}

type fakeSecrets struct {
	out secretsmanager.ListSecretsOutput
}

func (f *fakeSecrets) ListSecrets(context.Context, *secretsmanager.ListSecretsInput, ...func(*secretsmanager.Options)) (*secretsmanager.ListSecretsOutput, error) {
	return &f.out, nil
}

type fakeKMS struct {
	list kms.ListKeysOutput
	keys map[string]kms.DescribeKeyOutput
}

func (f *fakeKMS) ListKeys(context.Context, *kms.ListKeysInput, ...func(*kms.Options)) (*kms.ListKeysOutput, error) {
	return &f.list, nil
}
func (f *fakeKMS) DescribeKey(_ context.Context, in *kms.DescribeKeyInput, _ ...func(*kms.Options)) (*kms.DescribeKeyOutput, error) {
	out := f.keys[*in.KeyId]
	return &out, nil
}

type fakeAgentCore struct {
	runtimes agentcore.ListAgentRuntimesOutput
	gateways agentcore.ListGatewaysOutput
	memories agentcore.ListMemoriesOutput
	browsers agentcore.ListBrowsersOutput
	interps  agentcore.ListCodeInterpretersOutput
	err      error
	// gotBrowserType records the Type filter, which must be CUSTOM.
	gotBrowserType string
}

func (f *fakeAgentCore) ListAgentRuntimes(context.Context, *agentcore.ListAgentRuntimesInput, ...func(*agentcore.Options)) (*agentcore.ListAgentRuntimesOutput, error) {
	return &f.runtimes, f.err
}
func (f *fakeAgentCore) ListGateways(context.Context, *agentcore.ListGatewaysInput, ...func(*agentcore.Options)) (*agentcore.ListGatewaysOutput, error) {
	return &f.gateways, f.err
}
func (f *fakeAgentCore) ListMemories(context.Context, *agentcore.ListMemoriesInput, ...func(*agentcore.Options)) (*agentcore.ListMemoriesOutput, error) {
	return &f.memories, f.err
}
func (f *fakeAgentCore) ListBrowsers(_ context.Context, in *agentcore.ListBrowsersInput, _ ...func(*agentcore.Options)) (*agentcore.ListBrowsersOutput, error) {
	f.gotBrowserType = string(in.Type)
	return &f.browsers, f.err
}
func (f *fakeAgentCore) ListCodeInterpreters(context.Context, *agentcore.ListCodeInterpretersInput, ...func(*agentcore.Options)) (*agentcore.ListCodeInterpretersOutput, error) {
	return &f.interps, f.err
}

type fakeSageMaker struct {
	notebooks   sagemaker.ListNotebookInstancesOutput
	notebookDet map[string]sagemaker.DescribeNotebookInstanceOutput
	endpoints   sagemaker.ListEndpointsOutput
	endpointDet map[string]sagemaker.DescribeEndpointOutput
	configs     map[string]sagemaker.DescribeEndpointConfigOutput
	apps        sagemaker.ListAppsOutput
}

func (f *fakeSageMaker) ListNotebookInstances(context.Context, *sagemaker.ListNotebookInstancesInput, ...func(*sagemaker.Options)) (*sagemaker.ListNotebookInstancesOutput, error) {
	return &f.notebooks, nil
}
func (f *fakeSageMaker) DescribeNotebookInstance(_ context.Context, in *sagemaker.DescribeNotebookInstanceInput, _ ...func(*sagemaker.Options)) (*sagemaker.DescribeNotebookInstanceOutput, error) {
	out := f.notebookDet[*in.NotebookInstanceName]
	return &out, nil
}
func (f *fakeSageMaker) ListEndpoints(context.Context, *sagemaker.ListEndpointsInput, ...func(*sagemaker.Options)) (*sagemaker.ListEndpointsOutput, error) {
	return &f.endpoints, nil
}
func (f *fakeSageMaker) DescribeEndpoint(_ context.Context, in *sagemaker.DescribeEndpointInput, _ ...func(*sagemaker.Options)) (*sagemaker.DescribeEndpointOutput, error) {
	out := f.endpointDet[*in.EndpointName]
	return &out, nil
}
func (f *fakeSageMaker) DescribeEndpointConfig(_ context.Context, in *sagemaker.DescribeEndpointConfigInput, _ ...func(*sagemaker.Options)) (*sagemaker.DescribeEndpointConfigOutput, error) {
	out := f.configs[*in.EndpointConfigName]
	return &out, nil
}
func (f *fakeSageMaker) ListApps(context.Context, *sagemaker.ListAppsInput, ...func(*sagemaker.Options)) (*sagemaker.ListAppsOutput, error) {
	return &f.apps, nil
}

type fakeOpenSearch struct {
	names   opensearch.ListDomainNamesOutput
	domains opensearch.DescribeDomainsOutput
}

func (f *fakeOpenSearch) ListDomainNames(context.Context, *opensearch.ListDomainNamesInput, ...func(*opensearch.Options)) (*opensearch.ListDomainNamesOutput, error) {
	return &f.names, nil
}
func (f *fakeOpenSearch) DescribeDomains(context.Context, *opensearch.DescribeDomainsInput, ...func(*opensearch.Options)) (*opensearch.DescribeDomainsOutput, error) {
	return &f.domains, nil
}

type fakeAOSS struct {
	out opensearchserverless.ListCollectionsOutput
}

func (f *fakeAOSS) ListCollections(context.Context, *opensearchserverless.ListCollectionsInput, ...func(*opensearchserverless.Options)) (*opensearchserverless.ListCollectionsOutput, error) {
	return &f.out, nil
}

// fillEmpty gives every nil client an empty fake.
func fillEmpty(c Clients) Clients {
	e := emptyClients()
	if c.EC2 == nil {
		c.EC2 = e.EC2
	}
	if c.ELBv2 == nil {
		c.ELBv2 = e.ELBv2
	}
	if c.ELB == nil {
		c.ELB = e.ELB
	}
	if c.RDS == nil {
		c.RDS = e.RDS
	}
	if c.EKS == nil {
		c.EKS = e.EKS
	}
	if c.Logs == nil {
		c.Logs = e.Logs
	}
	if c.CFN == nil {
		c.CFN = e.CFN
	}
	if c.S3 == nil {
		c.S3 = &fakeS3{}
	}
	if c.CloudWatch == nil {
		c.CloudWatch = &fakeCW{}
	}
	if c.ECR == nil {
		c.ECR = &fakeECR{}
	}
	if c.DynamoDB == nil {
		c.DynamoDB = &fakeDDB{}
	}
	if c.Secrets == nil {
		c.Secrets = &fakeSecrets{}
	}
	if c.KMS == nil {
		c.KMS = &fakeKMS{}
	}
	if c.AgentCore == nil {
		c.AgentCore = &fakeAgentCore{}
	}
	if c.SageMaker == nil {
		c.SageMaker = &fakeSageMaker{}
	}
	if c.OpenSearch == nil {
		c.OpenSearch = &fakeOpenSearch{}
	}
	if c.AOSS == nil {
		c.AOSS = &fakeAOSS{}
	}
	return c
}
