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
	if phase, ok, _ := unstructured.NestedString(u.Object, "status", "phase"); ok && phase != "" {
		e.Phase = phase
	}
	if ready, ok := conditionStatus(u.Object, "Ready"); ok {
		e.Ready = &ready
	}
	addrs, ok, _ := unstructured.NestedSlice(u.Object, "status", "addresses")
	if !ok {
		return
	}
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
			e.IPs = appendUnique(e.IPs, addr)
		}
	}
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

	if podIPs, ok, _ := unstructured.NestedSlice(u.Object, "status", "podIPs"); ok {
		for _, item := range podIPs {
			if m, ok := item.(map[string]any); ok {
				if ip, _, _ := unstructured.NestedString(m, "ip"); ip != "" {
					e.IPs = appendUnique(e.IPs, ip)
				}
			}
		}
	}
	if len(e.IPs) == 0 {
		if ip, ok, _ := unstructured.NestedString(u.Object, "status", "podIP"); ok && ip != "" {
			e.IPs = []string{ip}
		}
	}

	e.Containers = extractPodContainers(u.Object)
}

func extractPodContainers(obj map[string]any) []model.Container {
	specContainers := make(map[string]string)
	var order []string
	if rawSpec, ok, _ := unstructured.NestedSlice(obj, "spec", "containers"); ok {
		for _, item := range rawSpec {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, _, _ := unstructured.NestedString(m, "name")
			img, _, _ := unstructured.NestedString(m, "image")
			if name != "" {
				specContainers[name] = img
				order = append(order, name)
			}
		}
	}

	statuses := make(map[string]model.Container)
	if rawStatus, ok, _ := unstructured.NestedSlice(obj, "status", "containerStatuses"); ok {
		for _, item := range rawStatus {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name, _, _ := unstructured.NestedString(m, "name")
			if name == "" {
				continue
			}
			if _, exists := specContainers[name]; !exists {
				order = append(order, name)
			}
			img, _, _ := unstructured.NestedString(m, "image")
			if img == "" {
				img = specContainers[name]
			}
			id, _, _ := unstructured.NestedString(m, "containerID")
			ready, _, _ := unstructured.NestedBool(m, "ready")
			restarts, _, _ := unstructured.NestedInt64(m, "restartCount")
			statuses[name] = model.Container{
				Name:     name,
				Image:    img,
				ID:       id,
				State:    containerState(m),
				Restarts: int32(restarts),
				Ready:    ready,
			}
		}
	}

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
			Image: specContainers[name],
		})
	}
	return out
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

func normalizeReplicaWorkload(u *unstructured.Unstructured, e *model.Entity) {
	if desired, ok, _ := unstructured.NestedInt64(u.Object, "spec", "replicas"); ok {
		d := int32(desired)
		e.Desired = &d
	}
	if readyReps, ok, _ := unstructured.NestedInt64(u.Object, "status", "readyReplicas"); ok {
		r := int32(readyReps)
		e.Replicas = &r
	} else if reps, ok, _ := unstructured.NestedInt64(u.Object, "status", "replicas"); ok {
		r := int32(reps)
		e.Replicas = &r
	}
	if updated, ok, _ := unstructured.NestedInt64(u.Object, "status", "updatedReplicas"); ok {
		uVal := int32(updated)
		e.Updated = &uVal
	}
	if e.Desired != nil && e.Replicas != nil {
		ready := *e.Replicas >= *e.Desired
		e.Ready = &ready
	}
	e.Selector = extractSelector(u.Object)
	e.Containers = extractTemplateContainers(u.Object, "spec", "template", "spec", "containers")
}

func normalizeDaemonSet(u *unstructured.Unstructured, e *model.Entity) {
	if desired, ok, _ := unstructured.NestedInt64(u.Object, "status", "desiredNumberScheduled"); ok {
		d := int32(desired)
		e.Desired = &d
	}
	if readyReps, ok, _ := unstructured.NestedInt64(u.Object, "status", "numberReady"); ok {
		r := int32(readyReps)
		e.Replicas = &r
	}
	if updated, ok, _ := unstructured.NestedInt64(u.Object, "status", "updatedNumberScheduled"); ok {
		uVal := int32(updated)
		e.Updated = &uVal
	}
	if e.Desired != nil && e.Replicas != nil {
		ready := *e.Replicas >= *e.Desired
		e.Ready = &ready
	}
	e.Selector = extractSelector(u.Object)
	e.Containers = extractTemplateContainers(u.Object, "spec", "template", "spec", "containers")
}

