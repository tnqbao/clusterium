package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	client "k8s.io/client-go/kubernetes/typed/core/v1"
)

const captureLabel = "clusterium.io/capture-control"

type captureMaps interface {
	Get(context.Context, string, meta.GetOptions) (*core.ConfigMap, error)
	Patch(context.Context, string, types.PatchType, []byte, meta.PatchOptions, ...string) (*core.ConfigMap, error)
}

type captureSwitch struct {
	maps            captureMaps
	namespace, name string
}

func newCaptureSwitch(k client.CoreV1Interface, target string) (*captureSwitch, error) {
	if target == "" {
		return nil, nil
	}
	ns, name, ok := strings.Cut(target, "/")
	if !ok || len(validation.IsDNS1123Label(ns)) != 0 || strings.HasPrefix(ns, "kube-") || len(validation.IsDNS1123Subdomain(name)) != 0 {
		return nil, errors.New("invalid capture control ConfigMap, expected namespace/name")
	}

	return &captureSwitch{k.ConfigMaps(ns), ns, name}, nil
}

type captureSetting struct {
	Enabled bool   `json:"enabled"`
	Version string `json:"resourceVersion"`
}

func (s *captureSwitch) valid(cm *core.ConfigMap) bool {
	return cm != nil && cm.Name == s.name && cm.Namespace == s.namespace &&
		cm.UID != "" && cm.ResourceVersion != "" && cm.DeletionTimestamp == nil &&
		(cm.Immutable == nil || !*cm.Immutable) && cm.Labels[captureLabel] == "true" &&
		len(cm.BinaryData) == 0 && len(cm.Data) == 1 &&
		(cm.Data["enabled"] == "true" || cm.Data["enabled"] == "false")
}

func (c *console) trafficCapture(w http.ResponseWriter, r *http.Request) {
	if !c.hasAdmin(r) {
		problem(w, "Admin session required", 403)
		return
	}
	if r.URL.RawQuery != "" || r.URL.RawPath != "" || r.URL.ForceQuery {
		problem(w, "Invalid request", 400)
		return
	}
	var next captureSetting
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		if !c.requireSameOrigin(r) {
			problem(w, "Forbidden", 403)
			return
		}
		if r.Header.Get("Content-Type") != "application/json" {
			problem(w, "Expected JSON", 415)
			return
		}
		fields := map[string]any{"enabled": &next.Enabled, "resourceVersion": &next.Version}
		if !actionFields(w, r, fields) || len(fields) != 0 || next.Version == "" {
			problem(w, "Invalid capture setting", 400)
			return
		}
	default:
		problem(w, "Method not allowed", 405)
		return
	}
	s := c.capture
	if s == nil {
		problem(w, "Capture control not configured", 503)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	cm, err := s.maps.Get(ctx, s.name, meta.GetOptions{})
	if err != nil || !s.valid(cm) {
		problem(w, "Capture control unavailable", 503)
		return
	}
	if r.Method == http.MethodPut {
		if cm.ResourceVersion != next.Version {
			problem(w, "Capture setting changed; refresh", 409)
			return
		}
		// Both the target and the entire patch come from the server. Recheck
		// the authenticated session at the write boundary, serialized with logout.
		patch, _ := json.Marshal(map[string]map[string]string{
			"metadata": {"uid": string(cm.UID), "resourceVersion": cm.ResourceVersion},
			"data":     {"enabled": strconv.FormatBool(next.Enabled)},
		})
		var updated *core.ConfigMap
		admitted, err := c.withAdmin(r, func() error {
			var writeErr error
			updated, writeErr = s.maps.Patch(ctx, s.name, types.MergePatchType, patch, meta.PatchOptions{FieldManager: "clusterium-console"})

			return writeErr
		})
		if !admitted {
			problem(w, "Admin session expired", 403)
			return
		}
		if apierrors.IsConflict(err) {
			problem(w, "Capture setting changed; refresh", 409)
			return
		}
		if err != nil || !s.valid(updated) || updated.UID != cm.UID || updated.Data["enabled"] != strconv.FormatBool(next.Enabled) {
			problem(w, "Capture change not verified; refresh", 503)
			return
		}
		cm = updated
	}
	// A successful write confirms desired configuration, not Agent convergence.
	reply(w, captureSetting{cm.Data["enabled"] == "true", cm.ResourceVersion})
}
