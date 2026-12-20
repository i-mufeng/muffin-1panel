package muffincluster

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxPolicySize = 16 << 10
	maxActionSize = 2048
)

var (
	errInvalid     = errors.New("invalid cluster action or policy")
	labelPattern   = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	versionPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
)

type policy struct {
	enabled     bool
	nodes       []string
	deployments []rule
}

type rule struct {
	Namespace   string `json:"namespace"`
	Name        string `json:"name"`
	Restart     bool   `json:"restart"`
	MinReplicas int    `json:"minReplicas"`
	MaxReplicas int    `json:"maxReplicas"`
}

// Require exact, unique JSON field names. encoding/json alone accepts
// duplicate and case-insensitive keys, and null for non-pointer values.
func exactObject(data []byte, fields map[string]any) error {
	if !utf8.Valid(data) {
		return errInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return errInvalid
	}
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil {
			return errInvalid
		}
		var raw json.RawMessage
		if dec.Decode(&raw) != nil || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, fields[name]) != nil {
			return errInvalid
		}
		delete(fields, name)
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return errInvalid
	}
	if _, err := dec.Token(); err != io.EOF {
		return errInvalid
	}
	return nil
}

func validName(name string) bool {
	if len(name) > 253 {
		return false
	}
	for _, s := range strings.Split(name, ".") {
		if len(s) > 63 || !labelPattern.MatchString(s) {
			return false
		}
	}
	return true
}

// System namespaces and infrastructure workloads are never eligible,
// even if accidentally added to the local allowlist.
func protected(name string) bool {
	for _, prefix := range []string{"kube", "kubernetes", "cattle", "rancher", "cert-manager", "calico", "cilium", "flannel", "metrics-server", "coredns", "local-path", "traefik", "ingress-nginx", "nginx-ingress", "svclb", "helm-install", "longhorn", "metallb", "rook", "openebs", "tigera", "istio", "linkerd", "flux", "argocd", "k3s", "system", "etcd", "node-exporter", "kubelet"} {
		if name == prefix || strings.HasPrefix(name, prefix+"-") {
			return true
		}
	}
	return strings.HasSuffix(name, "-system")
}

func (r *rule) UnmarshalJSON(data []byte) error {
	var min *int
	err := exactObject(data, map[string]any{"namespace": &r.Namespace, "name": &r.Name, "restart": &r.Restart, "minReplicas": &min, "maxReplicas": &r.MaxReplicas})
	if err != nil || !validName(r.Name) || !labelPattern.MatchString(r.Namespace) || len(r.Namespace) > 63 || protected(r.Namespace) || protected(r.Name) ||
		(r.Namespace == "default" && r.Name != "nginx-test") {
		return errInvalid
	}
	if min != nil {
		r.MinReplicas = *min
	} else if r.MaxReplicas > 0 {
		r.MinReplicas = 1
	}
	if r.MaxReplicas == 0 && r.MinReplicas == 0 && r.Restart {
		return nil
	}
	if r.MinReplicas < 1 || r.MinReplicas > r.MaxReplicas || r.MaxReplicas > 3 {
		return errInvalid
	}
	return nil
}

func loadPolicy(data []byte) (policy, bool) {
	var p policy
	if len(data) > maxPolicySize || exactObject(data, map[string]any{"enabled": &p.enabled, "nodes": &p.nodes, "deployments": &p.deployments}) != nil || !p.enabled ||
		len(p.nodes) > 3 || len(p.deployments) > 24 || len(p.nodes)+len(p.deployments) == 0 {
		return policy{}, false
	}
	seen := map[string]bool{}
	for _, n := range p.nodes {
		if !validName(n) || seen[n] {
			return policy{}, false
		}
		seen[n] = true
	}
	for _, d := range p.deployments {
		key := d.Namespace + "/" + d.Name
		if seen[key] {
			return policy{}, false
		}
		seen[key] = true
	}
	return p, true
}
