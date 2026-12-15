package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	autoscaling "k8s.io/api/autoscaling/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	apps "k8s.io/client-go/kubernetes/typed/apps/v1"
	client "k8s.io/client-go/kubernetes/typed/core/v1"
)

type kubeScoped struct {
	core client.CoreV1Interface
	apps apps.AppsV1Interface
}

const maxRows = 100

func (k kubeScoped) deployments(ctx context.Context, ns string) (*appsv1.DeploymentList, error) {
	return k.apps.Deployments(ns).List(ctx, meta.ListOptions{Limit: maxRows + 1})
}
func (k kubeScoped) services(ctx context.Context, ns string) (*core.ServiceList, error) {
	return k.core.Services(ns).List(ctx, meta.ListOptions{Limit: maxRows + 1})
}
func (k kubeScoped) events(ctx context.Context, ns string) (*core.EventList, error) {
	return k.core.Events(ns).List(ctx, meta.ListOptions{Limit: maxRows + 1})
}
func (k kubeScoped) getDeployment(ctx context.Context, ns, name string) (*appsv1.Deployment, error) {
	return k.apps.Deployments(ns).Get(ctx, name, meta.GetOptions{})
}

func (k kubeScoped) getStatefulSet(ctx context.Context, ns, name string) (*appsv1.StatefulSet, error) {
	return k.apps.StatefulSets(ns).Get(ctx, name, meta.GetOptions{})
}

// The client never submits a Kubernetes patch. The server creates the only
// permitted change and repeats the identity/revision preconditions at the API.
func (k kubeScoped) mutate(ctx context.Context, p workloadPlan, now time.Time) error {
	if p.Kind == deploymentKind && p.Action == "scale" {
		m := meta.ObjectMeta{Name: p.Name, Namespace: p.Namespace, UID: types.UID(p.UID), ResourceVersion: p.Version}
		_, err := k.apps.Deployments(p.Namespace).UpdateScale(ctx, p.Name, &autoscaling.Scale{ObjectMeta: m, Spec: autoscaling.ScaleSpec{Replicas: p.Replicas}}, meta.UpdateOptions{FieldManager: "clusterium-console"})
		return err
	}
	if p.Action != "restart" {
		return errors.New("unsupported workload operation")
	}
	b, err := json.Marshal(map[string]any{
		"metadata": map[string]string{"uid": p.UID, "resourceVersion": p.Version},
		"spec": map[string]any{"template": map[string]any{"metadata": map[string]any{"annotations": map[string]string{
			"kubectl.kubernetes.io/restartedAt": now.UTC().Format(time.RFC3339Nano),
		}}}},
	})
	if err != nil {
		return err
	}
	options := meta.PatchOptions{FieldManager: "clusterium-console"}
	switch p.Kind {
	case deploymentKind:
		_, err = k.apps.Deployments(p.Namespace).Patch(ctx, p.Name, types.MergePatchType, b, options)
	case statefulSetKind:
		_, err = k.apps.StatefulSets(p.Namespace).Patch(ctx, p.Name, types.MergePatchType, b, options)
	default:
		return errors.New("unsupported workload kind")
	}
	return err
}

type deploymentRow struct {
	Name       string `json:"name"`
	Namespace  string `json:"namespace"`
	Replicas   int32  `json:"replicas"`
	Ready      int32  `json:"readyReplicas"`
	Available  int32  `json:"availableReplicas"`
	CanRestart bool   `json:"canRestart"`
	CanScale   bool   `json:"canScale"`
}

type portRow struct {
	Port     int32         `json:"port"`
	Protocol core.Protocol `json:"protocol"`
}
type serviceRow struct {
	Name      string           `json:"name"`
	Namespace string           `json:"namespace"`
	Type      core.ServiceType `json:"type"`
	Ports     []portRow        `json:"ports"`
}

type eventRow struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Type      string `json:"type"`
	Reason    string `json:"reason"`
	Kind      string `json:"kind"`
	Object    string `json:"object"`
	Count     int32  `json:"count"`
	LastSeen  string `json:"lastSeen"`
}

