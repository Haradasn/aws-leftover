// Package custom loads user-defined read-only checks from a YAML or JSON file.
//
// A custom check names an AWS service, one read operation on it, where the
// items are in the response and an approximate unit price. It is run through
// the AWS SDK for Go with reflection, so no Go code is needed.
//
// Read-only is enforced when the file is loaded and again before each call:
// the operation name must start with List, Describe or Get, and a short
// denylist blocks reads that return secrets or credentials (for example
// GetSecretValue or GetAuthorizationToken).
package custom

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Haradasn/aws-leftover/internal/pricing"
	"github.com/Haradasn/aws-leftover/internal/scan"
)

// File is the top level of a custom check file.
type File struct {
	Checks []Spec `yaml:"checks" json:"checks"`
}

// Spec declares one custom check.
type Spec struct {
	Name        string         `yaml:"name"`
	Description string         `yaml:"description"`
	Kind        string         `yaml:"kind"`    // shown in the KIND column; defaults to Name
	Service     string         `yaml:"service"` // see scan.ServiceNames
	Operation   string         `yaml:"operation"`
	Params      map[string]any `yaml:"params"`
	// Regions is "all" (default), "global" (run once in the home region) or
	// a list of region names.
	Regions  any       `yaml:"regions"`
	Items    string    `yaml:"items"` // path to the list of items in the response
	ID       string    `yaml:"id"`
	NamePath string    `yaml:"name_path"`
	State    string    `yaml:"state"`
	Detail   string    `yaml:"detail"`
	Created  string    `yaml:"created"`
	Where    []Filter  `yaml:"where"`
	Price    *Price    `yaml:"price"`
	Note     string    `yaml:"note"`
	Paginate *Paginate `yaml:"paginate"`
}

// Filter keeps items whose value at Path matches.
type Filter struct {
	Path   string   `yaml:"path"`
	In     []string `yaml:"in"`
	NotIn  []string `yaml:"not_in"`
	Exists *bool    `yaml:"exists"`
}

// Price estimates the monthly cost of one item. All parts are added up and
// then multiplied by the number at MultiplyBy, if set.
type Price struct {
	MonthlyUSD *float64 `yaml:"monthly_usd"`
	HourlyUSD  *float64 `yaml:"hourly_usd"`
	Size       *Size    `yaml:"size"`
	MultiplyBy string   `yaml:"multiply_by"`
}

// Size prices an item by a size found in the response.
type Size struct {
	Path          string  `yaml:"path"`
	Unit          string  `yaml:"unit"` // bytes (default), mb, gb
	USDPerGBMonth float64 `yaml:"usd_per_gb_month"`
}

// Paginate names the token fields when they are not one of the usual pairs.
type Paginate struct {
	Input  string `yaml:"input"`
	Output string `yaml:"output"`
}

var (
	nameRE     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	readOpRE   = regexp.MustCompile(`^(List|Describe|Get)[A-Z][A-Za-z0-9]*$`)
	deniedPart = []string{"SecretValue", "Token", "Credential", "Password", "Decrypt", "Presigned", "Download"}
	deniedOps  = map[string]bool{
		"GetObject": true, "GetObjectTorrent": true, // object contents
		"GetParameter": true, "GetParameters": true, "GetParametersByPath": true, // may decrypt SecureString
		"GetFunction": true, "GetLayerVersion": true, "GetLayerVersionByArn": true, // presigned code URLs
		"GetDataKey": true, "GetKeyPair": true,
	}
)

// maxPages bounds pagination so a misconfigured check cannot loop forever.
const maxPages = 100

// CheckOperation returns an error unless op is an allowed read operation.
func CheckOperation(op string) error {
	if !readOpRE.MatchString(op) {
		return fmt.Errorf("operation %q is not allowed: only operations whose names start with List, Describe or Get can be used", op)
	}
	if deniedOps[op] {
		return fmt.Errorf("operation %q is not allowed: it can return secrets or data contents", op)
	}
	for _, p := range deniedPart {
		if strings.Contains(op, p) {
			return fmt.Errorf("operation %q is not allowed: operations containing %q can return secrets or credentials", op, p)
		}
	}
	return nil
}

