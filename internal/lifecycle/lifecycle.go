package lifecycle

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

const (
	sourceLifecycle  = "lifecycle"
	sourceKubernetes = "kubernetes"
)

// Changes computes meaningful lifecycle events from a transition between previous
// and current entity states. Either previous or current may be nil for discovery
// or removal. Caller is responsible for populating Event.ID and Event.Sequence.
func Changes(previous, current *model.Entity, now time.Time) []model.Event {
	if previous == nil && current == nil {
		return nil
	}

	ref := current
	if ref == nil {
		ref = previous
	}

	switch ref.Kind {
	case "Node":
		return nodeChanges(previous, current, now)
	case "Pod":
		return podChanges(previous, current, now)
	case "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "CronJob", "ReplicationController", "Workload":
		return workloadChanges(previous, current, now)
	case "EndpointSlice":
		return endpointSliceChanges(previous, current, now)
	case "Service":
		return serviceChanges(previous, current, now)
	case "HorizontalPodAutoscaler", "HPA":
		return hpaChanges(previous, current, now)
	case "Event":
		return k8sEventChanges(previous, current, now)
	default:
		return nil
	}
}

func newEvent(uid, eventType, source, previous, current string, now time.Time) model.Event {
	return model.Event{
		UID:      uid,
		Type:     eventType,
		Source:   source,
		Previous: previous,
		Current:  current,
		Observed: now,
	}
}

func nodeChanges(previous, current *model.Entity, now time.Time) []model.Event {
	if previous == nil {
		var events []model.Event
		events = append(events, newEvent(current.UID, "node.discovered", sourceLifecycle, "", nonEmpty(current.Name, "discovered"), now))
		if current.Ready != nil {
			events = append(events, newEvent(current.UID, "node.readiness", sourceLifecycle, "", strconv.FormatBool(*current.Ready), now))
		}
		return events
	}
	if current == nil {
		return []model.Event{
			newEvent(previous.UID, "node.removed", sourceLifecycle, nonEmpty(previous.Name, "present"), "removed", now),
		}
	}

	prevReady, prevOK := boolPtrStr(previous.Ready)
	currReady, currOK := boolPtrStr(current.Ready)
	if !prevOK && !currOK {
		return nil
	}
	if prevOK != currOK || prevReady != currReady {
		return []model.Event{
			newEvent(current.UID, "node.readiness", sourceLifecycle, prevReady, currReady, now),
		}
	}
	return nil
}

func workloadChanges(previous, current *model.Entity, now time.Time) []model.Event {
	if previous == nil {
		return []model.Event{
			newEvent(current.UID, "workload.discovered", sourceLifecycle, "", nonEmpty(current.Kind, "Workload"), now),
		}
	}
	if current == nil {
		return []model.Event{
			newEvent(previous.UID, "workload.removed", sourceLifecycle, nonEmpty(previous.Kind, "Workload"), "removed", now),
		}
	}

	var events []model.Event
	if prev, curr, changed := int32PtrDiff(previous.Desired, current.Desired); changed {
		events = append(events, newEvent(current.UID, "workload.desired_changed", sourceLifecycle, prev, curr, now))
	}
	if prev, curr, changed := int32PtrDiff(previous.Replicas, current.Replicas); changed {
		events = append(events, newEvent(current.UID, "workload.replicas_changed", sourceLifecycle, prev, curr, now))
	}
	if prev, curr, changed := int32PtrDiff(previous.Updated, current.Updated); changed {
		events = append(events, newEvent(current.UID, "workload.rollout_progress", sourceLifecycle, prev, curr, now))
	}
	return events
}

