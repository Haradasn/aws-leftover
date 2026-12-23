package scan

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	cfntypes "github.com/aws/aws-sdk-go-v2/service/cloudformation/types"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/eks"
	elb "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancing"
	elbv2 "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/rds"

	"github.com/Haradasn/aws-leftover/internal/pricing"
)

// Check collects findings of one kind in one region.
type Check struct {
	Name        string
	Description string
	Run         func(ctx context.Context, c Clients, region string) ([]Finding, error)
	// Global checks run once, in the home region, instead of in every region.
	Global bool
	// Custom is true for checks loaded from a config file.
	Custom bool
}

// Checks is the list of all built-in checks, in a stable order.
var Checks = append(append([]Check{}, baseChecks...), moreChecks...)

var baseChecks = []Check{
	{Name: "ec2-instances", Description: "EC2 instances that are running (compute) or stopped (listed for awareness; their EBS is billed separately)", Run: checkInstances},
	{Name: "ebs-volumes", Description: "EBS volumes, attached or not (unattached ones are the classic leftover)", Run: checkVolumes},
	{Name: "ebs-snapshots", Description: "EBS snapshots owned by this account", Run: checkSnapshots},
	{Name: "elastic-ips", Description: "Elastic IPs (every public IPv4 address is billed, attached or not)", Run: checkAddresses},
	{Name: "nat-gateways", Description: "NAT gateways", Run: checkNATGateways},
	{Name: "vpc-endpoints", Description: "Interface and Gateway Load Balancer VPC endpoints", Run: checkVPCEndpoints},
	{Name: "elbv2", Description: "Application, Network and Gateway Load Balancers", Run: checkELBv2},
	{Name: "elb-classic", Description: "Classic Load Balancers", Run: checkELBClassic},
	{Name: "rds", Description: "RDS / Aurora DB instances", Run: checkRDS},
	{Name: "eks", Description: "EKS clusters (control plane)", Run: checkEKS},
	{Name: "logs", Description: "CloudWatch Logs groups with stored data", Run: checkLogs},
	{Name: "cloudformation", Description: "CloudFormation stacks (free themselves; a hint for what to clean up)", Run: checkStacks},
}

// CheckNames returns the names of all checks.
func CheckNames() []string {
	names := make([]string, len(Checks))
	for i, c := range Checks {
		names[i] = c.Name
	}
	return names
}

func ec2Name(tags []ec2types.Tag) string {
	for _, t := range tags {
		if aws.ToString(t.Key) == "Name" {
			return aws.ToString(t.Value)
		}
	}
	return ""
}

func checkInstances(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := ec2.NewDescribeInstancesPaginator(c.EC2, &ec2.DescribeInstancesInput{
		Filters: []ec2types.Filter{{
			Name:   aws.String("instance-state-name"),
			Values: []string{"pending", "running", "stopping", "stopped"},
		}},
	})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, r := range page.Reservations {
			for _, in := range r.Instances {
				state := ""
				if in.State != nil {
					state = string(in.State.Name)
				}
				f := Finding{
					Service: "ec2", Kind: "EC2 Instance", Region: region,
					ID: aws.ToString(in.InstanceId), Name: ec2Name(in.Tags), State: state,
					Detail: string(in.InstanceType), CreatedAt: in.LaunchTime,
				}
				switch state {
				case "stopped", "stopping":
					f.PriceKnown = true
					f.Note = "stopped: no compute charge, but its EBS volumes and public IPs are still billed"
				default:
					if h, ok := pricing.EC2Hourly(string(in.InstanceType)); ok {
						f.MonthlyUSD, f.PriceKnown = pricing.Monthly(h), true
					} else {
						f.Note = "instance type not in the price table"
					}
					if in.InstanceLifecycle == ec2types.InstanceLifecycleTypeSpot {
						f.Note = joinNote(f.Note, "spot instance: actual price is usually lower")
					}
				}
				out = append(out, f)
			}
		}
	}
	return out, nil
}

