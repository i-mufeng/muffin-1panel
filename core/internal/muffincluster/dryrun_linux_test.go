package muffincluster

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// Opt-in installation check. No request in this test can persist a Kubernetes change.
func TestMuffinLiveDryRun(t *testing.T) {
	if os.Getenv("MUFFIN_VERIFY_DRY_RUN") != "1" {
		t.Skip("requires an installed CE policy")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	allowed := Available(ctx)
	if !allowed.Enabled || allowed.Partial {
		t.Fatalf("could not validate the entire policy")
	}
	dry := func(c context.Context, args ...string) ([]byte, error) {
		switch args[0] {
		case "get":
		case "patch":
			args = append(args, "--dry-run=server")
		default:
			t.Fatal("unexpected operation")
		}
		return kubectl(c, args...)
	}
	probe := func(data string) {
		r := httptest.NewRequest(http.MethodPost, "/api/v2/muffin-cluster/action", strings.NewReader(data)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		result, code := submit(r, systemPolicy, dry, func(string, string, int) {})
		if code != http.StatusOK || result.Status != "submitted" {
			t.Fatalf("server dry run failed: status %d", code)
		}
	}
	for _, n := range allowed.Nodes {
		kind := "cordon"
		if n.Unschedulable {
			kind = "uncordon"
		}
		probe(fmt.Sprintf(`{"action":%q,"name":%q,"confirm":%q,"resourceVersion":%q}`, kind, n.Name, n.Name, n.ResourceVersion))
	}
	restart, scale := 0, 0
	for _, d := range allowed.Deployments {
		args := fmt.Sprintf(`"namespace":%q,"name":%q,"confirm":%q,"resourceVersion":%q`, d.Namespace, d.Name, d.Namespace+"/"+d.Name, d.ResourceVersion)
		if d.Restart {
			probe(`{"action":"restart",` + args + `}`)
			restart++
		}
		if d.MaxReplicas > d.MinReplicas {
			count := d.MinReplicas
			if count == d.Replicas {
				count = d.MaxReplicas
			}
			probe(fmt.Sprintf(`{"action":"scale",%s,"replicas":%d}`, args, count))
			scale++
		}
	}
	t.Logf("server dry run verified %d nodes, %d restarts, %d scaling targets", len(allowed.Nodes), restart, scale)
}
