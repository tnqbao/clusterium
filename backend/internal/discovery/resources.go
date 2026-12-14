package discovery

import (
	"context"
	"maps"
	"slices"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

type resourceSpec struct {
	gvr        schema.GroupVersionResource
	namespaced bool
}

type optionalResourceSpec struct {
	group      string
	versions   []string
	resource   string
	namespaced bool
}

var builtinResources = []resourceSpec{
	{gvr: schema.GroupVersionResource{Group: "", Version: "v1", Resource: "nodes"}, namespaced: false},
	{gvr: schema.GroupVersionResource{Group: "", Version: "v1", Resource: "namespaces"}, namespaced: false},
	{gvr: schema.GroupVersionResource{Group: "", Version: "v1", Resource: "pods"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "", Version: "v1", Resource: "services"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "", Version: "v1", Resource: "events"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "replicasets"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "statefulsets"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "daemonsets"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "jobs"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "cronjobs"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "discovery.k8s.io", Version: "v1", Resource: "endpointslices"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"}, namespaced: true},
	{gvr: schema.GroupVersionResource{Group: "autoscaling", Version: "v2", Resource: "horizontalpodautoscalers"}, namespaced: true},
}

var optionalAllowlist = []optionalResourceSpec{
	{group: "gateway.networking.k8s.io", versions: []string{"v1", "v1beta1"}, resource: "gateways", namespaced: true},
	{group: "gateway.networking.k8s.io", versions: []string{"v1", "v1beta1"}, resource: "httproutes", namespaced: true},
	{group: "gateway.networking.k8s.io", versions: []string{"v1", "v1beta1"}, resource: "grpcroutes", namespaced: true},
	{group: "gateway.networking.k8s.io", versions: []string{"v1", "v1alpha2"}, resource: "tcproutes", namespaced: true},
	{group: "gateway.networking.k8s.io", versions: []string{"v1", "v1alpha2"}, resource: "tlsroutes", namespaced: true},
	{group: "gateway.networking.k8s.io", versions: []string{"v1", "v1alpha2"}, resource: "udproutes", namespaced: true},
	{group: "argoproj.io", versions: []string{"v1alpha1"}, resource: "rollouts", namespaced: true},
}

func (e *Engine) resolveResources(ctx context.Context) ([]resourceSpec, bool) {
	if e.api == nil {
		return slices.Clone(builtinResources), false
	}

	// Probe only the finite set of group versions and resource names we use.
	// ServerGroupsAndResources can fan out requests across every installed API.
	wanted := make(map[string]map[string]struct{})
	add := func(group, version, resource string) {
		gv := schema.GroupVersion{Group: group, Version: version}.String()
		if wanted[gv] == nil {
			wanted[gv] = make(map[string]struct{})
		}
		wanted[gv][resource] = struct{}{}
	}
	for _, r := range builtinResources {
		add(r.gvr.Group, r.gvr.Version, r.gvr.Resource)
	}
	add("autoscaling", "v1", "horizontalpodautoscalers")
	for _, r := range optionalAllowlist {
		if !e.optional.allows(r.group) {
			continue
		}
		for _, version := range r.versions {
			add(r.group, version, r.resource)
		}
	}
	add("metrics.k8s.io", "v1beta1", "pods")
	add("metrics.k8s.io", "v1beta1", "nodes")
	available := make(map[string]map[string]struct{}, len(wanted))
	seen := false
	for _, gv := range slices.Sorted(maps.Keys(wanted)) {
		if ctx.Err() != nil {
			return nil, false
		}
		names := wanted[gv]
		list, err := e.api.ServerResourcesForGroupVersion(gv)
		if err != nil {
			if !apierrors.IsNotFound(err) {
				e.errors.Add(1)
				e.log.Warn("discovery group probe failed", "groupVersion", gv, "error", err)
			}
			continue
		}
		if list == nil {
			continue
		}
		seen = true
		matches := make(map[string]struct{}, len(names))
		for _, ar := range list.APIResources {
			if _, ok := names[ar.Name]; ok {
				matches[ar.Name] = struct{}{}
			}
		}
		available[gv] = matches
	}
	if !seen {
		return slices.Clone(builtinResources), false
	}
	metricsAvailable := hasAnyResource(available, "metrics.k8s.io", "v1beta1")
	specs := e.selectBuiltinResources(available)
	specs = append(specs, e.selectOptionalResources(available)...)
	return specs, metricsAvailable
}

func (e *Engine) selectBuiltinResources(available map[string]map[string]struct{}) []resourceSpec {
	specs := make([]resourceSpec, 0, len(builtinResources))
	for _, r := range builtinResources {
		if hasResource(available, r.gvr.Group, r.gvr.Version, r.gvr.Resource) {
			specs = append(specs, r)
			continue
		}
		if r.gvr.Resource == "horizontalpodautoscalers" && hasResource(available, "autoscaling", "v1", "horizontalpodautoscalers") {
			specs = append(specs, resourceSpec{
				gvr:        schema.GroupVersionResource{Group: "autoscaling", Version: "v1", Resource: "horizontalpodautoscalers"},
				namespaced: r.namespaced,
			})
			continue
		}
		e.log.Info("resource absent from discovery, skipping controller", "resource", r.gvr.Resource)
	}
	return specs
}

func (o OptionalAPIs) allows(group string) bool {
	switch group {
	case "gateway.networking.k8s.io":
		return o.Gateway
	case "argoproj.io":
		return o.Rollouts
	default:
		return false
	}
}

func (e *Engine) selectOptionalResources(available map[string]map[string]struct{}) []resourceSpec {
	var specs []resourceSpec
	for _, opt := range optionalAllowlist {
		if !e.optional.allows(opt.group) {
			continue
		}
		if spec, ok := pickOptionalVersion(available, opt); ok {
			specs = append(specs, spec)
		}
	}
	return specs
}

func pickOptionalVersion(available map[string]map[string]struct{}, opt optionalResourceSpec) (resourceSpec, bool) {
	for _, ver := range opt.versions {
		if hasResource(available, opt.group, ver, opt.resource) {
			return resourceSpec{
				gvr:        schema.GroupVersionResource{Group: opt.group, Version: ver, Resource: opt.resource},
				namespaced: opt.namespaced,
			}, true
		}
	}
	return resourceSpec{}, false
}

func hasResource(available map[string]map[string]struct{}, group, version, resource string) bool {
	gv := schema.GroupVersion{Group: group, Version: version}.String()
	resSet, ok := available[gv]
	if !ok {
		return false
	}
	_, exists := resSet[resource]
	return exists
}

func hasAnyResource(available map[string]map[string]struct{}, group, version string) bool {
	gv := schema.GroupVersion{Group: group, Version: version}.String()
	return len(available[gv]) > 0
}
