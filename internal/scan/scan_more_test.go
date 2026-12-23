package scan

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	agentcore "github.com/aws/aws-sdk-go-v2/service/bedrockagentcorecontrol"
	actypes "github.com/aws/aws-sdk-go-v2/service/bedrockagentcorecontrol/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	kmstypes "github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/aws/aws-sdk-go-v2/service/opensearch"
	ostypes "github.com/aws/aws-sdk-go-v2/service/opensearch/types"
	"github.com/aws/aws-sdk-go-v2/service/opensearchserverless"
	aosstypes "github.com/aws/aws-sdk-go-v2/service/opensearchserverless/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/sagemaker"
	smtypes "github.com/aws/aws-sdk-go-v2/service/sagemaker/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smgrtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

// virginia holds one of each resource handled by the newer checks.
func virginia() (Clients, *fakeS3, *fakeAgentCore) {
	s3c := &fakeS3{out: s3.ListBucketsOutput{Buckets: []s3types.Bucket{
		{Name: aws.String("big-bucket")}, {Name: aws.String("new-bucket")},
	}}}
	ac := &fakeAgentCore{
		runtimes: agentcore.ListAgentRuntimesOutput{AgentRuntimes: []actypes.AgentRuntime{
			{AgentRuntimeId: aws.String("rt-1"), AgentRuntimeName: aws.String("demo_agent"), Status: "READY"}}},
		gateways: agentcore.ListGatewaysOutput{Items: []actypes.GatewaySummary{
			{GatewayId: aws.String("gw-1"), Name: aws.String("tools"), Status: "READY"}}},
		memories: agentcore.ListMemoriesOutput{Memories: []actypes.MemorySummary{
			{Id: aws.String("mem-1"), Status: "ACTIVE"}}},
	}
	now := time.Now()
	return Clients{
		S3: s3c,
		CloudWatch: &fakeCW{byBucket: map[string]cloudwatch.GetMetricStatisticsOutput{
			"big-bucket": {Datapoints: []cwtypes.Datapoint{
				{Timestamp: aws.Time(now.Add(-48 * time.Hour)), Average: aws.Float64(50 << 30)},
				{Timestamp: aws.Time(now.Add(-24 * time.Hour)), Average: aws.Float64(100 << 30)},
			}},
		}},
		ECR: &fakeECR{
			repos: ecr.DescribeRepositoriesOutput{Repositories: []ecrtypes.Repository{{RepositoryName: aws.String("app")}}},
			images: map[string]ecr.DescribeImagesOutput{"app": {ImageDetails: []ecrtypes.ImageDetail{
				{ImageSizeInBytes: aws.Int64(3 << 30)}, {ImageSizeInBytes: aws.Int64(2 << 30)},
			}}},
		},
		DynamoDB: &fakeDDB{
			list: dynamodb.ListTablesOutput{TableNames: []string{"prov", "ondemand"}},
			tables: map[string]dynamodb.DescribeTableOutput{
				"prov": {Table: &ddbtypes.TableDescription{TableStatus: "ACTIVE", TableSizeBytes: aws.Int64(0),
					ProvisionedThroughput: &ddbtypes.ProvisionedThroughputDescription{
						ReadCapacityUnits: aws.Int64(100), WriteCapacityUnits: aws.Int64(100)}}},
				"ondemand": {Table: &ddbtypes.TableDescription{TableStatus: "ACTIVE", TableSizeBytes: aws.Int64(4 << 30),
					BillingModeSummary: &ddbtypes.BillingModeSummary{BillingMode: ddbtypes.BillingModePayPerRequest}}},
			},
		},
		Secrets: &fakeSecrets{out: secretsmanager.ListSecretsOutput{SecretList: []smgrtypes.SecretListEntry{
			{Name: aws.String("db/password")}}}},
		KMS: &fakeKMS{
			list: kms.ListKeysOutput{Keys: []kmstypes.KeyListEntry{{KeyId: aws.String("k-cust")}, {KeyId: aws.String("k-aws")}, {KeyId: aws.String("k-del")}}},
			keys: map[string]kms.DescribeKeyOutput{
				"k-cust": {KeyMetadata: &kmstypes.KeyMetadata{KeyId: aws.String("k-cust"), KeyManager: kmstypes.KeyManagerTypeCustomer, KeyState: kmstypes.KeyStateEnabled}},
				"k-aws":  {KeyMetadata: &kmstypes.KeyMetadata{KeyId: aws.String("k-aws"), KeyManager: kmstypes.KeyManagerTypeAws, KeyState: kmstypes.KeyStateEnabled}},
				"k-del":  {KeyMetadata: &kmstypes.KeyMetadata{KeyId: aws.String("k-del"), KeyManager: kmstypes.KeyManagerTypeCustomer, KeyState: kmstypes.KeyStatePendingDeletion}},
			},
		},
		AgentCore: ac,
		SageMaker: &fakeSageMaker{
			notebooks: sagemaker.ListNotebookInstancesOutput{NotebookInstances: []smtypes.NotebookInstanceSummary{
				{NotebookInstanceName: aws.String("nb-on"), InstanceType: "ml.t3.medium", NotebookInstanceStatus: smtypes.NotebookInstanceStatusInService},
				{NotebookInstanceName: aws.String("nb-off"), InstanceType: "ml.t3.medium", NotebookInstanceStatus: smtypes.NotebookInstanceStatusStopped},
			}},
			notebookDet: map[string]sagemaker.DescribeNotebookInstanceOutput{
				"nb-on": {VolumeSizeInGB: aws.Int32(5)}, "nb-off": {VolumeSizeInGB: aws.Int32(5)},
			},
			endpoints: sagemaker.ListEndpointsOutput{Endpoints: []smtypes.EndpointSummary{
				{EndpointName: aws.String("ep"), EndpointStatus: "InService"},
				{EndpointName: aws.String("ep-sls"), EndpointStatus: "InService"},
			}},
			endpointDet: map[string]sagemaker.DescribeEndpointOutput{
				"ep": {EndpointConfigName: aws.String("cfg"), ProductionVariants: []smtypes.ProductionVariantSummary{
					{VariantName: aws.String("v1"), CurrentInstanceCount: aws.Int32(2)}}},
				"ep-sls": {EndpointConfigName: aws.String("cfg-sls")},
			},
			configs: map[string]sagemaker.DescribeEndpointConfigOutput{
				"cfg": {ProductionVariants: []smtypes.ProductionVariant{
					{VariantName: aws.String("v1"), InstanceType: "ml.m5.large", InitialInstanceCount: aws.Int32(1)}}},
				"cfg-sls": {ProductionVariants: []smtypes.ProductionVariant{
					{VariantName: aws.String("v1"), ServerlessConfig: &smtypes.ProductionVariantServerlessConfig{}}}},
			},
			apps: sagemaker.ListAppsOutput{Apps: []smtypes.AppDetails{
				{AppName: aws.String("default"), DomainId: aws.String("d-1"), SpaceName: aws.String("s"), AppType: "JupyterLab",
					Status: smtypes.AppStatusInService, ResourceSpec: &smtypes.ResourceSpec{InstanceType: "ml.t3.medium"}},
				{AppName: aws.String("gone"), DomainId: aws.String("d-1"), SpaceName: aws.String("s"), Status: smtypes.AppStatusDeleted},
			}},
		},
		OpenSearch: &fakeOpenSearch{
			names: opensearch.ListDomainNamesOutput{DomainNames: []ostypes.DomainInfo{{DomainName: aws.String("search")}}},
			domains: opensearch.DescribeDomainsOutput{DomainStatusList: []ostypes.DomainStatus{{
				DomainName:    aws.String("search"),
				ClusterConfig: &ostypes.ClusterConfig{InstanceType: "t3.small.search", InstanceCount: aws.Int32(2)},
				EBSOptions:    &ostypes.EBSOptions{EBSEnabled: aws.Bool(true), VolumeSize: aws.Int32(10), VolumeType: "gp3"},
			}}},
		},
		AOSS: &fakeAOSS{out: opensearchserverless.ListCollectionsOutput{CollectionSummaries: []aosstypes.CollectionSummary{
			{Id: aws.String("col-1"), Name: aws.String("vectors"), Status: "ACTIVE"}}}},
	}, s3c, ac
}

