package muffincluster

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
)

type action struct {
	Kind            string
	Name            string
	Namespace       string
	Confirm         string
	ResourceVersion string
	Replicas        *int
}

type nodeInfo struct {
	Name            string `json:"name"`
	Unschedulable   bool   `json:"unschedulable"`
	ResourceVersion string `json:"resourceVersion"`
}
type deploymentInfo struct {
	rule
	Replicas        int    `json:"replicas"`
	ResourceVersion string `json:"resourceVersion"`
}

type Capabilities struct {
	Enabled     bool             `json:"enabled"`
	Partial     bool             `json:"partial"`
	Nodes       []nodeInfo       `json:"nodes"`
	Deployments []deploymentInfo `json:"deployments"`
}

func Available(ctx context.Context) Capabilities {
	p, _ := systemPolicy()
	return capabilities(ctx, p, kubectl)
}

func capabilities(ctx context.Context, p policy, run runCommand) Capabilities {
	result := Capabilities{Enabled: p.enabled, Nodes: []nodeInfo{}, Deployments: []deploymentInfo{}}
	if !p.enabled {
		return result
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	targets := make([]rule, 0, len(p.nodes)+len(p.deployments))
	for _, n := range p.nodes {
		targets = append(targets, rule{Name: n})
	}
	targets = append(targets, p.deployments...)
	states := make([]liveObject, len(targets))
	var wg sync.WaitGroup
	for i, r := range targets {
		wg.Go(func() {
			if obj, ok := inspect(ctx, run, r); ok {
				states[i] = obj
			}
		})
	}
	wg.Wait()
	for i, r := range targets {
		obj := states[i]
		if obj.Metadata.UID == "" {
			result.Partial = true
			continue
		}
		if r.Namespace == "" {
			result.Nodes = append(result.Nodes, nodeInfo{r.Name, obj.Spec.Unschedulable, obj.Metadata.ResourceVersion})
		} else {
			result.Deployments = append(result.Deployments, deploymentInfo{r, *obj.Spec.Replicas, obj.Metadata.ResourceVersion})
		}
	}
	return result
}

func parseAction(req *http.Request) (action, bool) {
	var a action
	if req.Method != http.MethodPost || req.URL.RawQuery != "" || req.URL.ForceQuery || len(req.Header.Values("Content-Type")) != 1 ||
		req.Header.Get("Content-Encoding") != "" || req.Body == nil || req.ContentLength > maxActionSize {
		return action{}, false
	}
	media, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(params) > 1 || (len(params) == 1 && !strings.EqualFold(params["charset"], "utf-8")) {
		return action{}, false
	}
	data, err := io.ReadAll(io.LimitReader(req.Body, maxActionSize+1))
	var ns *string
	if err != nil || len(data) > maxActionSize || exactObject(data, map[string]any{"action": &a.Kind, "name": &a.Name, "namespace": &ns, "confirm": &a.Confirm, "resourceVersion": &a.ResourceVersion, "replicas": &a.Replicas}) != nil ||
		!validName(a.Name) || !versionPattern.MatchString(a.ResourceVersion) {
		return action{}, false
	}
	switch a.Kind {
	case "cordon", "uncordon":
		if ns != nil || a.Replicas != nil || a.Confirm != a.Name {
			return action{}, false
		}
	case "restart", "scale":
		if ns == nil || len(*ns) > 63 || !labelPattern.MatchString(*ns) || a.Confirm != *ns+"/"+a.Name {
			return action{}, false
		}
		a.Namespace = *ns
		if (a.Kind == "scale") != (a.Replicas != nil) || a.Replicas != nil && (*a.Replicas < 1 || *a.Replicas > 3) {
			return action{}, false
		}
	default:
		return action{}, false
	}
	return a, true
}

func (p policy) authorize(a action) (rule, bool) {
	if !p.enabled {
		return rule{}, false
	}
	if a.Namespace == "" {
		for _, node := range p.nodes {
			if a.Name == node && (a.Kind == "cordon" || a.Kind == "uncordon") {
				return rule{Name: node}, true
			}
		}
	} else {
		for _, d := range p.deployments {
			if a.Namespace != d.Namespace || a.Name != d.Name {
				continue
			}
			switch a.Kind {
			case "restart":
				return d, d.Restart
			case "scale":
				return d, a.Replicas != nil && *a.Replicas >= d.MinReplicas && *a.Replicas <= d.MaxReplicas
			}
		}
	}
	return rule{}, false
}

type Submission struct {
	Action    string `json:"action"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
	Status    string `json:"status"`
}

// Submit is only called after session, origin and CSRF verification.
func Submit(req *http.Request, audit func(string, string, int)) (Submission, int) {
	return submit(req, systemPolicy, kubectl, audit)
}

func submit(req *http.Request, load func() (policy, bool), run runCommand, audit func(string, string, int)) (out Submission, code int) {
	kind, tag := "invalid", "-"
	defer func() { audit(kind, tag, code) }()
	a, ok := parseAction(req)
	if !ok {
		return out, http.StatusBadRequest
	}
	kind = a.Kind
	hash := sha256.Sum256([]byte(a.Confirm))
	tag = fmt.Sprintf("%x", hash[:8])
	p, enabled := load()
	target, allowed := p.authorize(a)
	if !enabled || !allowed {
		return out, http.StatusForbidden
	}
	ctx, cancel := context.WithTimeout(req.Context(), 11*time.Second)
	defer cancel()
	obj, ok := inspect(ctx, run, target)
	if !ok {
		return out, http.StatusServiceUnavailable
	}
	if obj.Metadata.ResourceVersion != a.ResourceVersion ||
		(a.Kind == "cordon" && obj.Spec.Unschedulable) || (a.Kind == "uncordon" && !obj.Spec.Unschedulable) ||
		(a.Kind == "scale" && *obj.Spec.Replicas == *a.Replicas) {
		return out, http.StatusConflict
	}
	// A policy change while the API was consulted must take effect before patching.
	latest, enabled := load()
	current, allowed := latest.authorize(a)
	if !enabled || !allowed || current != target {
		return out, http.StatusForbidden
	}
	if err := patch(ctx, run, target, a, obj); err != nil {
		return out, http.StatusServiceUnavailable
	}
	return Submission{a.Kind, a.Name, a.Namespace, "submitted"}, http.StatusOK
}