func checkVolumes(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := ec2.NewDescribeVolumesPaginator(c.EC2, &ec2.DescribeVolumesInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, v := range page.Volumes {
			size := aws.ToInt32(v.Size)
			f := Finding{
				Service: "ec2", Kind: "EBS Volume", Region: region,
				ID: aws.ToString(v.VolumeId), Name: ec2Name(v.Tags), State: string(v.State),
				Detail:    fmt.Sprintf("%s %dGiB", v.VolumeType, size),
				CreatedAt: v.CreateTime,
			}
			f.MonthlyUSD, f.PriceKnown = pricing.EBSVolumeMonthly(string(v.VolumeType), size)
			if v.State == ec2types.VolumeStateAvailable {
				f.Note = "not attached to any instance"
			} else if len(v.Attachments) > 0 {
				f.Note = "attached to " + aws.ToString(v.Attachments[0].InstanceId)
			}
			out = append(out, f)
		}
	}
	return out, nil
}

func checkSnapshots(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := ec2.NewDescribeSnapshotsPaginator(c.EC2, &ec2.DescribeSnapshotsInput{OwnerIds: []string{"self"}})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, s := range page.Snapshots {
			size := aws.ToInt32(s.VolumeSize)
			name := ec2Name(s.Tags)
			if name == "" {
				name = truncate(aws.ToString(s.Description), 60)
			}
			out = append(out, Finding{
				Service: "ec2", Kind: "EBS Snapshot", Region: region,
				ID: aws.ToString(s.SnapshotId), Name: name, State: string(s.State),
				Detail:     fmt.Sprintf("%dGiB source volume", size),
				MonthlyUSD: float64(size) * pricing.SnapshotGBMonth, PriceKnown: true,
				Note:      "upper bound: snapshots are incremental, so the real size is often smaller",
				CreatedAt: s.StartTime,
			})
		}
	}
	return out, nil
}

func checkAddresses(ctx context.Context, c Clients, region string) ([]Finding, error) {
	res, err := c.EC2.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{})
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, a := range res.Addresses {
		f := Finding{
			Service: "ec2", Kind: "Elastic IP", Region: region,
			ID: aws.ToString(a.AllocationId), Name: ec2Name(a.Tags),
			Detail:     aws.ToString(a.PublicIp),
			MonthlyUSD: pricing.Monthly(pricing.PublicIPv4Hourly), PriceKnown: true,
		}
		if a.AssociationId == nil {
			f.State = "unassociated"
			f.Note = "not associated with anything"
		} else {
			f.State = "associated"
			if a.InstanceId != nil {
				f.Note = "associated with " + aws.ToString(a.InstanceId)
			}
		}
		if f.ID == "" {
			f.ID = aws.ToString(a.PublicIp)
		}
		out = append(out, f)
	}
	return out, nil
}

func checkNATGateways(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := ec2.NewDescribeNatGatewaysPaginator(c.EC2, &ec2.DescribeNatGatewaysInput{
		Filter: []ec2types.Filter{{Name: aws.String("state"), Values: []string{"pending", "available"}}},
	})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, n := range page.NatGateways {
			f := Finding{
				Service: "ec2", Kind: "NAT Gateway", Region: region,
				ID: aws.ToString(n.NatGatewayId), Name: ec2Name(n.Tags), State: string(n.State),
				Detail:     aws.ToString(n.VpcId),
				MonthlyUSD: pricing.Monthly(pricing.NATGatewayHourly), PriceKnown: true,
				Note:      "plus data processing charges",
				CreatedAt: n.CreateTime,
			}
			if n.ConnectivityType == ec2types.ConnectivityTypePrivate {
				f.Detail += " (private)"
			}
			out = append(out, f)
		}
	}
	return out, nil
}

