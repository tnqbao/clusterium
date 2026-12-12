package discovery

import (
	"github.com/tnqbao/clusterium/internal/model"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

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
	e.IPs = extractServiceIPs(u.Object)
	e.Ports = extractPorts(u.Object, false, "spec", "ports")
}

func extractServiceIPs(obj map[string]any) []string {
	var ips []string
	if clusterIP, ok, _ := unstructured.NestedString(obj, "spec", "clusterIP"); ok {
		ips = appendServiceIPs(ips, []string{clusterIP}, true)
	}
	if clusterIPs, ok, _ := unstructured.NestedStringSlice(obj, "spec", "clusterIPs"); ok {
		ips = appendServiceIPs(ips, clusterIPs, true)
	}
	if extIPs, ok, _ := unstructured.NestedStringSlice(obj, "spec", "externalIPs"); ok {
		ips = appendServiceIPs(ips, extIPs, false)
	}
	extractLoadBalancerIPs(obj, &ips)
	return ips
}

func appendServiceIPs(ips, addrs []string, skipNone bool) []string {
	for _, ip := range addrs {
		if ip == "" || (skipNone && ip == "None") {
			continue
		}
		ips = appendUnique(ips, ip)
	}
	return ips
}

func normalizeEndpointSlice(u *unstructured.Unstructured, e *model.Entity) {
	if labels := u.GetLabels(); len(labels) > 0 {
		e.ServiceName = labels["kubernetes.io/service-name"]
	}
	e.Endpoints = extractEndpointRecords(u.Object)
	e.Ports = extractPorts(u.Object, true, "ports")
}

func extractEndpointRecords(obj map[string]any) []model.Endpoint {
	rawEndpoints, ok, _ := unstructured.NestedSlice(obj, "endpoints")
	if !ok || len(rawEndpoints) == 0 {
		return nil
	}
	var endpoints []model.Endpoint
	for _, item := range rawEndpoints {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		endpoints = appendEndpointRecord(endpoints, m)
	}
	return endpoints
}

func appendEndpointRecord(endpoints []model.Endpoint, m map[string]any) []model.Endpoint {
	addrs, _, _ := unstructured.NestedStringSlice(m, "addresses")
	if len(addrs) == 0 {
		return endpoints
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
		endpoints = append(endpoints, model.Endpoint{
			IP:        addr,
			TargetUID: targetUID,
			NodeName:  nodeName,
			Ready:     readyPtr,
		})
	}
	return endpoints
}

func extractPorts(obj map[string]any, skipZero bool, path ...string) []model.Port {
	rawPorts, ok, _ := unstructured.NestedSlice(obj, path...)
	if !ok || len(rawPorts) == 0 {
		return nil
	}
	ports := make([]model.Port, 0, len(rawPorts))
	for _, item := range rawPorts {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if p, ok := parsePort(m, skipZero); ok {
			ports = append(ports, p)
		}
	}
	return ports
}

func parsePort(m map[string]any, skipZero bool) (model.Port, bool) {
	portNum, _, _ := unstructured.NestedInt64(m, "port")
	if skipZero && portNum == 0 {
		return model.Port{}, false
	}
	nodePort, _, _ := unstructured.NestedInt64(m, "nodePort")
	proto, _, _ := unstructured.NestedString(m, "protocol")
	if proto == "" {
		proto = "TCP"
	}
	return model.Port{
		Protocol: proto,
		Port:     int32(portNum),
		NodePort: int32(nodePort),
	}, true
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
		e.Backends = appendIngressRuleBackends(e.Backends, rm)
	}
}

func appendIngressRuleBackends(backends []string, rule map[string]any) []string {
	paths, ok, _ := unstructured.NestedSlice(rule, "http", "paths")
	if !ok {
		return backends
	}
	for _, p := range paths {
		pm, ok := p.(map[string]any)
		if !ok {
			continue
		}
		if name, ok, _ := unstructured.NestedString(pm, "backend", "service", "name"); ok && name != "" {
			backends = appendUnique(backends, name)
		} else if name, ok, _ := unstructured.NestedString(pm, "backend", "serviceName"); ok && name != "" {
			backends = appendUnique(backends, name)
		}
	}
	return backends
}

func normalizeGateway(u *unstructured.Unstructured, e *model.Entity) {
	e.IPs = appendSliceIPs(e.IPs, u.Object, "value", "status", "addresses")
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
