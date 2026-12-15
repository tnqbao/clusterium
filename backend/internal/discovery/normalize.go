package discovery

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/tnqbao/clusterium/internal/model"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const assetAnnotationKey = "clusterium.io/asset"

// Normalize converts an allowlisted Kubernetes unstructured object into a model.Entity.
func Normalize(u *unstructured.Unstructured) (model.Entity, error) {
	if u == nil {
		return model.Entity{}, errors.New("discovery: nil unstructured object")
	}

	uid := string(u.GetUID())
	if uid == "" {
		return model.Entity{}, errors.New("discovery: object missing metadata.uid")
	}

	rawKind := u.GetKind()
	entity := model.Entity{
		UID:             uid,
		Kind:            normalizedKind(rawKind),
		ResourceKind:    rawKind,
		Name:            u.GetName(),
		Namespace:       u.GetNamespace(),
		ResourceVersion: u.GetResourceVersion(),
		Created:         u.GetCreationTimestamp().Time,
		Terminating:     u.GetDeletionTimestamp() != nil,
		AssetHint:       extractAssetHint(u),
	}

	if labels := u.GetLabels(); len(labels) > 0 {
		entity.Labels = maps.Clone(labels)
	}

	entity.OwnerUID = controllerOwnerUID(u)

	switch rawKind {
	case "Node":
		normalizeNode(u, &entity)
	case "Namespace":
		normalizeNamespace(u, &entity)
	case "Pod":
		normalizePod(u, &entity)
	case "Deployment", "StatefulSet", "ReplicaSet", "Rollout":
		normalizeReplicaWorkload(u, &entity)
	case "DaemonSet":
		normalizeDaemonSet(u, &entity)
	case "Job":
		normalizeJob(u, &entity)
	case "CronJob":
		normalizeCronJob(u, &entity)
	case "Service":
		normalizeService(u, &entity)
	case "EndpointSlice":
		normalizeEndpointSlice(u, &entity)
	case "Ingress":
		normalizeIngress(u, &entity)
	case "HorizontalPodAutoscaler":
		normalizeHPA(u, &entity)
	case "Event":
		normalizeEvent(u, &entity)
	case "Gateway":
		normalizeGateway(u, &entity)
	case "HTTPRoute", "GRPCRoute", "TCPRoute", "TLSRoute", "UDPRoute":
		normalizeGatewayRoute(u, &entity)
	default:
		return model.Entity{}, errors.New("discovery: object kind is not allowlisted")
	}

	return entity, nil
}

func normalizedKind(rawKind string) string {
	switch rawKind {
	case "Deployment", "ReplicaSet", "StatefulSet", "DaemonSet", "Job", "CronJob", "Rollout":
		return "Workload"
	case "HorizontalPodAutoscaler":
		return "HPA"
	default:
		return rawKind
	}
}

func extractAssetHint(u *unstructured.Unstructured) string {
	if ann := u.GetAnnotations(); len(ann) > 0 {
		if v := strings.TrimSpace(ann[assetAnnotationKey]); v != "" {
			return v
		}
	}
	if labels := u.GetLabels(); len(labels) > 0 {
		if v := strings.TrimSpace(labels[assetAnnotationKey]); v != "" {
			return v
		}
	}
	return ""
}

func controllerOwnerUID(u *unstructured.Unstructured) string {
	for _, ref := range u.GetOwnerReferences() {
		if ref.Controller != nil && *ref.Controller {
			return string(ref.UID)
		}
	}
	return ""
}

func normalizeNode(u *unstructured.Unstructured, e *model.Entity) {
	_, current := e.Labels["node-role.kubernetes.io/control-plane"]
	_, legacy := e.Labels["node-role.kubernetes.io/master"]
	role := current || legacy
	e.ControlPlane = &role
	if phase, ok, _ := unstructured.NestedString(u.Object, "status", "phase"); ok && phase != "" {
		e.Phase = phase
	}
	if ready, ok := conditionStatus(u.Object, "Ready"); ok {
		e.Ready = &ready
	}
	e.IPs = extractNodeIPs(u.Object)
}

