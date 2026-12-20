package muffincluster

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	samplePolicy = `{"enabled":true,"nodes":["one","two","three"],"deployments":[{"namespace":"apps","name":"web","restart":true,"minReplicas":1,"maxReplicas":2}]}`
	sampleNode   = `{"kind":"Node","metadata":{"name":"one","resourceVersion":"42","uid":"uid1"},"spec":{"unschedulable":false}}`
	sampleApp    = `{"kind":"Deployment","metadata":{"name":"web","namespace":"apps","uid":"uid2","resourceVersion":"42"},"spec":{"replicas":1,"template":{"metadata":{"annotations":{"existing":"keep"}}}}}`
	cordonReq    = `{"action":"cordon","name":"one","confirm":"one","resourceVersion":"42"}`
	scaleReq     = `{"action":"scale","namespace":"apps","name":"web","confirm":"apps/web","replicas":2,"resourceVersion":"42"}`
	restartReq   = `{"action":"restart","namespace":"apps","name":"web","confirm":"apps/web","resourceVersion":"42"}`
)

func mockRequest(raw string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	return req
}
func mockPolicy() (policy, bool) { return loadPolicy([]byte(samplePolicy)) }

func TestActionPolicy(t *testing.T) {
	for _, raw := range []string{
		"{}", `{"nodes":["one"]}`, `{"enabled":true,"nodes":["one","two","three","four"]}`,
		`{"enabled":true,"nodes":["one","one"]}`, `{"enabled":true,"nodes":["--help"]}`,
		`{"enabled":true,"nodes":["one"],"extra":true}`, `{"enabled":false,"enabled":true,"nodes":["one"]}`,
		strings.Replace(samplePolicy, `"apps"`, `"kube-system"`, 1),
		strings.Replace(samplePolicy, `"apps"`, `"default"`, 1),
		strings.Replace(samplePolicy, `"web"`, `"coredns"`, 1),
		strings.Replace(samplePolicy, `"maxReplicas":2`, `"maxReplicas":4`, 1),
		strings.Replace(samplePolicy, `"minReplicas":1`, `"minReplicas":0`, 1),
		strings.Replace(samplePolicy, `"restart":true`, `"restart":false,"restart":true`, 1),
	} {
		if _, ok := loadPolicy([]byte(raw)); ok {
			t.Errorf("accepted invalid policy %s", raw)
		}
	}
	if _, ok := loadPolicy([]byte(`{"enabled":true,"deployments":[{"namespace":"default","name":"nginx-test","restart":true}]}`)); !ok {
		t.Fatal("explicit test deployment rejected")
	}
}

func TestActionValidation(t *testing.T) {
	for _, body := range []string{
		cordonReq + "{}", cordonReq + strings.Repeat(" ", maxActionSize), "null", `{"action":"cordon"}`,
		strings.Replace(cordonReq, `"action"`, `"Action"`, 1),
		strings.Replace(cordonReq, `"cordon"`, `"drain"`, 1),
		strings.Replace(cordonReq, `"confirm":"one"`, `"confirm":"two"`, 1),
		strings.Replace(cordonReq, "{", `{"namespace":"apps",`, 1),
		strings.Replace(cordonReq, "{", `{"action":"cordon",`, 1),
		strings.Replace(cordonReq, "{", `{"flags":"test",`, 1),
		strings.Replace(scaleReq, "apps/web", "web", 1),
		strings.Replace(scaleReq, `"replicas":2`, `"replicas":0`, 1),
		strings.Replace(scaleReq, `"replicas":2`, `"replicas":4`, 1),
		strings.Replace(scaleReq, `"replicas":2`, `"replicas":null`, 1),
		strings.Replace(scaleReq, "scale", "restart", 1),
		strings.Replace(restartReq, "restart", "scale", 1),
	} {
		if _, ok := parseAction(mockRequest(body)); ok {
			t.Errorf("accepted invalid body %.100s", body)
		}
	}
	req := mockRequest(cordonReq)
	req.URL.RawQuery = "name=two"
	if _, ok := parseAction(req); ok {
		t.Fatal("accepted query")
	}
	req = mockRequest(cordonReq)
	req.Header.Set("Content-Type", "text/plain")
	if _, ok := parseAction(req); ok {
		t.Fatal("accepted non JSON request")
	}
}

