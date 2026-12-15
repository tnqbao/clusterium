package main

import (
	"context"
	"io"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	client "k8s.io/client-go/kubernetes/typed/core/v1"
)

const maxPods, maxLogs, maxLines = 100, 64 << 10, 100

type podsSource interface {
	list(context.Context, string) (*core.PodList, error)
	get(context.Context, string, string) (*core.Pod, error)
	logs(context.Context, string, string, core.PodLogOptions) (io.ReadCloser, error)
}

type kubePods struct{ client client.CoreV1Interface }

func (k kubePods) list(ctx context.Context, ns string) (*core.PodList, error) {
	return k.client.Pods(ns).List(ctx, meta.ListOptions{Limit: maxPods + 1})
}
func (k kubePods) get(ctx context.Context, ns, name string) (*core.Pod, error) {
	return k.client.Pods(ns).Get(ctx, name, meta.GetOptions{})
}
func (k kubePods) logs(ctx context.Context, ns, name string, o core.PodLogOptions) (io.ReadCloser, error) {
	return k.client.Pods(ns).GetLogs(name, &o).Stream(ctx)
}

type containerView struct {
	Name     string `json:"name"`
	Image    string `json:"image,omitempty"`
	Ready    bool   `json:"ready"`
	State    string `json:"state"`
	Restarts int32  `json:"restarts"`
}

type podView struct {
	Name       string          `json:"name"`
	UID        string          `json:"uid"`
	Namespace  string          `json:"namespace"`
	Node       string          `json:"node_name,omitempty"`
	Phase      core.PodPhase   `json:"phase,omitempty"`
	Failure    string          `json:"pod_failure,omitempty"`
	Ready      bool            `json:"ready"`
	Created    string          `json:"created,omitempty"`
	IPs        []string        `json:"ips"`
	Containers []containerView `json:"containers"`
}

func statusState(s core.ContainerStatus) (state, failure string) {
	switch {
	case s.State.Waiting != nil:
		if s.State.Waiting.Reason == "CrashLoopBackOff" {
			return "Waiting", "CrashLoopBackOff"
		}
		return "Waiting", ""
	case s.State.Terminated != nil:
		if s.State.Terminated.Reason == "OOMKilled" {
			return "Terminated", "OOMKilled"
		}
		if s.State.Terminated.ExitCode != 0 {
			return "Terminated", "ContainerError"
		}
		return "Terminated", ""
	case s.State.Running != nil:
		return "Running", ""
	}
	return "Unknown", ""
}

func viewPod(p *core.Pod) podView {
	v := podView{Name: p.Name, UID: string(p.UID), Namespace: p.Namespace, Node: p.Spec.NodeName, Phase: p.Status.Phase,
		Created: p.CreationTimestamp.UTC().Format("2006-01-02T15:04:05Z"), Containers: []containerView{}, IPs: []string{}}
	for _, c := range p.Status.Conditions {
		if c.Type == core.PodReady && c.Status == core.ConditionTrue {
			v.Ready = true
			break
		}
	}
	for _, ip := range p.Status.PodIPs {
		v.IPs = append(v.IPs, ip.IP)
	}
	states := make(map[string]core.ContainerStatus)
	for _, statuses := range [][]core.ContainerStatus{p.Status.ContainerStatuses, p.Status.InitContainerStatuses} {
		for _, s := range statuses {
			states[s.Name] = s
		}
	}
	for _, specs := range [][]core.Container{p.Spec.Containers, p.Spec.InitContainers} {
		for _, c := range specs {
			st := states[c.Name]
			state, failure := statusState(st)
			v.Containers = append(v.Containers, containerView{Name: c.Name, Image: c.Image, Ready: st.Ready, State: state, Restarts: st.RestartCount})
			if v.Failure == "" || failure == "CrashLoopBackOff" {
				v.Failure = failure
			}
		}
	}
	return v
}

func hasContainer(p *core.Pod, name string) bool {
	for _, specs := range [][]core.Container{p.Spec.Containers, p.Spec.InitContainers} {
		for _, c := range specs {
			if c.Name == name {
				return true
			}
		}
	}
	return false
}
