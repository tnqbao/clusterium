package model

// EstimatedEntityBytes estimates retained payload and collection overhead for
// discovery, state, and replay budgets, not the Go heap size. Internal fields
// intentionally omitted from JSON still contribute to the estimate.
func EstimatedEntityBytes(e Entity) int {
	const (
		baseBytes           = 1024
		stringEntryOverhead = 32
		mapEntryOverhead    = 128
		containerOverhead   = 160
		endpointOverhead    = 96
		portOverhead        = 48
		assetOverhead       = 160
	)

	size := baseBytes
	for _, field := range []string{
		e.UID, e.Kind, e.ResourceKind, e.Name, e.Namespace, e.NodeName, e.OwnerUID,
		e.Phase, e.PodFailure, e.ResourceVersion, e.ServiceName, e.ServiceType,
		e.ExternalName, e.ServiceAccount, e.AssetHint,
	} {
		size += len(field)
	}
	for _, fields := range [][]string{e.IPs, e.Backends} {
		for _, field := range fields {
			size += stringEntryOverhead + len(field)
		}
	}
	for _, fields := range []map[string]string{e.Labels, e.Selector} {
		for key, value := range fields {
			size += mapEntryOverhead + len(key) + len(value)
		}
	}
	for _, c := range e.Containers {
		size += containerOverhead + len(c.Name) + len(c.Image) + len(c.ID) + len(c.State)
	}
	for _, ep := range e.Endpoints {
		size += endpointOverhead + len(ep.IP) + len(ep.TargetUID) + len(ep.NodeName)
	}
	for _, port := range e.Ports {
		size += portOverhead + len(port.Protocol)
	}
	if a := e.Asset; a != nil {
		size += assetOverhead + len(a.AssetID) + len(a.Category) + len(a.MatchedRule) +
			len(a.Evidence) + len(a.ClassificationSource) + len(a.ComponentCategory) +
			len(a.ComponentType) + len(a.Product) + len(a.Variant) + len(a.Capabilities) +
			len(a.Accent) + len(a.Trim)
	}

	return size
}