func podChanges(previous, current *model.Entity, now time.Time) []model.Event {
	if current == nil {
		return []model.Event{
			newEvent(previous.UID, "pod.deleted", sourceLifecycle, nonEmpty(previous.Phase, "present"), "deleted", now),
		}
	}

	var events []model.Event
	var prevPhase, prevNodeName string
	var prevReady *bool
	var prevTerminating bool
	var prevContainers map[string]model.Container

	if previous != nil {
		prevPhase = previous.Phase
		prevNodeName = previous.NodeName
		prevReady = previous.Ready
		prevTerminating = previous.Terminating
		prevContainers = make(map[string]model.Container, len(previous.Containers))
		for _, c := range previous.Containers {
			prevContainers[c.Name] = c
		}
	}

	if current.Phase == "Pending" && prevPhase != "Pending" {
		events = append(events, newEvent(current.UID, "pod.pending", sourceLifecycle, prevPhase, "Pending", now))
	}

	if current.NodeName != "" && current.NodeName != prevNodeName {
		events = append(events, newEvent(current.UID, "pod.scheduled", sourceLifecycle, prevNodeName, current.NodeName, now))
	}

	if current.Phase == "Running" && prevPhase != "Running" {
		events = append(events, newEvent(current.UID, "pod.running", sourceLifecycle, prevPhase, "Running", now))
	} else if current.Phase != "" && current.Phase != "Pending" && current.Phase != "Running" && current.Phase != prevPhase {
		events = append(events, newEvent(current.UID, "pod.phase_changed", sourceLifecycle, prevPhase, current.Phase, now))
	}

	prevReadyStr, prevReadyOK := boolPtrStr(prevReady)
	currReadyStr, currReadyOK := boolPtrStr(current.Ready)
	if currReadyOK && (!prevReadyOK || prevReadyStr != currReadyStr) {
		if previous != nil || *current.Ready {
			events = append(events, newEvent(current.UID, "pod.ready", sourceLifecycle, prevReadyStr, currReadyStr, now))
		}
	} else if prevReadyOK && !currReadyOK {
		events = append(events, newEvent(current.UID, "pod.ready", sourceLifecycle, prevReadyStr, "", now))
	}

	if current.Terminating && !prevTerminating {
		events = append(events, newEvent(current.UID, "pod.terminating", sourceLifecycle, "false", "true", now))
	}

	events = append(events, containerChanges(current.UID, prevContainers, current.Containers, now)...)
	return events
}

func containerChanges(podUID string, previous map[string]model.Container, current []model.Container, now time.Time) []model.Event {
	var events []model.Event
	for _, c := range current {
		prev, existed := previous[c.Name]
		prevState := ""
		var prevRestarts int32
		if existed {
			prevState = prev.State
			prevRestarts = prev.Restarts
		}

		startingTransition := (existed && isStartingOrRunning(c.State) && !strings.EqualFold(prevState, c.State)) ||
			(!existed && strings.EqualFold(c.State, "starting"))
		if startingTransition {
			prevVal := ""
			if prevState != "" {
				prevVal = c.Name + ":" + prevState
			}
			events = append(events, newEvent(podUID, "container.starting", sourceLifecycle, prevVal, c.Name+":"+c.State, now))
		}

		if existed && c.Restarts > prevRestarts {
			events = append(events, newEvent(
				podUID,
				"container.restarted",
				sourceLifecycle,
				fmt.Sprintf("%s:%d", c.Name, prevRestarts),
				fmt.Sprintf("%s:%d", c.Name, c.Restarts),
				now,
			))
		}
	}
	return events
}

func isStartingOrRunning(state string) bool {
	return strings.EqualFold(state, "starting") || strings.EqualFold(state, "running")
}

func endpointSliceChanges(previous, current *model.Entity, now time.Time) []model.Event {
	if previous == nil || current == nil {
		return nil
	}
	prevSig := endpointSliceSignature(previous)
	currSig := endpointSliceSignature(current)
	if prevSig == currSig {
		return nil
	}
	return []model.Event{
		newEvent(
			current.UID,
			"endpointslice.updated",
			sourceLifecycle,
			endpointSliceSummary(previous, prevSig),
			endpointSliceSummary(current, currSig),
			now,
		),
	}
}

