// Command aws-leftover lists AWS resources that are probably costing money.
// It only reads from AWS and never changes or deletes anything.
package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Haradasn/aws-leftover/internal/custom"
	"github.com/Haradasn/aws-leftover/internal/mcpserver"
	"github.com/Haradasn/aws-leftover/internal/report"
	"github.com/Haradasn/aws-leftover/internal/scan"
)

var version = "dev"

const (
	tokenEnv  = "AWS_LEFTOVER_TOKEN"
	configEnv = "AWS_LEFTOVER_CONFIG"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	cmd := "scan"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "scan":
		return runScan(ctx, args, stdout, stderr)
	case "mcp":
		return runMCP(ctx, args, stderr)
	case "checks":
		fs := flag.NewFlagSet("checks", flag.ContinueOnError)
		fs.SetOutput(stderr)
		cfg := fs.String("config", os.Getenv(configEnv), "custom check file (YAML or JSON); validated and listed")
		if err := fs.Parse(args); err != nil {
			return err
		}
		extra, err := loadCustom(*cfg)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		for _, c := range append(append([]scan.Check{}, scan.Checks...), extra...) {
			origin := "built-in"
			if c.Custom {
				origin = "custom"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", c.Name, origin, c.Description)
		}
		return tw.Flush()
	case "version":
		fmt.Fprintln(stdout, version)
		return nil
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	default:
		return fmt.Errorf("unknown command %q\n\n%s", cmd, usage)
	}
}

const usage = `aws-leftover: list AWS resources that are probably costing money (read-only).

Usage:
  aws-leftover [scan] [flags]   scan and print a table (or JSON)
  aws-leftover mcp [flags]      run as an MCP server (stdio by default)
  aws-leftover checks           list the checks (add --config to validate custom ones)
  aws-leftover version

Run "aws-leftover scan -h" or "aws-leftover mcp -h" for flags.
`

type commonFlags struct {
	profile    string
	homeRegion string
	regions    string
	checks     string
	minUSD     float64
	config     string
	hideFree   bool
	conc       int
}

func (c *commonFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&c.profile, "profile", "", "AWS shared config profile (default: the usual AWS SDK lookup)")
	fs.StringVar(&c.homeRegion, "home-region", "us-east-1", "region used to list enabled regions")
	fs.StringVar(&c.regions, "regions", "", "comma-separated regions to scan (default: all enabled regions)")
	fs.StringVar(&c.checks, "checks", "", "comma-separated checks to run (default: all; see 'checks')")
	fs.Float64Var(&c.minUSD, "min-usd", 0, "hide findings estimated below this USD/month")
	fs.BoolVar(&c.hideFree, "hide-free", false, "hide findings that cost nothing by themselves (stopped instances, stacks)")
	fs.IntVar(&c.conc, "concurrency", 8, "region/check pairs to scan at once")
	fs.StringVar(&c.config, "config", os.Getenv(configEnv), "custom check file (YAML or JSON); default $"+configEnv)
}

func (c *commonFlags) options() (scan.Options, error) {
	extra, err := loadCustom(c.config)
	if err != nil {
		return scan.Options{}, err
	}
	return scan.Options{
		Extra:         extra,
		Regions:       splitList(c.regions),
		Checks:        splitList(c.checks),
		HomeRegion:    c.homeRegion,
		MinMonthlyUSD: c.minUSD,
		HideFree:      c.hideFree,
		Concurrency:   c.conc,
	}, nil
}

func loadCustom(path string) ([]scan.Check, error) {
	if path == "" {
		return nil, nil
	}
	return custom.Load(path)
}

func (c *commonFlags) factory(ctx context.Context) (scan.ClientFactory, error) {
	var lo []func(*config.LoadOptions) error
	if c.profile != "" {
		lo = append(lo, config.WithSharedConfigProfile(c.profile))
	}
	cfg, err := config.LoadDefaultConfig(ctx, lo...)
	if err != nil {
		return nil, fmt.Errorf("loading AWS config: %w", err)
	}
	return scan.AWSFactory{Config: cfg}, nil
}

func runScan(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c commonFlags
	c.register(fs)
	format := fs.String("format", "text", "output format: text or json")
	timeout := fs.Duration("timeout", 5*time.Minute, "overall timeout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *format != "text" && *format != "json" {
		return fmt.Errorf("unknown format %q", *format)
	}
	opts, err := c.options()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	f, err := c.factory(ctx)
	if err != nil {
		return err
	}
	rep, err := scan.Run(ctx, f, opts)
	if err != nil {
		return err
	}
	if *format == "json" {
		return report.JSON(stdout, rep)
	}
	return report.Text(stdout, rep)
}

func runMCP(ctx context.Context, args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c commonFlags
	c.register(fs)
	httpAddr := fs.String("http", "", "serve Streamable HTTP on this address (e.g. 127.0.0.1:8765) instead of stdio; requires "+tokenEnv)
	allowRemote := fs.Bool("allow-remote", false, "allow --http to listen on a non-loopback address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	opts, err := c.options()
	if err != nil {
		return err
	}
	token := os.Getenv(tokenEnv)
	if *httpAddr != "" {
		if len(token) < 16 {
			return fmt.Errorf("--http needs a bearer token of 16+ characters in $%s", tokenEnv)
		}
		if !*allowRemote && !isLoopback(*httpAddr) {
			return fmt.Errorf("refusing to listen on %s: this server can read your AWS account; use a loopback address or pass --allow-remote", *httpAddr)
		}
	}
	f, err := c.factory(ctx)
	if err != nil {
		return err
	}
	runScan := func(ctx context.Context, o scan.Options) (*scan.Report, error) {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		return scan.Run(ctx, f, o)
	}
	server := mcpserver.New(runScan, opts, version)

	if *httpAddr == "" {
		log.SetOutput(stderr) // stdout belongs to the MCP protocol
		return server.Run(ctx, &mcp.StdioTransport{})
	}

	h := BearerHandler(token, mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	srv := &http.Server{Addr: *httpAddr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	fmt.Fprintf(stderr, "aws-leftover MCP server listening on http://%s (Streamable HTTP, bearer token required)\n", *httpAddr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// BearerHandler requires "Authorization: Bearer <token>" on every request.
func BearerHandler(token string, next http.Handler) http.Handler {
	verify := func(_ context.Context, got string, _ *http.Request) (*auth.TokenInfo, error) {
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			return nil, auth.ErrInvalidToken
		}
		return &auth.TokenInfo{Expiration: time.Now().Add(time.Hour)}, nil
	}
	return auth.RequireBearerToken(verify, nil)(next)
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