func TestSubmitCAS(t *testing.T) {
	for _, tc := range []struct {
		kind, body, live, path string
		value                  any
	}{
		{"cordon", cordonReq, sampleNode, "/spec/unschedulable", true},
		{"uncordon", strings.Replace(cordonReq, "cordon", "uncordon", 1), strings.Replace(sampleNode, "false", "true", 1), "/spec/unschedulable", false},
		{"restart", restartReq, sampleApp, "/spec/template/metadata/annotations/kubectl.kubernetes.io~1restartedAt", nil},
		{"restart", restartReq, strings.Replace(sampleApp, `"annotations":{"existing":"keep"}`, `"labels":{}`, 1), "/spec/template/metadata/annotations", nil},
		{"scale", scaleReq, sampleApp, "/spec/replicas", float64(2)},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			calls, audits := 0, 0
			run := func(ctx context.Context, args ...string) ([]byte, error) {
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("no deadline")
				}
				calls++
				if calls == 1 {
					if args[0] != "get" || args[len(args)-1] != "--output=json" {
						t.Fatal("expected live verification")
					}
					return []byte(tc.live), nil
				}
				if args[0] != "patch" || args[len(args)-3] != "--type=json" || args[len(args)-1] != "--output=name" {
					t.Fatal("unexpected command")
				}
				if tc.kind == "scale" || tc.kind == "restart" {
					if strings.Join(args[:4], " ") != "patch deployment.apps web --namespace=apps" {
						t.Fatal("wrong deployment")
					}
				} else if strings.Join(args[:3], " ") != "patch node one" {
					t.Fatal("wrong node")
				}
				var ops []patchOp
				if json.Unmarshal([]byte(strings.TrimPrefix(args[len(args)-2], "--patch=")), &ops) != nil || len(ops) != 3 ||
					ops[0].Op != "test" || ops[0].Path != "/metadata/uid" || ops[1].Op != "test" || ops[1].Path != "/metadata/resourceVersion" || ops[1].Value != "42" ||
					ops[2].Op != "add" || ops[2].Path != tc.path || tc.value != nil && ops[2].Value != tc.value {
					t.Fatal("unexpected conditional patch")
				}
				return nil, nil
			}
			out, code := submit(mockRequest(tc.body), mockPolicy, run, func(kind, tag string, status int) {
				audits++
				if kind != tc.kind || len(tag) != 16 || status != 200 {
					t.Fatal("bad audit event")
				}
			})
			if code != 200 || out.Status != "submitted" || calls != 2 || audits != 1 {
				t.Fatalf("code=%d calls=%d audits=%d", code, calls, audits)
			}
		})
	}
}

func TestNoMutationOnRejection(t *testing.T) {
	for _, tc := range []struct {
		body, live string
		want       int
	}{
		{strings.ReplaceAll(cordonReq, "one", "four"), sampleNode, 403},
		{strings.Replace(scaleReq, `"replicas":2`, `"replicas":3`, 1), sampleApp, 403},
		{strings.ReplaceAll(cordonReq, "42", "43"), sampleNode, 409},
		{strings.ReplaceAll(cordonReq, "cordon", "uncordon"), sampleNode, 409},
		{scaleReq, "", 503},
		{scaleReq, strings.Replace(sampleApp, "apps", "other", 1), 503},
		{scaleReq, strings.Replace(sampleApp, `"replicas":1`, `"replicas":1,"paused":true`, 1), 503},
		{scaleReq, strings.Replace(sampleApp, `"uid":"uid2"`, `"uid":"uid2","labels":{"app":"coredns"}`, 1), 503},
	} {
		out, code := submit(mockRequest(tc.body), mockPolicy, func(_ context.Context, args ...string) ([]byte, error) {
			if args[0] != "get" {
				t.Fatal("unexpected mutation")
			}
			return []byte(tc.live), nil
		}, func(string, string, int) {})
		if code != tc.want || out.Status != "" {
			t.Fatalf("got status %d, want %d", code, tc.want)
		}
	}
	loads := 0
	_, code := submit(mockRequest(cordonReq), func() (policy, bool) {
		loads++
		if loads > 1 {
			return policy{}, false
		}
		return mockPolicy()
	}, func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] != "get" {
			t.Fatal("policy change ignored")
		}
		return []byte(sampleNode), nil
	}, func(string, string, int) {})
	if code != 403 {
		t.Fatal("revoked policy did not block change")
	}
}

func TestAvailable(t *testing.T) {
	p, _ := mockPolicy()
	c := capabilities(context.Background(), p, func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] != "get" {
			return nil, errInvalid
		}
		switch args[2] {
		case "one":
			return []byte(sampleNode), nil
		case "web":
			return []byte(sampleApp), nil
		}
		return nil, errors.New("unavailable")
	})
	data, _ := json.Marshal(c)
	if !c.Enabled || !c.Partial || len(c.Nodes) != 1 || len(c.Deployments) != 1 || !strings.Contains(string(data), `"maxReplicas":2`) || strings.Contains(string(data), "uid2") {
		t.Fatal("unexpected exposed capabilities")
	}
	disabled := capabilities(context.Background(), policy{}, nil)
	if disabled.Enabled || disabled.Nodes == nil || disabled.Deployments == nil {
		t.Fatal("invalid disabled response")
	}
}