func checkVPCEndpoints(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := ec2.NewDescribeVpcEndpointsPaginator(c.EC2, &ec2.DescribeVpcEndpointsInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, e := range page.VpcEndpoints {
			// Gateway endpoints (S3, DynamoDB) are free.
			if e.VpcEndpointType == ec2types.VpcEndpointTypeGateway {
				continue
			}
			state := strings.ToLower(string(e.State))
			if state == "deleted" || state == "deleting" || state == "rejected" || state == "failed" {
				continue
			}
			azs := len(e.SubnetIds)
			if azs == 0 {
				azs = 1
			}
			out = append(out, Finding{
				Service: "ec2", Kind: "VPC Endpoint", Region: region,
				ID: aws.ToString(e.VpcEndpointId), Name: ec2Name(e.Tags), State: string(e.State),
				Detail:     fmt.Sprintf("%s %s, %d AZ", e.VpcEndpointType, aws.ToString(e.ServiceName), azs),
				MonthlyUSD: pricing.Monthly(pricing.InterfaceEndpointAZh) * float64(azs), PriceKnown: true,
				Note:      "plus data processing charges",
				CreatedAt: e.CreationTimestamp,
			})
		}
	}
	return out, nil
}

func checkELBv2(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := elbv2.NewDescribeLoadBalancersPaginator(c.ELBv2, &elbv2.DescribeLoadBalancersInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, lb := range page.LoadBalancers {
			kind, hourly := "Load Balancer", pricing.ALBHourly
			switch string(lb.Type) {
			case "application":
				kind, hourly = "Application Load Balancer", pricing.ALBHourly
			case "network":
				kind, hourly = "Network Load Balancer", pricing.NLBHourly
			case "gateway":
				kind, hourly = "Gateway Load Balancer", pricing.GWLBHourly
			}
			state := ""
			if lb.State != nil {
				state = string(lb.State.Code)
			}
			out = append(out, Finding{
				Service: "elbv2", Kind: kind, Region: region,
				ID: aws.ToString(lb.LoadBalancerArn), Name: aws.ToString(lb.LoadBalancerName), State: state,
				Detail:     aws.ToString(lb.VpcId),
				MonthlyUSD: pricing.Monthly(hourly), PriceKnown: true,
				Note:      "plus capacity unit (LCU) charges",
				CreatedAt: lb.CreatedTime,
			})
		}
	}
	return out, nil
}

func checkELBClassic(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := elb.NewDescribeLoadBalancersPaginator(c.ELB, &elb.DescribeLoadBalancersInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, lb := range page.LoadBalancerDescriptions {
			f := Finding{
				Service: "elb", Kind: "Classic Load Balancer", Region: region,
				ID: aws.ToString(lb.LoadBalancerName), Name: aws.ToString(lb.LoadBalancerName),
				Detail:     fmt.Sprintf("%d instances", len(lb.Instances)),
				MonthlyUSD: pricing.Monthly(pricing.CLBHourly), PriceKnown: true,
				CreatedAt: lb.CreatedTime,
			}
			if len(lb.Instances) == 0 {
				f.Note = "no registered instances"
			}
			out = append(out, f)
		}
	}
	return out, nil
}

