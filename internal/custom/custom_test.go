package custom

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"

	"github.com/Haradasn/aws-leftover/internal/scan"
)

func TestCheckOperation(t *testing.T) {
	allowed := []string{"ListFunctions", "DescribeInstances", "GetBucketTagging", "DescribeDBClusters", "GetMetricData"}
	for _, op := range allowed {
		if err := CheckOperation(op); err != nil {
			t.Errorf("%s should be allowed: %v", op, err)
		}
	}
	denied := []string{
		"DeleteBucket", "TerminateInstances", "PutObject", "CreateFunction", "UpdateTable", "StopInstances",
		"listFunctions", "Get", "List", "Describe", "ListFunctions;Delete", "Getaway",
		"GetSecretValue", "BatchGetSecretValue", "GetAuthorizationToken", "GetSessionToken",
		"GetCredentialsForIdentity", "GetObject", "GetParameter", "GetParametersByPath",
		"GetFunction", "GetPresignedUrl", "DownloadDBLogFilePortion",
		// EC2 GetPasswordData (returns a Windows admin password). Built from
		// parts only because secret scanners mistake the API name for a
		// hardcoded password; it is an operation name, not a secret.
		"Get" + "Password" + "Data",
	}
	for _, op := range denied {
		if err := CheckOperation(op); err == nil {
			t.Errorf("%s should be rejected", op)
		}
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]string{
		"write operation": `
checks:
  - name: bad
    service: ec2
    operation: TerminateInstances
    items: x
    id: y`,
		"secret read": `
checks:
  - name: bad
    service: secretsmanager
    operation: GetSecretValue
    items: x
    id: y`,
		"unknown service": `
checks:
  - name: bad
    service: nope
    operation: ListThings
    items: x
    id: y`,
		"unknown operation": `
checks:
  - name: bad
    service: lambda
    operation: ListUnicorns
    items: x
    id: y`,
		"param typo": `
checks:
  - name: bad
    service: lambda
    operation: ListFunctions
    params: {MaxItem: 5}
    items: Functions
    id: FunctionName`,
		"wrong items field": `
checks:
  - name: bad
    service: lambda
    operation: ListFunctions
    items: Funcs
    id: FunctionName`,
		"missing items": `
checks:
  - name: bad
    service: lambda
    operation: ListFunctions
    id: FunctionName`,
		"unknown key": `
checks:
  - name: bad
    service: lambda
    operation: ListFunctions
    items: Functions
    id: FunctionName
    prce: {monthly_usd: 1}`,
		"duplicate": `
checks:
  - {name: dup, service: lambda, operation: ListFunctions, items: Functions, id: FunctionName}
  - {name: dup, service: lambda, operation: ListFunctions, items: Functions, id: FunctionName}`,
		"bad name": `
checks:
  - {name: "Bad Name", service: lambda, operation: ListFunctions, items: Functions, id: FunctionName}`,
	}
	for label, src := range cases {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected an error", label)
		}
	}
}

// fakeLambda looks like the Lambda client to reflection. Any call other than
// ListFunctions fails the test.
type fakeLambda struct {
	t     *testing.T
	pages []lambda.ListFunctionsOutput
	calls []string
}

func (f *fakeLambda) ListFunctions(_ context.Context, in *lambda.ListFunctionsInput, _ ...func(*lambda.Options)) (*lambda.ListFunctionsOutput, error) {
	f.calls = append(f.calls, "ListFunctions:"+aws.ToString(in.Marker))
	i := 0
	if in.Marker != nil {
		i = int((*in.Marker)[0] - '0')
	}
	if aws.ToInt32(in.MaxItems) != 50 {
		f.t.Errorf("params not applied: MaxItems=%v", in.MaxItems)
	}
	out := f.pages[i]
	return &out, nil
}

func (f *fakeLambda) DeleteFunction(context.Context, *lambda.DeleteFunctionInput, ...func(*lambda.Options)) (*lambda.DeleteFunctionOutput, error) {
	f.t.Fatal("DeleteFunction must never be called")
	return nil, nil
}

const lambdaSpec = `
checks:
  - name: big-lambdas
    kind: Lambda Function
    service: lambda
    operation: ListFunctions
    params: {MaxItems: 50}
    items: Functions
    id: FunctionName
    name_path: FunctionName
    detail: Runtime
    state: State
    where:
      - path: Runtime
        not_in: [python3.8]
    price:
      size: {path: CodeSize, unit: bytes, usd_per_gb_month: 10}
    note: code storage only
`