func extractNodeIPs(obj map[string]any) []string {
	addrs, ok, _ := unstructured.NestedSlice(obj, "status", "addresses")
	if !ok {
		return nil
	}
	var ips []string
	for _, item := range addrs {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		typ, _, _ := unstructured.NestedString(m, "type")
		if typ != "InternalIP" && typ != "ExternalIP" {
			continue
		}
		if addr, _, _ := unstructured.NestedString(m, "address"); addr != "" {
			ips = appendUnique(ips, addr)
		}
	}
	return ips
}

func normalizeNamespace(u *unstructured.Unstructured, e *model.Entity) {
	if phase, ok, _ := unstructured.NestedString(u.Object, "status", "phase"); ok {
		e.Phase = phase
	}
}

func normalizePod(u *unstructured.Unstructured, e *model.Entity) {
	// Placement uses spec.nodeName only.
	if nodeName, ok, _ := unstructured.NestedString(u.Object, "spec", "nodeName"); ok {
		e.NodeName = nodeName
	}
	if hostNet, ok, _ := unstructured.NestedBool(u.Object, "spec", "hostNetwork"); ok {
		e.HostNetwork = hostNet
	}
	if sa, ok, _ := unstructured.NestedString(u.Object, "spec", "serviceAccountName"); ok && sa != "" {
		e.ServiceAccount = sa
	} else if sa, ok, _ := unstructured.NestedString(u.Object, "spec", "serviceAccount"); ok {
		e.ServiceAccount = sa
	}
	if phase, ok, _ := unstructured.NestedString(u.Object, "status", "phase"); ok {
		e.Phase = phase
	}
	if ready, ok := conditionStatus(u.Object, "Ready"); ok {
		e.Ready = &ready
	}

	e.IPs = appendSliceIPs(e.IPs, u.Object, "ip", "status", "podIPs")
	if len(e.IPs) == 0 {
		if ip, ok, _ := unstructured.NestedString(u.Object, "status", "podIP"); ok && ip != "" {
			e.IPs = []string{ip}
		}
	}

	e.Containers = extractPodContainers(u.Object)
	if !e.Terminating && e.Phase != "Succeeded" {
		e.PodFailure = currentPodFailure(u.Object)
	}
}

// Retain only a fixed category, never a raw reason, message or lastState.
// A Pod can still be Running when one of its containers is in backoff.
func currentPodFailure(obj map[string]any) string {
	failure := ""
	for _, key := range []string{"initContainerStatuses", "containerStatuses"} {
		raw, _, _ := unstructured.NestedFieldNoCopy(obj, "status", key)
		statuses, _ := raw.([]any)
		for _, item := range statuses {
			status, _ := item.(map[string]any)
			switch currentContainerFailure(status) {
			case "CrashLoopBackOff":
				return "CrashLoopBackOff"
			case "OOMKilled":
				failure = "OOMKilled"
			case "ContainerError":
				if failure == "" {
					failure = "ContainerError"
				}
			}
		}
	}
	return failure
}

func currentContainerFailure(status map[string]any) string {
	waiting, _, _ := unstructured.NestedString(status, "state", "waiting", "reason")
	if waiting == "CrashLoopBackOff" {
		return "CrashLoopBackOff"
	}
	reason, _, _ := unstructured.NestedString(status, "state", "terminated", "reason")
	if reason == "OOMKilled" {
		return "OOMKilled"
	}
	code, _, _ := unstructured.NestedInt64(status, "state", "terminated", "exitCode")
	if code != 0 || reason == "Error" {
		return "ContainerError"
	}
	return ""
}

func extractPodContainers(obj map[string]any) []model.Container {
	specImages, order := extractContainerSpecImages(obj)
	statuses, order := extractContainerStatuses(obj, specImages, order)
	if len(order) == 0 {
		return nil
	}

	out := make([]model.Container, 0, len(order))
	for _, name := range order {
		if c, ok := statuses[name]; ok {
			out = append(out, c)
			continue
		}
		out = append(out, model.Container{
			Name:  name,
			Image: specImages[name],
		})
	}
	return out
}

