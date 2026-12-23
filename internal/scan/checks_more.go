package scan

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	agentcore "github.com/aws/aws-sdk-go-v2/service/bedrockagentcorecontrol"
	agentcoretypes "github.com/aws/aws-sdk-go-v2/service/bedrockagentcorecontrol/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	kmstypes "github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/aws/aws-sdk-go-v2/service/opensearch"
	"github.com/aws/aws-sdk-go-v2/service/opensearchserverless"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sagemaker"
	smtypes "github.com/aws/aws-sdk-go-v2/service/sagemaker/types"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"

	"github.com/Haradasn/aws-leftover/internal/pricing"
)

const gib = float64(1 << 30)

// moreChecks are the checks added after the first release.
var moreChecks = []Check{
	{Name: "s3", Description: "S3 buckets, with Standard storage size from CloudWatch daily metrics", Run: checkS3},
	{Name: "ecr", Description: "ECR repositories and the size of the images they store", Run: checkECR},
	{Name: "dynamodb", Description: "DynamoDB tables (provisioned capacity and storage)", Run: checkDynamoDB},
	{Name: "secrets", Description: "Secrets Manager secrets (values are never read)", Run: checkSecrets},
	{Name: "kms", Description: "Customer managed KMS keys", Run: checkKMS},
	{Name: "agentcore", Description: "Bedrock AgentCore runtimes, gateways, memories, custom browsers and code interpreters", Run: checkAgentCore},
	{Name: "sagemaker", Description: "SageMaker notebook instances, endpoints and running Studio apps", Run: checkSageMaker},
	{Name: "opensearch", Description: "OpenSearch Service domains", Run: checkOpenSearch},
	{Name: "opensearch-serverless", Description: "OpenSearch Serverless collections", Run: checkAOSS},
}

func checkS3(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := s3.NewListBucketsPaginator(c.S3, &s3.ListBucketsInput{BucketRegion: aws.String(region)})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, b := range page.Buckets {
			name := aws.ToString(b.Name)
			f := Finding{
				Service: "s3", Kind: "S3 Bucket", Region: region, ID: name, Name: name,
				CreatedAt: b.CreationDate,
			}
			size, err := s3StandardBytes(ctx, c.CloudWatch, name)
			switch {
			case err != nil:
				f.Note = "size unknown: " + describeErr(err)
			case size < 0:
				f.PriceKnown = true
				f.Detail = "no size metric yet"
				f.Note = "empty, or created within the last day"
			default:
				gb := float64(size) / gib
				f.PriceKnown = true
				f.MonthlyUSD = gb * pricing.S3StandardGBMonth
				f.Detail = fmt.Sprintf("%.2f GB Standard", gb)
				f.Note = "other storage classes and requests not included"
			}
			out = append(out, f)
		}
	}
	return out, nil
}

// s3StandardBytes returns the latest daily BucketSizeBytes for Standard
// storage, or -1 when there is no datapoint.
func s3StandardBytes(ctx context.Context, cw CloudWatchAPI, bucket string) (int64, error) {
	end := time.Now().UTC()
	res, err := cw.GetMetricStatistics(ctx, &cloudwatch.GetMetricStatisticsInput{
		Namespace:  aws.String("AWS/S3"),
		MetricName: aws.String("BucketSizeBytes"),
		Dimensions: []cwtypes.Dimension{
			{Name: aws.String("BucketName"), Value: aws.String(bucket)},
			{Name: aws.String("StorageType"), Value: aws.String("StandardStorage")},
		},
		StartTime:  aws.Time(end.Add(-3 * 24 * time.Hour)),
		EndTime:    aws.Time(end),
		Period:     aws.Int32(86400),
		Statistics: []cwtypes.Statistic{cwtypes.StatisticAverage},
	})
	if err != nil {
		return 0, err
	}
	var latest *cwtypes.Datapoint
	for i := range res.Datapoints {
		d := &res.Datapoints[i]
		if latest == nil || aws.ToTime(d.Timestamp).After(aws.ToTime(latest.Timestamp)) {
			latest = d
		}
	}
	if latest == nil {
		return -1, nil
	}
	return int64(aws.ToFloat64(latest.Average)), nil
}

