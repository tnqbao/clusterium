package main

import (
	"cmp"
	"net/http"
	"slices"
)

type exportWorkloadGrant struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Action    string `json:"action"`
}

type consoleSettingsExport struct {
	Version            int                   `json:"version"`
	Namespaces         []string              `json:"namespaces"`
	ViewerLogs         bool                  `json:"viewerLogSupport"`
	ControlConfigured  bool                  `json:"controlConfigured"`
	ScopedReadsEnabled bool                  `json:"scopedReadsEnabled"`
	WorkloadGrants     []exportWorkloadGrant `json:"workloadGrants"`
}

func (c *console) exportSettings(w http.ResponseWriter, r *http.Request) {
	if !c.hasAdmin(r) {
		problem(w, "Admin session required", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		problem(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.RawQuery != "" || r.URL.RawPath != "" || r.URL.ForceQuery {
		problem(w, "Invalid request", http.StatusBadRequest)
		return
	}
	out := consoleSettingsExport{
		Version: 1, Namespaces: append([]string{}, c.namespaces...),
		ViewerLogs: true, ControlConfigured: c.step.configured(),
		ScopedReadsEnabled: c.scoped != nil, WorkloadGrants: []exportWorkloadGrant{},
	}
	// The grant map is parsed and fixed at startup. Never read deployment
	// environment, credential files, or Kubernetes objects for this endpoint.
	if c.scoped != nil {
		for grant := range c.scoped.grants {
			out.WorkloadGrants = append(out.WorkloadGrants, exportWorkloadGrant{
				Kind: grant.kind, Namespace: grant.namespace, Name: grant.name, Action: grant.action,
			})
		}
	}
	slices.Sort(out.Namespaces)
	slices.SortFunc(out.WorkloadGrants, func(a, b exportWorkloadGrant) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(a.Name, b.Name), cmp.Compare(a.Action, b.Action))
	})
	reply(w, out)
}