func TestMoreChecks(t *testing.T) {
	c, s3c, ac := virginia()
	rep, err := Run(context.Background(), fakeFactory{"us-east-1": c}, Options{Regions: []string{"us-east-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Errors) > 0 {
		t.Fatalf("errors: %+v", rep.Errors)
	}
	want := map[string]float64{
		"big-bucket":  2.3,   // 100 GB (latest datapoint) * 0.023
		"new-bucket":  0,     // no metric yet
		"app":         0.5,   // 5 GB * 0.10
		"prov":        56.94, // (100*0.00013 + 100*0.00065) * 730
		"ondemand":    1,     // 4 GB * 0.25
		"db/password": 0.4,
		"k-cust":      1,
		"k-del":       0,
		"nb-on":       37.2, // 0.05*730 + 5*0.14
		"nb-off":      0.7,
		"ep":          167.9, // 0.115 * 2 instances * 730
		"ep-sls":      0,
		"search":      55.0, // 0.036*2*730 = 52.56 + 20GB*0.122 = 2.44
	}
	for id, usd := range want {
		if got := find(t, rep, id).MonthlyUSD; got != usd {
			t.Errorf("%s = %v, want %v", id, got, usd)
		}
	}
	if has(rep, "k-aws") {
		t.Error("AWS managed keys must not be listed")
	}
	if s3c.gotRegion != "us-east-1" {
		t.Errorf("ListBuckets should be filtered by region, got %q", s3c.gotRegion)
	}
	if ac.gotBrowserType != "CUSTOM" {
		t.Errorf("browsers should be filtered to CUSTOM, got %q", ac.gotBrowserType)
	}
	for _, id := range []string{"rt-1", "gw-1", "mem-1", "col-1"} {
		if f := find(t, rep, id); f.PriceKnown {
			t.Errorf("%s should be listed without a price", id)
		}
	}
	app := find(t, rep, "d-1/s/default")
	if app.MonthlyUSD != 36.5 {
		t.Errorf("studio app = %v", app.MonthlyUSD)
	}
	if has(rep, "d-1/s/gone") {
		t.Error("deleted Studio apps must not be listed")
	}
}

func TestUnavailableRegionIsSkipped(t *testing.T) {
	c := emptyClients()
	c.AgentCore = &fakeAgentCore{err: &net.DNSError{Err: "no such host", Name: "bedrock-agentcore-control.xx.amazonaws.com", IsNotFound: true}}
	rep, err := Run(context.Background(), fakeFactory{"xx-east-1": c}, Options{Regions: []string{"xx-east-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Errors) != 0 {
		t.Errorf("service-not-in-region errors should be hidden: %+v", rep.Errors)
	}
	if !unavailableInRegion(errors.New("operation error: UnknownEndpoint")) || unavailableInRegion(errors.New("AccessDenied")) {
		t.Error("unavailableInRegion misclassifies")
	}
}

func TestGlobalAndExtraChecks(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	extra := []Check{
		{Name: "my-global", Global: true, Custom: true, Run: func(_ context.Context, _ Clients, r string) ([]Finding, error) {
			mu.Lock()
			calls["g:"+r]++
			mu.Unlock()
			return []Finding{{Service: "x", Kind: "Thing", Region: "global", ID: "g1", MonthlyUSD: 5, PriceKnown: true}}, nil
		}},
		{Name: "my-regional", Custom: true, Run: func(_ context.Context, _ Clients, r string) ([]Finding, error) {
			mu.Lock()
			calls["r:"+r]++
			mu.Unlock()
			return nil, nil
		}},
	}
	rep, err := Run(context.Background(), fakeFactory{}, Options{
		Regions: []string{"a", "b"}, HomeRegion: "home", Extra: extra, Checks: []string{"my-global", "my-regional"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls["g:home"] != 1 || len(calls) != 3 || calls["r:a"] != 1 || calls["r:b"] != 1 {
		t.Errorf("calls = %v", calls)
	}
	if rep.TotalMonthlyUSD != 5 {
		t.Errorf("total = %v", rep.TotalMonthlyUSD)
	}
	if _, err := Run(context.Background(), fakeFactory{}, Options{Regions: []string{"a"},
		Extra: []Check{{Name: "s3", Run: extra[1].Run}}}); err == nil {
		t.Error("a custom check may not reuse a built-in name")
	}
}