func checkECR(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := ecr.NewDescribeRepositoriesPaginator(c.ECR, &ecr.DescribeRepositoriesInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, r := range page.Repositories {
			name := aws.ToString(r.RepositoryName)
			var bytes int64
			images := 0
			ip := ecr.NewDescribeImagesPaginator(c.ECR, &ecr.DescribeImagesInput{RepositoryName: aws.String(name)})
			for ip.HasMorePages() {
				ipage, err := ip.NextPage(ctx)
				if err != nil {
					return out, err
				}
				for _, img := range ipage.ImageDetails {
					bytes += aws.ToInt64(img.ImageSizeInBytes)
					images++
				}
			}
			gb := float64(bytes) / gib
			out = append(out, Finding{
				Service: "ecr", Kind: "ECR Repository", Region: region, ID: name, Name: name,
				Detail:     fmt.Sprintf("%d images, %.2f GB", images, gb),
				MonthlyUSD: gb * pricing.ECRGBMonth, PriceKnown: true,
				Note:      "size counts each image in full, so shared layers make it an upper bound",
				CreatedAt: r.CreatedAt,
			})
		}
	}
	return out, nil
}

func checkDynamoDB(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := dynamodb.NewListTablesPaginator(c.DynamoDB, &dynamodb.ListTablesInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, name := range page.TableNames {
			f := Finding{Service: "dynamodb", Kind: "DynamoDB Table", Region: region, ID: name, Name: name, PriceKnown: true}
			d, err := c.DynamoDB.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: aws.String(name)})
			if err != nil {
				return out, err
			}
			t := d.Table
			if t == nil {
				continue
			}
			f.State = string(t.TableStatus)
			f.CreatedAt = t.CreationDateTime
			gb := float64(aws.ToInt64(t.TableSizeBytes)) / gib
			f.MonthlyUSD = gb * pricing.DynamoDBGBMonth
			onDemand := t.BillingModeSummary != nil && t.BillingModeSummary.BillingMode == ddbtypes.BillingModePayPerRequest
			if onDemand {
				f.Detail = fmt.Sprintf("on-demand, %.2f GB", gb)
				f.Note = "on-demand: idle tables cost only storage"
			} else if pt := t.ProvisionedThroughput; pt != nil {
				rcu, wcu := aws.ToInt64(pt.ReadCapacityUnits), aws.ToInt64(pt.WriteCapacityUnits)
				for _, g := range t.GlobalSecondaryIndexes {
					if g.ProvisionedThroughput != nil {
						rcu += aws.ToInt64(g.ProvisionedThroughput.ReadCapacityUnits)
						wcu += aws.ToInt64(g.ProvisionedThroughput.WriteCapacityUnits)
					}
				}
				f.MonthlyUSD += pricing.Monthly(float64(rcu)*pricing.DynamoDBRCUHourly + float64(wcu)*pricing.DynamoDBWCUHourly)
				f.Detail = fmt.Sprintf("provisioned %d RCU / %d WCU, %.2f GB", rcu, wcu, gb)
				f.Note = "provisioned capacity is billed even when idle; free tier not subtracted"
			}
			out = append(out, f)
		}
	}
	return out, nil
}

func checkSecrets(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := secretsmanager.NewListSecretsPaginator(c.Secrets, &secretsmanager.ListSecretsInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, s := range page.SecretList {
			f := Finding{
				Service: "secretsmanager", Kind: "Secret", Region: region,
				ID: aws.ToString(s.Name), Name: aws.ToString(s.Name),
				MonthlyUSD: pricing.SecretMonthly, PriceKnown: true,
				CreatedAt: s.CreatedDate,
			}
			if s.OwningService != nil {
				f.Note = "managed by " + aws.ToString(s.OwningService)
			}
			if s.LastAccessedDate != nil {
				f.Detail = "last accessed " + s.LastAccessedDate.Format("2006-01-02")
			} else {
				f.Detail = "never accessed"
			}
			out = append(out, f)
		}
	}
	return out, nil
}