func extractContainerSpecImages(obj map[string]any) (map[string]string, []string) {
	specImages := make(map[string]string)
	var order []string
	rawSpec, ok, _ := unstructured.NestedSlice(obj, "spec", "containers")
	if !ok {
		return specImages, order
	}
	for _, item := range rawSpec {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _, _ := unstructured.NestedString(m, "name")
		if name == "" {
			continue
		}
		img, _, _ := unstructured.NestedString(m, "image")
		specImages[name] = img
		order = append(order, name)
	}
	return specImages, order
}

func extractContainerStatuses(
	obj map[string]any,
	specImages map[string]string,
	order []string,
) (map[string]model.Container, []string) {
	statuses := make(map[string]model.Container)
	rawStatus, ok, _ := unstructured.NestedSlice(obj, "status", "containerStatuses")
	if !ok {
		return statuses, order
	}
	for _, item := range rawStatus {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _, _ := unstructured.NestedString(m, "name")
		if name == "" {
			continue
		}
		if _, exists := specImages[name]; !exists {
			order = append(order, name)
		}
		statuses[name] = parseContainerStatus(m, name, specImages[name])
	}
	return statuses, order
}

func parseContainerStatus(m map[string]any, name, fallbackImage string) model.Container {
	img, _, _ := unstructured.NestedString(m, "image")
	if img == "" {
		img = fallbackImage
	}
	id, _, _ := unstructured.NestedString(m, "containerID")
	ready, _, _ := unstructured.NestedBool(m, "ready")
	restarts, _, _ := unstructured.NestedInt64(m, "restartCount")
	return model.Container{
		Name:     name,
		Image:    img,
		ID:       id,
		State:    containerState(m),
		Restarts: int32(restarts),
		Ready:    ready,
	}
}

func containerState(status map[string]any) string {
	stateMap, ok, _ := unstructured.NestedMap(status, "state")
	if !ok {
		return ""
	}
	for _, key := range []string{"running", "waiting", "terminated"} {
		if _, exists := stateMap[key]; exists {
			return key
		}
	}
	return ""
}

func normalizeHPA(u *unstructured.Unstructured, e *model.Entity) {
	if desired, ok, _ := unstructured.NestedInt64(u.Object, "status", "desiredReplicas"); ok {
		d := int32(desired)
		e.Desired = &d
	}
	if current, ok, _ := unstructured.NestedInt64(u.Object, "status", "currentReplicas"); ok {
		c := int32(current)
		e.Replicas = &c
	}
	if targetName, ok, _ := unstructured.NestedString(u.Object, "spec", "scaleTargetRef", "name"); ok {
		e.ServiceName = targetName
	}
}

func normalizeEvent(u *unstructured.Unstructured, e *model.Entity) {
	// Only reason in Phase and involved UID in OwnerUID; never retain message.
	if reason, ok, _ := unstructured.NestedString(u.Object, "reason"); ok {
		e.Phase = reason
	}
	if uid, ok, _ := unstructured.NestedString(u.Object, "involvedObject", "uid"); ok && uid != "" {
		e.OwnerUID = uid
	} else if uid, ok, _ := unstructured.NestedString(u.Object, "regarding", "uid"); ok && uid != "" {
		e.OwnerUID = uid
	}
}

func conditionStatus(obj map[string]any, condType string) (bool, bool) {
	conds, ok, _ := unstructured.NestedSlice(obj, "status", "conditions")
	if !ok {
		return false, false
	}
	for _, item := range conds {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		t, _, _ := unstructured.NestedString(m, "type")
		if t == condType {
			status, _, _ := unstructured.NestedString(m, "status")
			return status == "True", true
		}
	}
	return false, false
}

func appendSliceIPs(ips []string, obj map[string]any, field string, path ...string) []string {
	items, ok, _ := unstructured.NestedSlice(obj, path...)
	if !ok {
		return ips
	}
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if addr, _, _ := unstructured.NestedString(m, field); addr != "" {
			ips = appendUnique(ips, addr)
		}
	}
	return ips
}

func extractLoadBalancerIPs(obj map[string]any, ips *[]string) {
	*ips = appendSliceIPs(*ips, obj, "ip", "status", "loadBalancer", "ingress")
}

func appendUnique(slice []string, val string) []string {
	if slices.Contains(slice, val) {
		return slice
	}
	return append(slice, val)
}
