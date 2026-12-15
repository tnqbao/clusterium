package discovery

import (
	"encoding/json"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestCurrentPodFailures(t *testing.T) {
	type fields = map[string]any
	wait := func(reason string) fields {
		return fields{"waiting": fields{"reason": reason, "message": "private-detail"}}
	}
	exit := func(reason string, code int64) fields {
		return fields{"terminated": fields{"reason": reason, "exitCode": code}}
	}
	cases := []struct {
		name, phase    string
		app, initState fields
		want           string
	}{
		{"backoff while running", "Running", wait("CrashLoopBackOff"), nil, "CrashLoopBackOff"},
		{"init backoff while pending", "Pending", wait("PodInitializing"), wait("CrashLoopBackOff"), "CrashLoopBackOff"},
		{"oom", "Running", exit("OOMKilled", 137), nil, "OOMKilled"},
		{"nonzero code", "Failed", exit("private-detail", 2), nil, "ContainerError"},
		{"backoff wins", "Running", wait("CrashLoopBackOff"), exit("OOMKilled", 137), "CrashLoopBackOff"},
		{"successful exits", "Running", exit("Completed", 0), exit("Completed", 0), ""},
		{"recovered", "Running", fields{"running": fields{}}, nil, ""},
		{"completed", "Succeeded", exit("Error", 1), nil, ""},
		{"not a crash", "Pending", wait("ImagePullBackOff"), nil, ""},
		{"ordinary pending", "Pending", wait("ContainerCreating"), nil, ""},
		{"unknown waiting reason", "Running", wait("private-detail"), nil, ""},
		{"no current state", "Pending", nil, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := fields{"name": "app", "restartCount": int64(7), "lastState": exit("OOMKilled", 137)}
			if tc.app != nil {
				app["state"] = tc.app
			}
			s := fields{"phase": tc.phase, "containerStatuses": []any{app}}
			if tc.initState != nil {
				s["initContainerStatuses"] = []any{fields{"name": "init", "state": tc.initState}}
			}
			u := &unstructured.Unstructured{Object: fields{"kind": "Pod", "metadata": fields{"uid": "pod-uid"}, "status": s}}
			e, err := Normalize(u)
			if err != nil || e.PodFailure != tc.want || e.Phase != tc.phase {
				t.Fatalf("failure=%q, phase=%q, err=%v", e.PodFailure, e.Phase, err)
			}
			b, err := json.Marshal(e)
			if err != nil || strings.Contains(string(b), "private-detail") || strings.Contains(string(b), "pod_failure") != (tc.want != "") {
				t.Fatalf("unexpected projection: %s, err=%v", b, err)
			}
			u.Object["metadata"].(fields)["deletionTimestamp"] = "2026-12-14T00:00:00Z"
			if e, err = Normalize(u); err != nil || !e.Terminating || e.PodFailure != "" {
				t.Fatalf("termination: %+v (%v)", e, err)
			}
		})
	}
}