func checkKMS(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := kms.NewListKeysPaginator(c.KMS, &kms.ListKeysInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, k := range page.Keys {
			d, err := c.KMS.DescribeKey(ctx, &kms.DescribeKeyInput{KeyId: k.KeyId})
			if err != nil {
				return out, err
			}
			m := d.KeyMetadata
			if m == nil || m.KeyManager != kmstypes.KeyManagerTypeCustomer {
				continue // AWS managed keys have no monthly fee
			}
			f := Finding{
				Service: "kms", Kind: "KMS Key", Region: region,
				ID: aws.ToString(m.KeyId), Name: truncate(aws.ToString(m.Description), 60), State: string(m.KeyState),
				Detail: string(m.KeySpec), CreatedAt: m.CreationDate, PriceKnown: true,
			}
			switch m.KeyState {
			case kmstypes.KeyStatePendingDeletion, kmstypes.KeyStatePendingReplicaDeletion:
				f.Note = "scheduled for deletion, no longer billed"
			default:
				f.MonthlyUSD = pricing.KMSKeyMonthly
				if m.KeyState == kmstypes.KeyStateDisabled {
					f.Note = "disabled keys are still billed"
				}
			}
			out = append(out, f)
		}
	}
	return out, nil
}

// AgentCore bills by usage, so its resources are listed without a fixed
// monthly estimate.
const agentCoreNote = "usage-based pricing, not estimated; check Cost Explorer"

func checkAgentCore(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	add := func(kind, id, name, state string, created *time.Time) {
		out = append(out, Finding{
			Service: "agentcore", Kind: kind, Region: region, ID: id, Name: name, State: state,
			Note: agentCoreNote, CreatedAt: created,
		})
	}
	rp := agentcore.NewListAgentRuntimesPaginator(c.AgentCore, &agentcore.ListAgentRuntimesInput{})
	for rp.HasMorePages() {
		page, err := rp.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, r := range page.AgentRuntimes {
			add("AgentCore Runtime", aws.ToString(r.AgentRuntimeId), aws.ToString(r.AgentRuntimeName), string(r.Status), nil)
		}
	}
	gp := agentcore.NewListGatewaysPaginator(c.AgentCore, &agentcore.ListGatewaysInput{})
	for gp.HasMorePages() {
		page, err := gp.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, g := range page.Items {
			add("AgentCore Gateway", aws.ToString(g.GatewayId), aws.ToString(g.Name), string(g.Status), g.CreatedAt)
		}
	}
	mp := agentcore.NewListMemoriesPaginator(c.AgentCore, &agentcore.ListMemoriesInput{})
	for mp.HasMorePages() {
		page, err := mp.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, m := range page.Memories {
			add("AgentCore Memory", aws.ToString(m.Id), aws.ToString(m.Id), string(m.Status), m.CreatedAt)
		}
	}
	bp := agentcore.NewListBrowsersPaginator(c.AgentCore, &agentcore.ListBrowsersInput{Type: agentcoretypes.ResourceTypeCustom})
	for bp.HasMorePages() {
		page, err := bp.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, b := range page.BrowserSummaries {
			add("AgentCore Browser", aws.ToString(b.BrowserId), aws.ToString(b.Name), string(b.Status), b.CreatedAt)
		}
	}
	cp := agentcore.NewListCodeInterpretersPaginator(c.AgentCore, &agentcore.ListCodeInterpretersInput{Type: agentcoretypes.ResourceTypeCustom})
	for cp.HasMorePages() {
		page, err := cp.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, ci := range page.CodeInterpreterSummaries {
			add("AgentCore Code Interpreter", aws.ToString(ci.CodeInterpreterId), aws.ToString(ci.Name), string(ci.Status), ci.CreatedAt)
		}
	}
	return out, nil
}