func serviceChanges(previous, current *model.Entity, now time.Time) []model.Event {
	if previous == nil || current == nil {
		return nil
	}
	prevSig := serviceRoutingSignature(previous)
	currSig := serviceRoutingSignature(current)
	if prevSig == currSig {
		return nil
	}
	return []model.Event{
		newEvent(
			current.UID,
			"service.routing_changed",
			sourceLifecycle,
			serviceRoutingSummary(previous, prevSig),
			serviceRoutingSummary(current, currSig),
			now,
		),
	}
}

func hpaChanges(previous, current *model.Entity, now time.Time) []model.Event {
	if previous == nil || current == nil {
		return nil
	}
	prev, curr, changed := int32PtrDiff(previous.Desired, current.Desired)
	if !changed {
		return nil
	}
	return []model.Event{
		newEvent(current.UID, "hpa.desired_changed", sourceLifecycle, prev, curr, now),
	}
}

func k8sEventChanges(previous, current *model.Entity, now time.Time) []model.Event {
	if current == nil || current.Phase == "" {
		return nil
	}
	prevPhase := ""
	if previous != nil {
		if previous.Phase == current.Phase {
			return nil
		}
		prevPhase = previous.Phase
	}
	uid := nonEmpty(current.OwnerUID, current.UID)
	return []model.Event{
		newEvent(uid, "k8s.event", sourceKubernetes, prevPhase, current.Phase, now),
	}
}

func boolPtrStr(v *bool) (string, bool) {
	if v == nil {
		return "", false
	}
	return strconv.FormatBool(*v), true
}

func int32PtrDiff(prev, curr *int32) (string, string, bool) {
	if prev == nil && curr == nil {
		return "", "", false
	}
	if prev != nil && curr != nil && *prev == *curr {
		return "", "", false
	}
	return int32PtrStr(prev), int32PtrStr(curr), true
}

func int32PtrStr(v *int32) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(int64(*v), 10)
}

func nonEmpty(val, fallback string) string {
	if val != "" {
		return val
	}
	return fallback
}

func endpointSliceSignature(e *model.Entity) string {
	return fmt.Sprintf("service=%s;endpoints=%s;ports=%s",
		e.ServiceName,
		formatEndpoints(e.Endpoints),
		formatPorts(e.Ports),
	)
}

func endpointSliceSummary(e *model.Entity, sig string) string {
	return fmt.Sprintf("service=%s;endpoints=%d;ports=%d;hash=%s",
		e.ServiceName,
		len(e.Endpoints),
		len(e.Ports),
		shortHash(sig),
	)
}

func serviceRoutingSummary(e *model.Entity, sig string) string {
	return fmt.Sprintf("type=%s;ips=%d;ports=%d;backends=%d;endpoints=%d;selector=%d;hash=%s",
		e.ServiceType,
		len(e.IPs),
		len(e.Ports),
		len(e.Backends),
		len(e.Endpoints),
		len(e.Selector),
		shortHash(sig),
	)
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

func serviceRoutingSignature(e *model.Entity) string {
	ips := append([]string(nil), e.IPs...)
	sort.Strings(ips)
	backends := append([]string(nil), e.Backends...)
	sort.Strings(backends)

	return fmt.Sprintf("type=%s;ext=%s;ips=%s;ports=%s;backends=%s;endpoints=%s;selector=%s",
		e.ServiceType,
		e.ExternalName,
		strings.Join(ips, ","),
		formatPorts(e.Ports),
		strings.Join(backends, ","),
		formatEndpoints(e.Endpoints),
		formatMap(e.Selector),
	)
}

func formatEndpoints(endpoints []model.Endpoint) string {
	parts := make([]string, len(endpoints))
	for i, ep := range endpoints {
		ready := ""
		if ep.Ready != nil {
			ready = strconv.FormatBool(*ep.Ready)
		}
		parts[i] = fmt.Sprintf("%s|%s|%s|%s", ep.IP, ep.TargetUID, ep.NodeName, ready)
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func formatPorts(ports []model.Port) string {
	parts := make([]string, len(ports))
	for i, p := range ports {
		parts[i] = fmt.Sprintf("%s:%d:%d", p.Protocol, p.Port, p.NodePort)
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func formatMap(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + m[k]
	}
	return strings.Join(parts, ",")
}