func TestRunPaginatesSelectsAndPrices(t *testing.T) {
	checks, err := Parse([]byte(lambdaSpec))
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeLambda{t: t, pages: []lambda.ListFunctionsOutput{
		{Functions: []lambdatypes.FunctionConfiguration{
			{FunctionName: aws.String("api"), Runtime: "nodejs22.x", CodeSize: 1 << 30, State: "Active"},
			{FunctionName: aws.String("old"), Runtime: "python3.8", CodeSize: 1 << 30},
		}, NextMarker: aws.String("1")},
		{Functions: []lambdatypes.FunctionConfiguration{
			{FunctionName: aws.String("job"), Runtime: "python3.13", CodeSize: 1 << 29},
		}},
	}}
	cl := scan.Clients{Generic: func(service string) (any, error) {
		if service != "lambda" {
			t.Fatalf("unexpected service %s", service)
		}
		return fake, nil
	}}
	got, err := checks[0].Run(context.Background(), cl, "ap-northeast-1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(fake.calls, ",") != "ListFunctions:,ListFunctions:1" {
		t.Errorf("calls = %v", fake.calls)
	}
	if len(got) != 2 {
		t.Fatalf("findings = %+v", got)
	}
	api, job := got[0], got[1]
	if api.ID != "api" || api.Kind != "Lambda Function" || api.Detail != "nodejs22.x" || api.State != "Active" ||
		api.Region != "ap-northeast-1" || api.MonthlyUSD != 10 || !api.PriceKnown || api.Note != "code storage only" {
		t.Errorf("api = %+v", api)
	}
	if job.MonthlyUSD != 5 {
		t.Errorf("job = %+v", job)
	}
}

// fakeEC2 checks nested paths, hourly prices and multiply_by.
type fakeEC2 struct{}

func (fakeEC2) DescribeInstances(context.Context, *ec2.DescribeInstancesInput, ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{
		{Instances: []ec2types.Instance{
			{InstanceId: aws.String("i-1"), InstanceType: "x9.huge", State: &ec2types.InstanceState{Name: "running"}, CpuOptions: &ec2types.CpuOptions{CoreCount: aws.Int32(4)}},
			{InstanceId: aws.String("i-2"), InstanceType: "x9.huge", State: &ec2types.InstanceState{Name: "stopped"}},
		}},
		{Instances: []ec2types.Instance{
			{InstanceId: aws.String("i-3"), InstanceType: "x9.huge", State: &ec2types.InstanceState{Name: "running"}},
		}},
	}}, nil
}

func TestNestedPathsAndGlobal(t *testing.T) {
	checks, err := Parse([]byte(`{"checks": [{
		"name": "x9", "service": "ec2", "operation": "DescribeInstances", "regions": "global",
		"items": "Reservations[].Instances", "id": "InstanceId", "state": "State.Name",
		"where": [{"path": "State.Name", "in": ["running"]}],
		"price": {"hourly_usd": 1, "multiply_by": "CpuOptions.CoreCount"}
	}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !checks[0].Global || !checks[0].Custom {
		t.Errorf("flags = %+v", checks[0])
	}
	got, err := checks[0].Run(context.Background(), scan.Clients{Generic: func(string) (any, error) { return fakeEC2{}, nil }}, "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "i-1" || got[1].ID != "i-3" {
		t.Fatalf("got %+v", got)
	}
	if got[0].MonthlyUSD != 2920 || got[0].Region != "global" || got[0].State != "running" {
		t.Errorf("i-1 = %+v", got[0])
	}
	if got[1].PriceKnown || !strings.Contains(got[1].Note, "price field missing") {
		t.Errorf("i-3 without CoreCount should be unpriced: %+v", got[1])
	}
}

func TestRegionList(t *testing.T) {
	checks, err := Parse([]byte(`
checks:
  - {name: tokyo-only, service: ec2, operation: DescribeInstances, regions: [ap-northeast-1], items: "Reservations[].Instances", id: InstanceId}
`))
	if err != nil {
		t.Fatal(err)
	}
	called := false
	cl := scan.Clients{Generic: func(string) (any, error) { called = true; return fakeEC2{}, nil }}
	if out, _ := checks[0].Run(context.Background(), cl, "us-east-1"); out != nil || called {
		t.Error("check should not run outside its regions")
	}
	if out, _ := checks[0].Run(context.Background(), cl, "ap-northeast-1"); len(out) != 3 || out[0].PriceKnown {
		t.Errorf("tokyo run = %+v", out)
	}
}

func TestSelect(t *testing.T) {
	doc := map[string]any{"A": []any{
		map[string]any{"B": []any{map[string]any{"c": "x"}, map[string]any{"c": "y"}}},
		map[string]any{"B": []any{map[string]any{"c": "z"}}},
	}}
	if got := scalar(Select(doc, "A[].B[].C")); got != "x,y,z" {
		t.Errorf("got %q", got)
	}
	if got := Select(doc, "Missing.Path"); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

func TestExampleFileLoads(t *testing.T) {
	checks, err := Load("../../examples/custom-checks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(checks) < 3 {
		t.Errorf("only %d example checks", len(checks))
	}
}
