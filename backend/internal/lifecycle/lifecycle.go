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

type podState struct {
	phase       string
	nodeName    string
	ready       *bool
	terminating bool
	containers  map[string]model.Container
}

func previousPodState(previous *model.Entity) podState {
	if previous == nil {
		return podState{}
	}
	containers := make(map[string]model.Container, len(previous.Containers))
	for _, c := range previous.Containers {
		containers[c.Name] = c
	}
	return podState{
		phase:       previous.Phase,
		nodeName:    previous.NodeName,
		ready:       previous.Ready,
		terminating: previous.Terminating,
		containers:  containers,
	}
}

func podChanges(previous, current *model.Entity, now time.Time) []model.Event {
	if previous == nil && current == nil {
		return nil
	}
	if current == nil {
		return []model.Event{
			newEvent(previous.UID, "pod.deleted", sourceLifecycle, nonEmpty(previous.Phase, "present"), "deleted", now),
		}
	}

	prev := previousPodState(previous)
	var events []model.Event

	if current.Phase == "Pending" && prev.phase != "Pending" {
		events = append(events, newEvent(current.UID, "pod.pending", sourceLifecycle, prev.phase, "Pending", now))
	}
	if current.NodeName != "" && current.NodeName != prev.nodeName {
		events = append(events, newEvent(current.UID, "pod.scheduled", sourceLifecycle, prev.nodeName, current.NodeName, now))
	}
	if ev, ok := podActivePhaseEvent(current.UID, prev.phase, current.Phase, now); ok {
		events = append(events, ev)
	}
	if ev, ok := podReadyEvent(current.UID, prev.ready, current.Ready, previous != nil, now); ok {
		events = append(events, ev)
	}
	if current.Terminating && !prev.terminating {
		events = append(events, newEvent(current.UID, "pod.terminating", sourceLifecycle, "false", "true", now))
	}

	return append(events, containerChanges(current.UID, prev.containers, current.Containers, now)...)
}

func podActivePhaseEvent(uid, prevPhase, currPhase string, now time.Time) (model.Event, bool) {
	if currPhase == "" || currPhase == "Pending" || currPhase == prevPhase {
		return model.Event{}, false
	}
	if currPhase == "Running" {
		return newEvent(uid, "pod.running", sourceLifecycle, prevPhase, "Running", now), true
	}
	return newEvent(uid, "pod.phase_changed", sourceLifecycle, prevPhase, currPhase, now), true
}

func podReadyEvent(uid string, prevReady, currReady *bool, hadPrevious bool, now time.Time) (model.Event, bool) {
	prevStr, prevOK := boolPtrStr(prevReady)
	currStr, currOK := boolPtrStr(currReady)
	if currOK {
		if prevOK && prevStr == currStr {
			return model.Event{}, false
		}
		if !hadPrevious && !*currReady {
			return model.Event{}, false
		}
		return newEvent(uid, "pod.ready", sourceLifecycle, prevStr, currStr, now), true
	}
	if prevOK {
		return newEvent(uid, "pod.ready", sourceLifecycle, prevStr, "", now), true
	}
	return model.Event{}, false
}

func containerChanges(podUID string, previous map[string]model.Container, current []model.Container, now time.Time) []model.Event {
	var events []model.Event
	for _, c := range current {
		prev, existed := previous[c.Name]
		events = append(events, containerTransitionEvents(podUID, prev, existed, c, now)...)
	}
	return events
}

func containerTransitionEvents(podUID string, prev model.Container, existed bool, curr model.Container, now time.Time) []model.Event {
	var events []model.Event
	if isContainerStarting(prev.State, existed, curr.State) {
		prevVal := ""
		if existed && prev.State != "" {
			prevVal = curr.Name + ":" + prev.State
		}
		events = append(events, newEvent(podUID, "container.starting", sourceLifecycle, prevVal, curr.Name+":"+curr.State, now))
	}
	if existed && curr.Restarts > prev.Restarts {
		events = append(events, newEvent(
			podUID,
			"container.restarted",
			sourceLifecycle,
			fmt.Sprintf("%s:%d", curr.Name, prev.Restarts),
			fmt.Sprintf("%s:%d", curr.Name, curr.Restarts),
			now,
		))
	}
	return events
}

func isContainerStarting(prevState string, existed bool, currState string) bool {
	if !existed {
		return strings.EqualFold(currState, "starting")
	}
	return isStartingOrRunning(currState) && !strings.EqualFold(prevState, currState)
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