// Load reads and validates a custom check file.
func Load(path string) ([]scan.Check, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	checks, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return checks, nil
}

// Parse validates custom checks from YAML or JSON bytes.
func Parse(data []byte) ([]scan.Check, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var f File
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	seen := map[string]bool{}
	var out []scan.Check
	for i, s := range f.Checks {
		c, err := s.compile()
		if err != nil {
			label := s.Name
			if label == "" {
				label = fmt.Sprintf("#%d", i+1)
			}
			return nil, fmt.Errorf("check %s: %w", label, err)
		}
		if seen[c.Name] {
			return nil, fmt.Errorf("check %s: defined twice", c.Name)
		}
		seen[c.Name] = true
		out = append(out, c)
	}
	return out, nil
}

type compiled struct {
	Spec
	inType      reflect.Type
	params      []byte
	tokenIn     string
	tokenOut    string
	onlyRegions map[string]bool
	global      bool
}

func (s Spec) compile() (scan.Check, error) {
	if !nameRE.MatchString(s.Name) {
		return scan.Check{}, errors.New("name must be lowercase letters, digits and dashes")
	}
	if err := CheckOperation(s.Operation); err != nil {
		return scan.Check{}, err
	}
	proto, err := scan.ServiceClientPrototype(s.Service)
	if err != nil {
		return scan.Check{}, err
	}
	m := reflect.ValueOf(proto).MethodByName(s.Operation)
	if !m.IsValid() {
		return scan.Check{}, fmt.Errorf("service %s has no operation %s", s.Service, s.Operation)
	}
	mt := m.Type()
	if mt.NumIn() != 3 || mt.NumOut() != 2 || mt.In(1).Kind() != reflect.Pointer {
		return scan.Check{}, fmt.Errorf("%s.%s is not an API operation", s.Service, s.Operation)
	}
	c := compiled{Spec: s, inType: mt.In(1).Elem()}

	// Params must fit the operation's input exactly, so typos fail early.
	c.params = []byte("{}")
	if len(s.Params) > 0 {
		if c.params, err = json.Marshal(s.Params); err != nil {
			return scan.Check{}, fmt.Errorf("params: %w", err)
		}
	}
	if err := decodeInput(c.params, reflect.New(c.inType).Interface()); err != nil {
		return scan.Check{}, fmt.Errorf("params do not match %sInput: %w", s.Operation, err)
	}
	if s.Items == "" {
		return scan.Check{}, errors.New("items is required (the path to the list in the response)")
	}
	if first := strings.TrimSuffix(strings.Split(s.Items, ".")[0], "[]"); first != "" {
		out := mt.Out(0)
		if out.Kind() == reflect.Pointer {
			out = out.Elem()
		}
		if _, ok := out.FieldByNameFunc(func(n string) bool { return strings.EqualFold(n, first) }); !ok {
			return scan.Check{}, fmt.Errorf("items: %sOutput has no field %s", s.Operation, first)
		}
	}
	if s.ID == "" {
		return scan.Check{}, errors.New("id is required (the path to each item's identifier)")
	}

	if p := s.Paginate; p != nil {
		if p.Input == "" || p.Output == "" {
			return scan.Check{}, errors.New("paginate needs both input and output")
		}
		if !hasStringPtrField(c.inType, p.Input) {
			return scan.Check{}, fmt.Errorf("paginate.input: %sInput has no string field %s", s.Operation, p.Input)
		}
		c.tokenIn, c.tokenOut = p.Input, p.Output
	} else {
		for _, pair := range [][2]string{{"NextToken", "NextToken"}, {"Marker", "NextMarker"}, {"Marker", "Marker"}} {
			if hasStringPtrField(c.inType, pair[0]) {
				c.tokenIn, c.tokenOut = pair[0], pair[1]
				break
			}
		}
	}

	for _, w := range s.Where {
		if w.Path == "" {
			return scan.Check{}, errors.New("where: every filter needs a path")
		}
	}
	if p := s.Price; p != nil && p.Size != nil {
		switch strings.ToLower(p.Size.Unit) {
		case "", "bytes", "mb", "gb":
		default:
			return scan.Check{}, fmt.Errorf("price.size.unit %q: use bytes, mb or gb", p.Size.Unit)
		}
		if p.Size.Path == "" {
			return scan.Check{}, errors.New("price.size.path is required")
		}
	}

	switch r := s.Regions.(type) {
	case nil:
	case string:
		switch r {
		case "", "all":
		case "global":
			c.global = true
		default:
			c.onlyRegions = map[string]bool{r: true}
		}
	case []any:
		c.onlyRegions = map[string]bool{}
		for _, v := range r {
			c.onlyRegions[fmt.Sprint(v)] = true
		}
	default:
		return scan.Check{}, errors.New(`regions must be "all", "global" or a list of regions`)
	}

	desc := s.Description
	if desc == "" {
		desc = fmt.Sprintf("custom: %s %s", s.Service, s.Operation)
	}
	return scan.Check{Name: s.Name, Description: desc, Global: c.global, Custom: true, Run: c.run}, nil
}

