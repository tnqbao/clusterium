package discovery

import "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

// scrubUnstructured strips sensitive or bulky fields before storing objects in the informer cache.
func scrubUnstructured(obj any) (any, error) {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok || u == nil {
		return obj, nil
	}

	u.SetManagedFields(nil)

	if ann := u.GetAnnotations(); len(ann) > 0 {
		if hint, exists := ann[assetAnnotationKey]; exists {
			u.SetAnnotations(map[string]string{assetAnnotationKey: hint})
		} else {
			u.SetAnnotations(nil)
		}
	}

	switch u.GetKind() {
	case "Pod":
		scrubPodSpec(u.Object, "spec")
	case "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "Rollout":
		scrubPodSpec(u.Object, "spec", "template", "spec")
	case "CronJob":
		scrubPodSpec(u.Object, "spec", "jobTemplate", "spec", "template", "spec")
	case "Event":
		unstructured.RemoveNestedField(u.Object, "message")
		unstructured.RemoveNestedField(u.Object, "note")
	}

	return u, nil
}

func scrubPodSpec(obj map[string]any, path ...string) {
	rawSpec, ok, _ := unstructured.NestedFieldNoCopy(obj, path...)
	if !ok {
		return
	}
	specMap, ok := rawSpec.(map[string]any)
	if !ok {
		return
	}
	delete(specMap, "volumes")
	for _, key := range []string{"containers", "initContainers", "ephemeralContainers"} {
		raw, ok := specMap[key].([]any)
		if !ok {
			continue
		}
		for _, item := range raw {
			cm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			delete(cm, "env")
			delete(cm, "envFrom")
			delete(cm, "args")
			delete(cm, "command")
		}
	}
}
