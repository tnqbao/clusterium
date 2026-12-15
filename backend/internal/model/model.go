package model

import "time"

// Entity represents a normalized, allowlisted Kubernetes or infrastructure object.
type Entity struct {
	UID             string            `json:"uid"`
	Kind            string            `json:"kind"`
	ResourceKind    string            `json:"resource_kind,omitempty"`
	ControlPlane    *bool             `json:"control_plane,omitempty"`
	Name            string            `json:"name"`
	Namespace       string            `json:"namespace,omitempty"`
	NodeName        string            `json:"node_name,omitempty"`
	OwnerUID        string            `json:"owner_uid,omitempty"`
	Phase           string            `json:"phase,omitempty"`
	PodFailure      string            `json:"pod_failure,omitempty"`
	ResourceVersion string            `json:"-"`
	ServiceName     string            `json:"service_name,omitempty"`
	ServiceType     string            `json:"service_type,omitempty"`
	ExternalName    string            `json:"external_name,omitempty"`
	ServiceAccount  string            `json:"-"`
	AssetHint       string            `json:"-"`
	IPs             []string          `json:"ips,omitempty"`
	Backends        []string          `json:"backends,omitempty"`
	Labels          map[string]string `json:"-"`
	Selector        map[string]string `json:"-"`
	Containers      []Container       `json:"containers,omitempty"`
	Endpoints       []Endpoint        `json:"endpoints,omitempty"`
	Ports           []Port            `json:"ports,omitempty"`
	Ready           *bool             `json:"ready,omitempty"`
	Replicas        *int32            `json:"replicas,omitempty"`
	Desired         *int32            `json:"desired,omitempty"`
	Updated         *int32            `json:"updated,omitempty"`
	HostNetwork     bool              `json:"host_network"`
	Terminating     bool              `json:"terminating"`
	Created         time.Time         `json:"created"`
	Asset           *Asset            `json:"asset,omitempty"`
}

// Container represents a container within a Pod entity.
type Container struct {
	Name     string `json:"name"`
	Image    string `json:"image"`
	ID       string `json:"id"`
	State    string `json:"state"`
	Restarts int32  `json:"restarts"`
	Ready    bool   `json:"ready"`
	CgroupID uint64 `json:"cgroup_id"`
}

// Endpoint represents a network endpoint target for a Service or EndpointSlice.
type Endpoint struct {
	IP        string `json:"ip"`
	TargetUID string `json:"target_uid,omitempty"`
	NodeName  string `json:"node_name,omitempty"`
	Ready     *bool  `json:"ready,omitempty"`
}

// Port represents a service or container port mapping.
type Port struct {
	Protocol string `json:"protocol"`
	Port     int32  `json:"port"`
	NodePort int32  `json:"node_port,omitempty"`
}

// Asset represents the classified technology/asset metadata for an entity.
type Asset struct {
	AssetID              string  `json:"asset_id"`
	Category             string  `json:"category"`
	MatchedRule          string  `json:"matched_rule"`
	Evidence             string  `json:"evidence"`
	ClassificationSource string  `json:"classification_source"`
	Confidence           float64 `json:"confidence"`
	ComponentCategory    string  `json:"component_category,omitempty"`
	ComponentType        string  `json:"component_type,omitempty"`
	Product              string  `json:"product,omitempty"`
	Variant              string  `json:"variant,omitempty"`
	Capabilities         string  `json:"capabilities,omitempty"`
	Accent               string  `json:"accent,omitempty"`
	Trim                 string  `json:"trim,omitempty"`
}

// Edge represents a directed relationship between two entities.
type Edge struct {
	ID         string  `json:"id"`
	From       string  `json:"from"`
	To         string  `json:"to"`
	Type       string  `json:"type"`
	Origin     string  `json:"origin"`
	Evidence   string  `json:"evidence"`
	Confidence float64 `json:"confidence"`
}

// Flow represents a single observed network flow record.
type Flow struct {
	SrcIP       string    `json:"src_ip"`
	DstIP       string    `json:"dst_ip"`
	Protocol    string    `json:"protocol"`
	Direction   string    `json:"direction"`
	Node        string    `json:"node"`
	BackendIP   string    `json:"backend_ip,omitempty"`
	SrcPort     uint32    `json:"src_port"`
	DstPort     uint32    `json:"dst_port"`
	BackendPort uint32    `json:"backend_port,omitempty"`
	Bytes       uint64    `json:"bytes"`
	Packets     uint64    `json:"packets"`
	CgroupID    uint64    `json:"cgroup_id,omitempty"`
	Observed    time.Time `json:"observed"`
}

// Aggregate represents an aggregated flow between resolved entities.
type Aggregate struct {
	Key        string  `json:"key"`
	Level      string  `json:"level"`
	From       string  `json:"from"`
	To         string  `json:"to"`
	Evidence   string  `json:"evidence"`
	Confidence float64 `json:"confidence"`
	Flow       Flow    `json:"flow"`
}

// Agent represents the status and sequence accounting of a node agent.
type Agent struct {
	ID         string    `json:"id"`
	Node       string    `json:"node"`
	Session    string    `json:"session"`
	Capability string    `json:"capability"`
	Lost       uint64    `json:"lost"`
	Sequence   uint64    `json:"sequence"`
	LastSeen   time.Time `json:"last_seen"`
}

// Event represents an observed state transition or lifecycle event.
type Event struct {
	ID       string    `json:"id"`
	UID      string    `json:"uid"`
	Type     string    `json:"type"`
	Source   string    `json:"source"`
	Previous string    `json:"previous,omitempty"`
	Current  string    `json:"current,omitempty"`
	Observed time.Time `json:"observed"`
	Sequence uint64    `json:"sequence"`
}

// Snapshot represents a full point-in-time state snapshot.
type Snapshot struct {
	Epoch    string      `json:"epoch"`
	Sequence uint64      `json:"sequence"`
	Entities []Entity    `json:"entities"`
	Edges    []Edge      `json:"edges"`
	Flows    []Aggregate `json:"flows"`
	Agents   []Agent     `json:"agents"`
}

// Delta represents an incremental state update.
type Delta struct {
	Epoch    string     `json:"epoch"`
	Type     string     `json:"type"`
	ID       string     `json:"id"`
	Sequence uint64     `json:"sequence"`
	Entity   *Entity    `json:"entity,omitempty"`
	Edge     *Edge      `json:"edge,omitempty"`
	Flow     *Aggregate `json:"flow,omitempty"`
	Agent    *Agent     `json:"agent,omitempty"`
	Event    *Event     `json:"event,omitempty"`
}
