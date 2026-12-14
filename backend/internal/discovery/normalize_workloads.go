package discovery

import (
	"github.com/tnqbao/clusterium/internal/model"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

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
	setReadyFromCounts(e)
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
	setReadyFromCounts(e)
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
	} else {
		setReadyFromCounts(e)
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

func setReadyFromCounts(e *model.Entity) {
	if e.Desired != nil && e.Replicas != nil {
		ready := *e.Replicas >= *e.Desired
		e.Ready = &ready
	}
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
