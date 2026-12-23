package scan

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/smithy-go"
)

// Options controls a scan.
type Options struct {
	// Regions to scan. Empty means every region enabled for the account.
	Regions []string
	// HomeRegion is used to discover enabled regions. Defaults to us-east-1.
	HomeRegion string
	// Checks to run, by name. Empty means all checks.
	Checks []string
	// Extra holds additional checks, such as custom checks from a config
	// file. They run alongside the built-in checks.
	Extra []Check
	// MinMonthlyUSD drops priced findings cheaper than this.
	MinMonthlyUSD float64
	// HideFree drops findings that are known to cost nothing by themselves
	// (stopped instances, CloudFormation stacks).
	HideFree bool
	// Concurrency is the number of region/check pairs scanned at once.
	Concurrency int
	// Now is used for the report timestamp. Defaults to time.Now.
	Now func() time.Time
}

// Run scans the account and returns a report ordered by estimated cost.
func Run(ctx context.Context, f ClientFactory, opts Options) (*Report, error) {
	checks, err := selectChecks(opts.Checks, opts.Extra)
	if err != nil {
		return nil, err
	}
	home := opts.HomeRegion
	if home == "" {
		home = "us-east-1"
	}
	regions := opts.Regions
	if len(regions) == 0 {
		regions, err = EnabledRegions(ctx, f, opts.HomeRegion)
		if err != nil {
			return nil, fmt.Errorf("listing enabled regions: %w", err)
		}
	}
	conc := opts.Concurrency
	if conc <= 0 {
		conc = 8
	}
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}

	type job struct {
		region string
		check  Check
	}
	jobs := make(chan job)
	var (
		mu       sync.Mutex
		findings []Finding
		errs     []ScanError
		wg       sync.WaitGroup
	)
	clients := make(map[string]Clients, len(regions)+1)
	for _, r := range append([]string{home}, regions...) {
		if _, ok := clients[r]; !ok {
			clients[r] = f.ForRegion(r)
		}
	}
	for i := 0; i < conc; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				fs, err := j.check.Run(ctx, clients[j.region], j.region)
				mu.Lock()
				findings = append(findings, fs...)
				if err != nil && !unavailableInRegion(err) {
					errs = append(errs, ScanError{Region: j.region, Check: j.check.Name, Error: describeErr(err)})
				}
				mu.Unlock()
			}
		}()
	}
	var all []job
	for _, c := range checks {
		if c.Global {
			all = append(all, job{home, c})
		}
	}
	for _, r := range regions {
		for _, c := range checks {
			if !c.Global {
				all = append(all, job{r, c})
			}
		}
	}
loop:
	for _, j := range all {
		select {
		case jobs <- j:
		case <-ctx.Done():
			break loop
		}
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	rep := &Report{
		GeneratedAt: now().UTC(),
		Regions:     regions,
		ByService:   map[string]float64{},
		Findings:    []Finding{},
		Errors:      errs,
		Disclaimer:  Disclaimer,
	}
	for _, fd := range findings {
		if fd.PriceKnown && fd.MonthlyUSD == 0 && opts.HideFree {
			continue
		}
		if fd.PriceKnown && fd.MonthlyUSD > 0 && fd.MonthlyUSD < opts.MinMonthlyUSD {
			continue
		}
		fd.MonthlyUSD = round2(fd.MonthlyUSD)
		rep.Findings = append(rep.Findings, fd)
		rep.TotalMonthlyUSD += fd.MonthlyUSD
		rep.ByService[fd.Service] += fd.MonthlyUSD
		if !fd.PriceKnown {
			rep.UnpricedCount++
		}
	}
	rep.TotalMonthlyUSD = round2(rep.TotalMonthlyUSD)
	for k, v := range rep.ByService {
		rep.ByService[k] = round2(v)
	}
	SortFindings(rep.Findings)
	sort.Slice(rep.Errors, func(i, j int) bool {
		a, b := rep.Errors[i], rep.Errors[j]
		if a.Region != b.Region {
			return a.Region < b.Region
		}
		return a.Check < b.Check
	})
	return rep, nil
}

// SortFindings orders findings by estimated monthly cost, most expensive first.
// Findings whose price is unknown come right after those that cost money.
func SortFindings(fs []Finding) {
	rank := func(f Finding) int {
		switch {
		case f.MonthlyUSD > 0:
			return 0
		case !f.PriceKnown:
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(fs, func(i, j int) bool {
		a, b := fs[i], fs[j]
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra < rb
		}
		if a.MonthlyUSD != b.MonthlyUSD {
			return a.MonthlyUSD > b.MonthlyUSD
		}
		if a.Region != b.Region {
			return a.Region < b.Region
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.ID < b.ID
	})
}

// EnabledRegions lists the regions enabled for the account.
func EnabledRegions(ctx context.Context, f ClientFactory, home string) ([]string, error) {
	if home == "" {
		home = "us-east-1"
	}
	out, err := f.ForRegion(home).EC2.DescribeRegions(ctx, &ec2.DescribeRegionsInput{AllRegions: aws.Bool(false)})
	if err != nil {
		return nil, err
	}
	var regions []string
	for _, r := range out.Regions {
		regions = append(regions, aws.ToString(r.RegionName))
	}
	sort.Strings(regions)
	return regions, nil
}

func selectChecks(names []string, extra []Check) ([]Check, error) {
	available := append(append([]Check{}, Checks...), extra...)
	seen := map[string]bool{}
	for _, c := range available {
		if seen[c.Name] {
			return nil, fmt.Errorf("duplicate check name %q", c.Name)
		}
		seen[c.Name] = true
	}
	if len(names) == 0 {
		return available, nil
	}
	want := map[string]bool{}
	for _, n := range names {
		want[strings.TrimSpace(n)] = true
	}
	var out []Check
	for _, c := range available {
		if want[c.Name] {
			out = append(out, c)
			delete(want, c.Name)
		}
	}
	if len(want) > 0 {
		var unknown []string
		for n := range want {
			unknown = append(unknown, n)
		}
		sort.Strings(unknown)
		var names []string
		for _, c := range available {
			names = append(names, c.Name)
		}
		return nil, fmt.Errorf("unknown check(s) %s; available: %s",
			strings.Join(unknown, ", "), strings.Join(names, ", "))
	}
	return out, nil
}

// unavailableInRegion reports errors that only mean "this service does not
// exist in this region", which are not worth showing.
func unavailableInRegion(err error) bool {
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "no such host") || strings.Contains(msg, "UnknownEndpoint") ||
		strings.Contains(msg, "could not resolve endpoint")
}

func describeErr(err error) string {
	var ae smithy.APIError
	if errors.As(err, &ae) {
		return ae.ErrorCode() + ": " + ae.ErrorMessage()
	}
	return err.Error()
}

func round2(v float64) float64 {
	if v < 0 {
		return v
	}
	return float64(int64(v*100+0.5)) / 100
}