func checkSageMaker(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	np := sagemaker.NewListNotebookInstancesPaginator(c.SageMaker, &sagemaker.ListNotebookInstancesInput{})
	for np.HasMorePages() {
		page, err := np.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, n := range page.NotebookInstances {
			name := aws.ToString(n.NotebookInstanceName)
			status := n.NotebookInstanceStatus
			if status == smtypes.NotebookInstanceStatusDeleting {
				continue
			}
			f := Finding{
				Service: "sagemaker", Kind: "SageMaker Notebook", Region: region, ID: name, Name: name,
				State: string(status), Detail: string(n.InstanceType), CreatedAt: n.CreationTime,
			}
			storage := 0.0
			if d, err := c.SageMaker.DescribeNotebookInstance(ctx, &sagemaker.DescribeNotebookInstanceInput{NotebookInstanceName: aws.String(name)}); err == nil {
				size := aws.ToInt32(d.VolumeSizeInGB)
				storage = float64(size) * pricing.SageMakerMLStorageGBMo
				f.Detail += fmt.Sprintf(", %dGB volume", size)
			}
			if status == smtypes.NotebookInstanceStatusStopped || status == smtypes.NotebookInstanceStatusStopping {
				f.MonthlyUSD, f.PriceKnown = storage, true
				f.Note = "stopped: only its storage volume is billed"
			} else if h, ok := pricing.SageMakerHourly(string(n.InstanceType)); ok {
				f.MonthlyUSD, f.PriceKnown = pricing.Monthly(h)+storage, true
			} else {
				f.MonthlyUSD = storage
				f.Note = "instance type not in the price table"
			}
			out = append(out, f)
		}
	}

	ep := sagemaker.NewListEndpointsPaginator(c.SageMaker, &sagemaker.ListEndpointsInput{})
	for ep.HasMorePages() {
		page, err := ep.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, e := range page.Endpoints {
			name := aws.ToString(e.EndpointName)
			f := Finding{
				Service: "sagemaker", Kind: "SageMaker Endpoint", Region: region, ID: name, Name: name,
				State: string(e.EndpointStatus), CreatedAt: e.CreationTime,
			}
			total, priced, serverless := sageMakerEndpointHourly(ctx, c.SageMaker, name, &f)
			switch {
			case serverless:
				f.PriceKnown = true
				f.Note = "serverless: billed per request, idle cost is usually small"
			case priced:
				f.MonthlyUSD, f.PriceKnown = pricing.Monthly(total), true
				f.Note = "billed per instance-hour while it exists"
			default:
				f.Note = "instance type not in the price table"
			}
			out = append(out, f)
		}
	}

	ap := sagemaker.NewListAppsPaginator(c.SageMaker, &sagemaker.ListAppsInput{})
	for ap.HasMorePages() {
		page, err := ap.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, a := range page.Apps {
			if a.Status != smtypes.AppStatusInService && a.Status != smtypes.AppStatusPending {
				continue
			}
			itype := ""
			if a.ResourceSpec != nil {
				itype = string(a.ResourceSpec.InstanceType)
			}
			owner := aws.ToString(a.SpaceName)
			if owner == "" {
				owner = aws.ToString(a.UserProfileName)
			}
			f := Finding{
				Service: "sagemaker", Kind: "SageMaker Studio App", Region: region,
				ID: aws.ToString(a.DomainId) + "/" + owner + "/" + aws.ToString(a.AppName), Name: aws.ToString(a.AppName),
				State: string(a.Status), Detail: fmt.Sprintf("%s %s", a.AppType, itype), CreatedAt: a.CreationTime,
			}
			if itype == "" || itype == "system" {
				f.PriceKnown = true
				f.Note = "runs on the free system instance"
			} else if h, ok := pricing.SageMakerHourly(itype); ok {
				f.MonthlyUSD, f.PriceKnown = pricing.Monthly(h), true
				f.Note = "running Studio app; it is billed until it is stopped"
			} else {
				f.Note = "instance type not in the price table"
			}
			out = append(out, f)
		}
	}
	return out, nil
}