func checkRDS(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := rds.NewDescribeDBInstancesPaginator(c.RDS, &rds.DescribeDBInstancesInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, db := range page.DBInstances {
			class := aws.ToString(db.DBInstanceClass)
			engine := aws.ToString(db.Engine)
			status := aws.ToString(db.DBInstanceStatus)
			multiAZ := aws.ToBool(db.MultiAZ)
			aurora := strings.HasPrefix(engine, "aurora")
			f := Finding{
				Service: "rds", Kind: "RDS DB Instance", Region: region,
				ID: aws.ToString(db.DBInstanceIdentifier), Name: aws.ToString(db.DBInstanceIdentifier), State: status,
				Detail:    fmt.Sprintf("%s %s", class, engine),
				CreatedAt: db.InstanceCreateTime,
			}
			if multiAZ {
				f.Detail += " multi-AZ"
			}
			// Aurora storage is billed per cluster by usage; it is not estimated here.
			storage := 0.0
			if !aurora {
				storage = float64(aws.ToInt32(db.AllocatedStorage)) * pricing.RDSStorageGBMonth
				if multiAZ {
					storage *= 2
				}
			}
			switch status {
			case "stopped", "stopping":
				f.MonthlyUSD, f.PriceKnown = storage, true
				f.Note = "stopped: storage is still billed, and RDS starts it again automatically after 7 days"
			default:
				if h, ok := pricing.RDSHourly(class, multiAZ); ok {
					f.MonthlyUSD, f.PriceKnown = pricing.Monthly(h)+storage, true
				} else {
					f.MonthlyUSD = storage
					f.Note = "instance class not in the price table"
				}
				if !strings.HasPrefix(engine, "mysql") && !strings.HasPrefix(engine, "postgres") && !aurora {
					f.Note = joinNote(f.Note, "price assumes MySQL/PostgreSQL; licensed engines cost more")
				}
			}
			if aurora {
				f.Note = joinNote(f.Note, "Aurora cluster storage and I/O not included")
			}
			out = append(out, f)
		}
	}
	return out, nil
}

func checkEKS(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := eks.NewListClustersPaginator(c.EKS, &eks.ListClustersInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, name := range page.Clusters {
			f := Finding{
				Service: "eks", Kind: "EKS Cluster", Region: region, ID: name, Name: name,
				MonthlyUSD: pricing.Monthly(pricing.EKSClusterHourly), PriceKnown: true,
				Note: "control plane only; worker nodes appear as EC2 instances",
			}
			d, err := c.EKS.DescribeCluster(ctx, &eks.DescribeClusterInput{Name: aws.String(name)})
			if err == nil && d.Cluster != nil {
				f.State = string(d.Cluster.Status)
				f.Detail = "Kubernetes " + aws.ToString(d.Cluster.Version)
				f.CreatedAt = d.Cluster.CreatedAt
			}
			out = append(out, f)
		}
	}
	return out, nil
}

func checkLogs(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := cloudwatchlogs.NewDescribeLogGroupsPaginator(c.Logs, &cloudwatchlogs.DescribeLogGroupsInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, g := range page.LogGroups {
			bytes := aws.ToInt64(g.StoredBytes)
			if bytes == 0 {
				continue
			}
			gb := float64(bytes) / (1 << 30)
			f := Finding{
				Service: "logs", Kind: "Log Group", Region: region,
				ID: aws.ToString(g.LogGroupName), Name: aws.ToString(g.LogGroupName),
				Detail:     fmt.Sprintf("%.2f GB stored", gb),
				MonthlyUSD: gb * pricing.LogsGBMonth, PriceKnown: true,
			}
			if g.RetentionInDays == nil {
				f.State = "never expire"
				f.Note = "retention is not set, so the data keeps growing"
			} else {
				f.State = fmt.Sprintf("%d days", aws.ToInt32(g.RetentionInDays))
			}
			if g.CreationTime != nil {
				t := time.UnixMilli(*g.CreationTime).UTC()
				f.CreatedAt = &t
			}
			out = append(out, f)
		}
	}
	return out, nil
}

func checkStacks(ctx context.Context, c Clients, region string) ([]Finding, error) {
	var out []Finding
	p := cloudformation.NewDescribeStacksPaginator(c.CFN, &cloudformation.DescribeStacksInput{})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, s := range page.Stacks {
			if s.StackStatus == cfntypes.StackStatusDeleteComplete {
				continue
			}
			// Nested stacks are covered by their root stack.
			if s.ParentId != nil {
				continue
			}
			out = append(out, Finding{
				Service: "cloudformation", Kind: "CloudFormation Stack", Region: region,
				ID: aws.ToString(s.StackName), Name: aws.ToString(s.StackName), State: string(s.StackStatus),
				PriceKnown: true,
				Note:       "free itself; its resources appear in the other rows",
				CreatedAt:  s.CreationTime,
			})
		}
	}
	return out, nil
}

func joinNote(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