func normalizeJob(u *unstructured.Unstructured, e *model.Entity) {
	if comp, ok, _ := unstructured.NestedInt64(u.Object, "spec", "completions"); ok {
		d := int32(comp)
		e.Desired = &d
	} else if par, ok, _ := unstructured.NestedInt64(u.Object, "spec", "parallelism"); ok {
		d := int32(par)
		e.Desired = &d
	}
	if succeeded, ok, _ := unstructured.NestedInt64(u.Object, "status", "succeeded"); ok {
		r := int32(succeeded)
		e.Replicas = &r
	}
	if complete, ok := conditionStatus(u.Object, "Complete"); ok {
		e.Ready = &complete
	} else if e.Desired != nil && e.Replicas != nil {
		ready := *e.Replicas >= *e.Desired
		e.Ready = &ready
	}
	e.Selector = extractSelector(u.Object)
	e.Containers = extractTemplateContainers(u.Object, "spec", "template", "spec", "containers")
}

func normalizeCronJob(u *unstructured.Unstructured, e *model.Entity) {
	if suspend, ok, _ := unstructured.NestedBool(u.Object, "spec", "suspend"); ok {
		ready := !suspend
		e.Ready = &ready
	}
	e.Containers = extractTemplateContainers(u.Object, "spec", "jobTemplate", "spec", "template", "spec", "containers")
}

func extractTemplateContainers(obj map[string]any, path ...string) []model.Container {
	raw, ok, _ := unstructured.NestedSlice(obj, path...)
	if !ok || len(raw) == 0 {
		return nil
	}
	out := make([]model.Container, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _, _ := unstructured.NestedString(m, "name")
		img, _, _ := unstructured.NestedString(m, "image")
		if name != "" || img != "" {
			out = append(out, model.Container{Name: name, Image: img})
		}
	}
	return out
}

func extractSelector(obj map[string]any) map[string]string {
	if matchLabels, ok, _ := unstructured.NestedStringMap(obj, "spec", "selector", "matchLabels"); ok && len(matchLabels) > 0 {
		return matchLabels
	}
	if flat, ok, _ := unstructured.NestedStringMap(obj, "spec", "selector"); ok && len(flat) > 0 {
		return flat
	}
	return nil
}

func normalizeService(u *unstructured.Unstructured, e *model.Entity) {
	if svcType, ok, _ := unstructured.NestedString(u.Object, "spec", "type"); ok {
		e.ServiceType = svcType
	}
	if extName, ok, _ := unstructured.NestedString(u.Object, "spec", "externalName"); ok {
		e.ExternalName = extName
	}
	if sel, ok, _ := unstructured.NestedStringMap(u.Object, "spec", "selector"); ok && len(sel) > 0 {
		e.Selector = sel
	}
	if clusterIP, ok, _ := unstructured.NestedString(u.Object, "spec", "clusterIP"); ok && clusterIP != "" && clusterIP != "None" {
		e.IPs = appendUnique(e.IPs, clusterIP)
	}
	if clusterIPs, ok, _ := unstructured.NestedStringSlice(u.Object, "spec", "clusterIPs"); ok {
		for _, ip := range clusterIPs {
			if ip != "" && ip != "None" {
				e.IPs = appendUnique(e.IPs, ip)
			}
		}
	}
	if extIPs, ok, _ := unstructured.NestedStringSlice(u.Object, "spec", "externalIPs"); ok {
		for _, ip := range extIPs {
			if ip != "" {
				e.IPs = appendUnique(e.IPs, ip)
			}
		}
	}
	extractLoadBalancerIPs(u.Object, &e.IPs)

	if ports, ok, _ := unstructured.NestedSlice(u.Object, "spec", "ports"); ok {
		for _, item := range ports {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			portNum, _, _ := unstructured.NestedInt64(m, "port")
			nodePort, _, _ := unstructured.NestedInt64(m, "nodePort")
			proto, _, _ := unstructured.NestedString(m, "protocol")
			if proto == "" {
				proto = "TCP"
			}
			e.Ports = append(e.Ports, model.Port{
				Protocol: proto,
				Port:     int32(portNum),
				NodePort: int32(nodePort),
			})
		}
	}
}

