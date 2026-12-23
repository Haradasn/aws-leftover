package scan

import (
	"fmt"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/apigateway"
	"github.com/aws/aws-sdk-go-v2/service/apigatewayv2"
	"github.com/aws/aws-sdk-go-v2/service/apprunner"
	"github.com/aws/aws-sdk-go-v2/service/bedrock"
	"github.com/aws/aws-sdk-go-v2/service/bedrockagentcorecontrol"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/efs"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	"github.com/aws/aws-sdk-go-v2/service/elasticache"
	elb "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancing"
	elbv2 "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/glue"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lightsail"
	"github.com/aws/aws-sdk-go-v2/service/opensearch"
	"github.com/aws/aws-sdk-go-v2/service/opensearchserverless"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/redshift"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sagemaker"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

// serviceClients maps the service names usable in custom checks to SDK
// client constructors. Adding a service is one line here plus its import.
var serviceClients = map[string]func(aws.Config) any{
	"apigateway":            func(c aws.Config) any { return apigateway.NewFromConfig(c) },
	"apigatewayv2":          func(c aws.Config) any { return apigatewayv2.NewFromConfig(c) },
	"apprunner":             func(c aws.Config) any { return apprunner.NewFromConfig(c) },
	"bedrock":               func(c aws.Config) any { return bedrock.NewFromConfig(c) },
	"bedrock-agentcore":     func(c aws.Config) any { return bedrockagentcorecontrol.NewFromConfig(c) },
	"cloudformation":        func(c aws.Config) any { return cloudformation.NewFromConfig(c) },
	"cloudwatch":            func(c aws.Config) any { return cloudwatch.NewFromConfig(c) },
	"logs":                  func(c aws.Config) any { return cloudwatchlogs.NewFromConfig(c) },
	"dynamodb":              func(c aws.Config) any { return dynamodb.NewFromConfig(c) },
	"ec2":                   func(c aws.Config) any { return ec2.NewFromConfig(c) },
	"ecr":                   func(c aws.Config) any { return ecr.NewFromConfig(c) },
	"ecs":                   func(c aws.Config) any { return ecs.NewFromConfig(c) },
	"efs":                   func(c aws.Config) any { return efs.NewFromConfig(c) },
	"eks":                   func(c aws.Config) any { return eks.NewFromConfig(c) },
	"elasticache":           func(c aws.Config) any { return elasticache.NewFromConfig(c) },
	"elb":                   func(c aws.Config) any { return elb.NewFromConfig(c) },
	"elbv2":                 func(c aws.Config) any { return elbv2.NewFromConfig(c) },
	"glue":                  func(c aws.Config) any { return glue.NewFromConfig(c) },
	"kinesis":               func(c aws.Config) any { return kinesis.NewFromConfig(c) },
	"kms":                   func(c aws.Config) any { return kms.NewFromConfig(c) },
	"lambda":                func(c aws.Config) any { return lambda.NewFromConfig(c) },
	"lightsail":             func(c aws.Config) any { return lightsail.NewFromConfig(c) },
	"opensearch":            func(c aws.Config) any { return opensearch.NewFromConfig(c) },
	"opensearch-serverless": func(c aws.Config) any { return opensearchserverless.NewFromConfig(c) },
	"rds":                   func(c aws.Config) any { return rds.NewFromConfig(c) },
	"redshift":              func(c aws.Config) any { return redshift.NewFromConfig(c) },
	"route53":               func(c aws.Config) any { return route53.NewFromConfig(c) },
	"s3":                    func(c aws.Config) any { return s3.NewFromConfig(c) },
	"sagemaker":             func(c aws.Config) any { return sagemaker.NewFromConfig(c) },
	"secretsmanager":        func(c aws.Config) any { return secretsmanager.NewFromConfig(c) },
	"sfn":                   func(c aws.Config) any { return sfn.NewFromConfig(c) },
	"sqs":                   func(c aws.Config) any { return sqs.NewFromConfig(c) },
}

// ServiceNames lists the services that custom checks can use.
func ServiceNames() []string {
	out := make([]string, 0, len(serviceClients))
	for k := range serviceClients {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// NewServiceClient returns an SDK client for a service name from ServiceNames.
func NewServiceClient(service string, cfg aws.Config) (any, error) {
	mk, ok := serviceClients[strings.ToLower(service)]
	if !ok {
		return nil, fmt.Errorf("unknown service %q; available: %s", service, strings.Join(ServiceNames(), ", "))
	}
	return mk(cfg), nil
}

// ServiceClientPrototype returns an unconfigured client, used to validate
// operation names without credentials.
func ServiceClientPrototype(service string) (any, error) {
	return NewServiceClient(service, aws.Config{Region: "us-east-1"})
}