func decodeInput(data []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(into)
}

func hasStringPtrField(t reflect.Type, name string) bool {
	f, ok := t.FieldByName(name)
	return ok && f.Type == reflect.TypeFor[*string]()
}

func (c compiled) run(ctx context.Context, cl scan.Clients, region string) ([]scan.Finding, error) {
	if c.onlyRegions != nil && !c.onlyRegions[region] {
		return nil, nil
	}
	// Checked again here so that nothing but a read can ever be called.
	if err := CheckOperation(c.Operation); err != nil {
		return nil, err
	}
	if cl.Generic == nil {
		return nil, errors.New("no client available for custom checks")
	}
	client, err := cl.Generic(c.Service)
	if err != nil {
		return nil, err
	}
	m := reflect.ValueOf(client).MethodByName(c.Operation)
	if !m.IsValid() {
		return nil, fmt.Errorf("service %s has no operation %s", c.Service, c.Operation)
	}
	in := reflect.New(c.inType)
	if err := decodeInput(c.params, in.Interface()); err != nil {
		return nil, err
	}
	findRegion := region
	if c.global {
		findRegion = "global"
	}
	var out []scan.Finding
	seenTokens := map[string]bool{}
	for page := 0; page < maxPages; page++ {
		res := m.Call([]reflect.Value{reflect.ValueOf(ctx), in})
		if e, _ := res[1].Interface().(error); e != nil {
			return out, e
		}
		raw, err := json.Marshal(res[0].Interface())
		if err != nil {
			return out, err
		}
		var doc any
		if err := json.Unmarshal(raw, &doc); err != nil {
			return out, err
		}
		for _, item := range Select(doc, c.Items) {
			if f, ok := c.finding(item, findRegion); ok {
				out = append(out, f)
			}
		}
		if c.tokenIn == "" {
			break
		}
		next := scalar(Select(doc, c.tokenOut))
		if next == "" || seenTokens[next] {
			break
		}
		seenTokens[next] = true
		in.Elem().FieldByName(c.tokenIn).Set(reflect.ValueOf(&next))
	}
	return out, nil
}

