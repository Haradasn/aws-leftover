package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestBearerHandler(t *testing.T) {
	h := BearerHandler("0123456789abcdef", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	for _, tc := range []struct {
		header string
		want   int
	}{
		{"", http.StatusUnauthorized},
		{"Bearer wrong", http.StatusUnauthorized},
		{"Bearer 0123456789abcdef", http.StatusTeapot},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		if tc.header != "" {
			req.Header.Set("Authorization", tc.header)
		}
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("header %q: got %d, want %d", tc.header, rec.Code, tc.want)
		}
	}
}

func TestIsLoopback(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:8765": true, "localhost:1": true, "[::1]:80": true,
		"0.0.0.0:8765": false, ":8765": false, "192.168.1.2:80": false, "nonsense": false,
	} {
		if got := isLoopback(addr); got != want {
			t.Errorf("isLoopback(%q) = %v", addr, got)
		}
	}
}

func TestMCPHTTPGuards(t *testing.T) {
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv(tokenEnv, "")
	var stderr bytes.Buffer
	err := run(context.Background(), []string{"mcp", "--http", "127.0.0.1:0"}, &bytes.Buffer{}, &stderr)
	if err == nil || !strings.Contains(err.Error(), tokenEnv) {
		t.Errorf("missing token: err = %v", err)
	}
	t.Setenv(tokenEnv, "0123456789abcdef")
	err = run(context.Background(), []string{"mcp", "--http", "0.0.0.0:0"}, &bytes.Buffer{}, &stderr)
	if err == nil || !strings.Contains(err.Error(), "--allow-remote") {
		t.Errorf("remote address: err = %v", err)
	}
}

func TestCommands(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"checks"}, &out, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "nat-gateways") {
		t.Errorf("checks output: %s", out.String())
	}
	if err := run(context.Background(), []string{"bogus"}, &out, &out); err == nil {
		t.Error("unknown command should fail")
	}
	if err := run(context.Background(), []string{"scan", "--format", "xml"}, &out, &out); err == nil {
		t.Error("bad format should fail")
	}
}

func TestSplitList(t *testing.T) {
	got := splitList(" a, ,b ,")
	if strings.Join(got, "|") != "a|b" {
		t.Errorf("splitList = %v", got)
	}
}

func TestChecksWithConfig(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"checks", "--config", "../../examples/custom-checks.yaml"}, &out, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "route53-zones") || !strings.Contains(out.String(), "custom") {
		t.Errorf("custom checks not listed:\n%s", out.String())
	}
	bad := t.TempDir() + "/bad.yaml"
	if err := os.WriteFile(bad, []byte("checks:\n  - {name: x, service: ec2, operation: TerminateInstances, items: a, id: b}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run(context.Background(), []string{"checks", "--config", bad}, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "only operations whose names start with List, Describe or Get") {
		t.Errorf("write operation accepted: %v", err)
	}
	t.Setenv("AWS_REGION", "us-east-1")
	if err := run(context.Background(), []string{"scan", "--config", bad}, &out, &out); err == nil {
		t.Error("scan should refuse a bad config before calling AWS")
	}
}
