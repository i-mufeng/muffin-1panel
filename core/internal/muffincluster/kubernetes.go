package muffincluster

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"strings"
	"time"
)

type runCommand func(context.Context, ...string) ([]byte, error)

var commandSlots = make(chan struct{}, 4)

type boundedOutput struct{ buffer bytes.Buffer }

func (b *boundedOutput) Write(data []byte) (int, error) {
	if len(data) > (2<<20)-b.buffer.Len() {
		return 0, io.ErrShortBuffer
	}
	return b.buffer.Write(data)
}

func kubectl(ctx context.Context, args ...string) ([]byte, error) {
	select {
	case commandSlots <- struct{}{}:
		defer func() { <-commandSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	argv := append([]string{"--kubeconfig=/etc/rancher/k3s/k3s.yaml", "--request-timeout=4s"}, args...)
	cmd := exec.CommandContext(ctx, "/usr/local/bin/kubectl", argv...)
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/root", "LC_ALL=C"}
	cmd.WaitDelay = time.Second
	var buf boundedOutput
	cmd.Stdout = &buf
	// Neither stderr nor the raw response is returned to the browser or the audit log.
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return buf.buffer.Bytes(), nil
}

type metadata struct {
	Name              string
	Namespace         string
	UID               string
	ResourceVersion   string
	DeletionTimestamp *string
	Labels            map[string]string
	Annotations       json.RawMessage
}

type liveObject struct {
	Kind     string
	Metadata metadata
	Spec     struct {
		Unschedulable bool
		Paused        bool
		Replicas      *int
		Template      struct {
			Metadata metadata
			Spec     struct{ PriorityClassName string }
		}
	}
}

func (r rule) args(verb string) []string {
	if r.Namespace == "" {
		return []string{verb, "node", r.Name}
	}
	return []string{verb, "deployment.apps", r.Name, "--namespace=" + r.Namespace}
}

func inspect(ctx context.Context, run runCommand, target rule) (liveObject, bool) {
	raw, err := run(ctx, append(target.args("get"), "--output=json")...)
	var obj liveObject
	if err != nil || json.Unmarshal(raw, &obj) != nil {
		return liveObject{}, false
	}
	m := obj.Metadata
	if m.Name != target.Name || m.Namespace != target.Namespace || m.DeletionTimestamp != nil || !versionPattern.MatchString(m.ResourceVersion) || !versionPattern.MatchString(m.UID) {
		return liveObject{}, false
	}
	if target.Namespace == "" {
		return obj, obj.Kind == "Node"
	}
	if obj.Kind != "Deployment" || obj.Spec.Replicas == nil || *obj.Spec.Replicas < 0 || obj.Spec.Paused || strings.HasPrefix(obj.Spec.Template.Spec.PriorityClassName, "system-") {
		return liveObject{}, false
	}
	for _, labels := range []map[string]string{m.Labels, obj.Spec.Template.Metadata.Labels} {
		if labels["kubernetes.io/cluster-service"] == "true" || labels["kubernetes.io/bootstrapping"] != "" || labels["k8s-app"] != "" {
			return liveObject{}, false
		}
		for _, k := range []string{"app.kubernetes.io/name", "app.kubernetes.io/part-of", "component", "app"} {
			if protected(strings.ToLower(labels[k])) {
				return liveObject{}, false
			}
		}
	}
	return obj, true
}

type patchOp struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value any    `json:"value"`
}

// Compare the identity and version in the same API transaction as the
// change. A replaced object or concurrent update must not inherit consent.
func patch(ctx context.Context, run runCommand, target rule, a action, obj liveObject) error {
	change := patchOp{Op: "add"}
	switch a.Kind {
	case "cordon", "uncordon":
		change.Path = "/spec/unschedulable"
		change.Value = a.Kind == "cordon"
	case "restart":
		const key = "kubectl.kubernetes.io/restartedAt"
		stamp := time.Now().UTC().Format(time.RFC3339Nano)
		annotations := obj.Spec.Template.Metadata.Annotations
		if len(annotations) == 0 || bytes.Equal(annotations, []byte("null")) {
			change.Path = "/spec/template/metadata/annotations"
			change.Value = map[string]string{key: stamp}
		} else {
			change.Path = "/spec/template/metadata/annotations/kubectl.kubernetes.io~1restartedAt"
			change.Value = stamp
		}
	case "scale":
		change.Path = "/spec/replicas"
		change.Value = *a.Replicas
	default:
		return errInvalid
	}
	ops := []patchOp{
		{Op: "test", Path: "/metadata/uid", Value: obj.Metadata.UID},
		{Op: "test", Path: "/metadata/resourceVersion", Value: a.ResourceVersion},
		change,
	}
	data, err := json.Marshal(ops)
	if err != nil {
		return err
	}
	_, err = run(ctx, append(target.args("patch"), "--type=json", "--patch="+string(data), "--output=name")...)
	return err
}