func (c compiled) finding(item any, region string) (scan.Finding, bool) {
	for _, w := range c.Where {
		v := Select(item, w.Path)
		s := scalar(v)
		if w.Exists != nil && (len(v) > 0 && s != "") != *w.Exists {
			return scan.Finding{}, false
		}
		if len(w.In) > 0 && !contains(w.In, s) {
			return scan.Finding{}, false
		}
		if len(w.NotIn) > 0 && contains(w.NotIn, s) {
			return scan.Finding{}, false
		}
	}
	kind := c.Kind
	if kind == "" {
		kind = c.Name
	}
	f := scan.Finding{
		Service: c.Service, Kind: kind, Region: region,
		ID:     scalar(Select(item, c.ID)),
		Name:   field(item, c.NamePath),
		State:  field(item, c.State),
		Detail: field(item, c.Detail),
		Note:   c.Note,
	}
	if c.Created != "" {
		if t, err := time.Parse(time.RFC3339, scalar(Select(item, c.Created))); err == nil {
			f.CreatedAt = &t
		}
	}
	if p := c.Price; p != nil {
		f.PriceKnown = true
		total := 0.0
		if p.MonthlyUSD != nil {
			total += *p.MonthlyUSD
		}
		if p.HourlyUSD != nil {
			total += pricing.Monthly(*p.HourlyUSD)
		}
		if sz := p.Size; sz != nil {
			n, ok := number(Select(item, sz.Path))
			if !ok {
				f.PriceKnown = false
			}
			switch strings.ToLower(sz.Unit) {
			case "", "bytes":
				n /= 1 << 30
			case "mb":
				n /= 1024
			}
			total += n * sz.USDPerGBMonth
		}
		if p.MultiplyBy != "" {
			n, ok := number(Select(item, p.MultiplyBy))
			if !ok {
				f.PriceKnown = false
			}
			total *= n
		}
		if !f.PriceKnown {
			total = 0
			f.Note = strings.TrimPrefix(f.Note+"; price field missing", "; ")
		}
		f.MonthlyUSD = total
	}
	return f, true
}

func field(item any, path string) string {
	if path == "" {
		return ""
	}
	return scalar(Select(item, path))
}

// Select walks a decoded JSON value. Paths are dot separated; a segment
// ending in [] steps into every element of a list, e.g.
// "Reservations[].Instances". A final list is flattened into its elements.
func Select(doc any, path string) []any {
	cur := []any{doc}
	if path == "" || path == "." {
		return flatten(cur)
	}
	for _, seg := range strings.Split(path, ".") {
		each := strings.HasSuffix(seg, "[]")
		seg = strings.TrimSuffix(seg, "[]")
		var next []any
		for _, v := range cur {
			if seg != "" {
				m, ok := v.(map[string]any)
				if !ok {
					continue
				}
				v, ok = lookup(m, seg)
				if !ok || v == nil {
					continue
				}
			}
			if each {
				if list, ok := v.([]any); ok {
					next = append(next, list...)
				}
				continue
			}
			next = append(next, v)
		}
		cur = next
	}
	return flatten(cur)
}

// lookup matches keys exactly, then case-insensitively.
func lookup(m map[string]any, key string) (any, bool) {
	if v, ok := m[key]; ok {
		return v, true
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return nil, false
}

func flatten(vs []any) []any {
	var out []any
	for _, v := range vs {
		if list, ok := v.([]any); ok {
			out = append(out, list...)
		} else {
			out = append(out, v)
		}
	}
	return out
}

func scalar(vs []any) string {
	var parts []string
	for _, v := range vs {
		switch x := v.(type) {
		case nil, map[string]any:
		case float64:
			if x == math.Trunc(x) && math.Abs(x) < 1e15 {
				parts = append(parts, fmt.Sprintf("%d", int64(x)))
			} else {
				parts = append(parts, fmt.Sprint(x))
			}
		default:
			parts = append(parts, fmt.Sprint(x))
		}
	}
	return strings.Join(parts, ",")
}

func number(vs []any) (float64, bool) {
	if len(vs) != 1 {
		return 0, false
	}
	switch x := vs[0].(type) {
	case float64:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