func sageMakerEndpointHourly(ctx context.Context, sm SageMakerAPI, name string, f *Finding) (total float64, priced, serverless bool) {
	d, err := sm.DescribeEndpoint(ctx, &sagemaker.DescribeEndpointInput{EndpointName: aws.String(name)})
	if err != nil || d.EndpointConfigName == nil {
		return 0, false, false
	}
	cfg, err := sm.DescribeEndpointConfig(ctx, &sagemaker.DescribeEndpointConfigInput{EndpointConfigName: d.EndpointConfigName})
	if err != nil {
		return 0, false, false
	}
	counts := map[string]int32{}
	for _, v := range d.ProductionVariants {
		counts[aws.ToString(v.VariantName)] = aws.ToInt32(v.CurrentInstanceCount)
	}
	priced = len(cfg.ProductionVariants) > 0
	serverless = priced
	for _, v := range cfg.ProductionVariants {
		if v.ServerlessConfig != nil {
			continue
		}
		serverless = false
		n, ok := counts[aws.ToString(v.VariantName)]
		if !ok {
			n = aws.ToInt32(v.InitialInstanceCount)
		}
		f.Detail = fmt.Sprintf("%s x%d", v.InstanceType, n)
		h, ok := pricing.SageMakerHourly(string(v.InstanceType))
		if !ok {
			priced = false
			continue
		}
		total += h * float64(n)
	}
	if serverless {
		f.Detail = "serverless"
	}
	return total, priced, serverless
}

func checkOpenSearch(ctx context.Context, c Clients, region string) ([]Finding, error) {
	names, err := c.OpenSearch.ListDomainNames(ctx, &opensearch.ListDomainNamesInput{})
	if err != nil {
		return nil, err
	}
	var all []string
	for _, d := range names.DomainNames {
		all = append(all, aws.ToString(d.DomainName))
	}
	var out []Finding
	for i := 0; i < len(all); i += 5 { // DescribeDomains takes at most 5 names
		end := min(i+5, len(all))
		res, err := c.OpenSearch.DescribeDomains(ctx, &opensearch.DescribeDomainsInput{DomainNames: all[i:end]})
		if err != nil {
			return out, err
		}
		for _, d := range res.DomainStatusList {
			if aws.ToBool(d.Deleted) {
				continue
			}
			f := Finding{
				Service: "opensearch", Kind: "OpenSearch Domain", Region: region,
				ID: aws.ToString(d.DomainName), Name: aws.ToString(d.DomainName), PriceKnown: true,
			}
			if aws.ToBool(d.Processing) {
				f.State = "processing"
			} else {
				f.State = "active"
			}
			var hourly float64
			var nodes int32
			if cc := d.ClusterConfig; cc != nil {
				nodes = aws.ToInt32(cc.InstanceCount)
				f.Detail = fmt.Sprintf("%s x%d", cc.InstanceType, nodes)
				if h, ok := pricing.OpenSearchHourly(string(cc.InstanceType)); ok {
					hourly += h * float64(nodes)
				} else {
					f.PriceKnown = false
				}
				if aws.ToBool(cc.DedicatedMasterEnabled) {
					mc := aws.ToInt32(cc.DedicatedMasterCount)
					f.Detail += fmt.Sprintf(" + %s x%d masters", cc.DedicatedMasterType, mc)
					if h, ok := pricing.OpenSearchHourly(string(cc.DedicatedMasterType)); ok {
						hourly += h * float64(mc)
					} else {
						f.PriceKnown = false
					}
				}
			}
			storage := 0.0
			if eb := d.EBSOptions; eb != nil && aws.ToBool(eb.EBSEnabled) {
				size := float64(aws.ToInt32(eb.VolumeSize) * nodes)
				rate := pricing.OpenSearchGP3GBMonth
				if eb.VolumeType == "gp2" {
					rate = pricing.OpenSearchGP2GBMonth
				}
				storage = size * rate
				f.Detail += fmt.Sprintf(", %.0fGB EBS", size)
			}
			f.MonthlyUSD = pricing.Monthly(hourly) + storage
			if !f.PriceKnown {
				f.Note = "instance type not in the price table; storage only"
			}
			out = append(out, f)
		}
	}
	return out, nil
}

func checkAOSS(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := opensearchserverless.NewListCollectionsPaginator(c.AOSS, &opensearchserverless.ListCollectionsInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, col := range page.CollectionSummaries {
			if col.Status == "DELETING" {
				continue
			}
			out = append(out, Finding{
				Service: "aoss", Kind: "OpenSearch Serverless Collection", Region: region,
				ID: aws.ToString(col.Id), Name: aws.ToString(col.Name), State: string(col.Status),
				Note: "a minimum OCU charge applies even when idle; not estimated, check Cost Explorer",
			})
		}
	}
	return out, nil
}