func (g *scopedOps) read(w http.ResponseWriter, r *http.Request, ns, kind string) {
	var items any
	var more bool
	var err error
	switch kind {
	case "deployments":
		items, more, err = g.deploymentRows(r.Context(), ns)
	case "services":
		items, more, err = g.serviceRows(r.Context(), ns)
	case "events":
		items, more, err = g.eventRows(r.Context(), ns)
	default:
		problem(w, "Unsupported kind", 404)
		return
	}
	if err != nil {
		actionFailure(w, err)
		return
	}
	reply(w, map[string]any{"items": items, "truncated": more})
}

func (g *scopedOps) deploymentRows(ctx context.Context, ns string) ([]deploymentRow, bool, error) {
	list, err := g.src.deployments(ctx, ns)
	if err != nil {
		return nil, false, err
	}
	out := make([]deploymentRow, 0, min(len(list.Items), maxRows))
	for i := 0; i < min(len(list.Items), maxRows); i++ {
		d := &list.Items[i]
		if d.Namespace != ns || d.Spec.Replicas == nil {
			continue
		}
		valid := d.DeletionTimestamp == nil
		out = append(out, deploymentRow{d.Name, ns, *d.Spec.Replicas, d.Status.ReadyReplicas, d.Status.AvailableReplicas,
			valid && !d.Spec.Paused && g.allowed(deploymentKind, ns, d.Name, "restart"), valid && g.allowed(deploymentKind, ns, d.Name, "scale")})
	}
	return out, len(list.Items) > maxRows || list.Continue != "", nil
}

func (g *scopedOps) serviceRows(ctx context.Context, ns string) ([]serviceRow, bool, error) {
	list, err := g.src.services(ctx, ns)
	if err != nil {
		return nil, false, err
	}
	more := len(list.Items) > maxRows || list.Continue != ""
	out := make([]serviceRow, 0, min(len(list.Items), maxRows))
	for i := 0; i < min(len(list.Items), maxRows); i++ {
		s := &list.Items[i]
		if s.Namespace != ns {
			continue
		}
		ports := make([]portRow, 0, min(len(s.Spec.Ports), 16))
		if len(s.Spec.Ports) > 16 {
			more = true
		}
		for _, p := range s.Spec.Ports[:min(len(s.Spec.Ports), 16)] {
			ports = append(ports, portRow{p.Port, p.Protocol})
		}
		out = append(out, serviceRow{s.Name, ns, s.Spec.Type, ports})
	}
	return out, more, nil
}

// Event messages can embed application values. Expose only summary fields of
// known resources in the selected namespace, never arbitrary message bodies.
func (g *scopedOps) eventRows(ctx context.Context, ns string) ([]eventRow, bool, error) {
	list, err := g.src.events(ctx, ns)
	if err != nil {
		return nil, false, err
	}
	out := make([]eventRow, 0, min(len(list.Items), maxRows))
	for i := 0; i < min(len(list.Items), maxRows); i++ {
		e := &list.Items[i]
		ref := e.InvolvedObject
		if e.Namespace != ns || ref.Namespace != ns || len(ref.Name) > 253 || len(e.Reason) > 128 || len(e.Type) > 32 ||
			strings.ContainsAny(e.Reason+ref.Name+e.Type, "\r\n\t\x1b") {
			continue
		}
		switch ref.Kind {
		case "Deployment", "Service", "Pod", "ReplicaSet", "StatefulSet", "DaemonSet", "Job", "CronJob", "Ingress":
		default:
			continue
		}
		t, count := e.LastTimestamp.Time, e.Count
		if e.Series != nil {
			t, count = e.Series.LastObservedTime.Time, e.Series.Count
		}
		if t.IsZero() {
			t = e.EventTime.Time
		}
		if t.IsZero() {
			t = e.CreationTimestamp.Time
		}
		out = append(out, eventRow{e.Name, ns, e.Type, e.Reason, ref.Kind, ref.Name, max(count, 1), t.UTC().Format(time.RFC3339)})
	}
	return out, len(list.Items) > maxRows || list.Continue != "", nil
}