func normalizeEndpointSlice(u *unstructured.Unstructured, e *model.Entity) {
	if labels := u.GetLabels(); len(labels) > 0 {
		e.ServiceName = labels["kubernetes.io/service-name"]
	}

	if rawEndpoints, ok, _ := unstructured.NestedSlice(u.Object, "endpoints"); ok {
		for _, item := range rawEndpoints {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			addrs, _, _ := unstructured.NestedStringSlice(m, "addresses")
			if len(addrs) == 0 {
				continue
			}
			var readyPtr *bool
			if ready, ok, _ := unstructured.NestedBool(m, "conditions", "ready"); ok {
				r := ready
				readyPtr = &r
			}
			nodeName, _, _ := unstructured.NestedString(m, "nodeName")
			targetUID, _, _ := unstructured.NestedString(m, "targetRef", "uid")
			for _, addr := range addrs {
				if addr == "" {
					continue
				}
				e.Endpoints = append(e.Endpoints, model.Endpoint{
					IP:        addr,
					TargetUID: targetUID,
					NodeName:  nodeName,
					Ready:     readyPtr,
				})
			}
		}
	}

	if rawPorts, ok, _ := unstructured.NestedSlice(u.Object, "ports"); ok {
		for _, item := range rawPorts {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			portNum, _, _ := unstructured.NestedInt64(m, "port")
			if portNum == 0 {
				continue
			}
			proto, _, _ := unstructured.NestedString(m, "protocol")
			if proto == "" {
				proto = "TCP"
			}
			e.Ports = append(e.Ports, model.Port{
				Protocol: proto,
				Port:     int32(portNum),
			})
		}
	}
}

func normalizeIngress(u *unstructured.Unstructured, e *model.Entity) {
	extractLoadBalancerIPs(u.Object, &e.IPs)

	if name, ok, _ := unstructured.NestedString(u.Object, "spec", "defaultBackend", "service", "name"); ok && name != "" {
		e.Backends = appendUnique(e.Backends, name)
	} else if name, ok, _ := unstructured.NestedString(u.Object, "spec", "backend", "serviceName"); ok && name != "" {
		e.Backends = appendUnique(e.Backends, name)
	}

	rules, ok, _ := unstructured.NestedSlice(u.Object, "spec", "rules")
	if !ok {
		return
	}
	for _, r := range rules {
		rm, ok := r.(map[string]any)
		if !ok {
			continue
		}
		paths, ok, _ := unstructured.NestedSlice(rm, "http", "paths")
		if !ok {
			continue
		}
		for _, p := range paths {
			pm, ok := p.(map[string]any)
			if !ok {
				continue
			}
			if name, ok, _ := unstructured.NestedString(pm, "backend", "service", "name"); ok && name != "" {
				e.Backends = appendUnique(e.Backends, name)
			} else if name, ok, _ := unstructured.NestedString(pm, "backend", "serviceName"); ok && name != "" {
				e.Backends = appendUnique(e.Backends, name)
			}
		}
	}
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

func normalizeGateway(u *unstructured.Unstructured, e *model.Entity) {
	if addrs, ok, _ := unstructured.NestedSlice(u.Object, "status", "addresses"); ok {
		for _, item := range addrs {
			if m, ok := item.(map[string]any); ok {
				if val, _, _ := unstructured.NestedString(m, "value"); val != "" {
					e.IPs = appendUnique(e.IPs, val)
				}
			}
		}
	}
	if ready, ok := conditionStatus(u.Object, "Programmed"); ok {
		e.Ready = &ready
	} else if ready, ok := conditionStatus(u.Object, "Ready"); ok {
		e.Ready = &ready
	}
}

func normalizeGatewayRoute(u *unstructured.Unstructured, e *model.Entity) {
	rules, ok, _ := unstructured.NestedSlice(u.Object, "spec", "rules")
	if !ok {
		return
	}
	for _, r := range rules {
		rm, ok := r.(map[string]any)
		if !ok {
			continue
		}
		refs, ok, _ := unstructured.NestedSlice(rm, "backendRefs")
		if !ok {
			continue
		}
		for _, ref := range refs {
			bm, ok := ref.(map[string]any)
			if !ok {
				continue
			}
			if name, _, _ := unstructured.NestedString(bm, "name"); name != "" {
				e.Backends = appendUnique(e.Backends, name)
			}
		}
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

func extractLoadBalancerIPs(obj map[string]any, ips *[]string) {
	ingresses, ok, _ := unstructured.NestedSlice(obj, "status", "loadBalancer", "ingress")
	if !ok {
		return
	}
	for _, item := range ingresses {
		if m, ok := item.(map[string]any); ok {
			if ip, _, _ := unstructured.NestedString(m, "ip"); ip != "" {
				*ips = appendUnique(*ips, ip)
			}
		}
	}
}

func appendUnique(slice []string, val string) []string {
	if slices.Contains(slice, val) {
		return slice
	}
	return append(slice, val)
}
