package classification

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/tnqbao/clusterium/assets"
	"github.com/tnqbao/clusterium/internal/model"
)

// RulesVersion identifies the deterministic rule set version.
const RulesVersion = "v1"

// Exact category labels supported by the classifier.
const (
	CategoryApplication          = "Application"
	CategoryDatabase             = "Database"
	CategoryCache                = "Cache"
	CategoryMessageBroker        = "Message Broker"
	CategoryEventStreaming       = "Event Streaming"
	CategoryReverseProxy         = "Reverse Proxy"
	CategoryObjectStorage        = "Object Storage"
	CategorySearchEngine         = "Search Engine"
	CategoryIngressController    = "Ingress Controller"
	CategoryControlPlane         = "Control Plane"
	CategoryNodeAgent            = "Node Agent"
	CategoryContainerRuntime     = "Container Runtime"
	CategoryDNS                  = "DNS"
	CategoryExternalLoadBalancer = "External Load Balancer"
	CategoryGenericWorkload      = "Generic Workload"
)

// Classification source identifiers.
const (
	SourceOverride     = "override"
	SourceAssetHint    = "asset_hint"
	SourceK8sComponent = "k8s_component"
	SourceImage        = "image"
	SourceLabel        = "label"
	SourceName         = "name"
	SourceHeuristic    = "heuristic"
	SourceFallback     = "fallback"
)

const defaultApplicationAssetID = "application"

type manifestEntry struct {
	ID                string         `json:"id"`
	ComponentCategory string         `json:"component_category"`
	ComponentType     string         `json:"component_type"`
	Variant           string         `json:"variant"`
	Default           bool           `json:"default_for_type"`
	Products          []productEntry `json:"products"`
}

// Classifier deterministically maps normalized Kubernetes entities to manifest assets.
type Classifier struct {
	manifestIDs map[string]struct{}
	overrides   map[string]string
	catalog     catalogIndex
}

// New constructs a Classifier from the embedded asset manifest and optional UID-to-manifest-ID overrides.
func New(overrides map[string]string) (*Classifier, error) {
	raw := assets.Manifest()
	if len(raw) == 0 {
		return nil, errors.New("classification: embedded asset manifest is empty")
	}

	var entries []manifestEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("classification: parse embedded asset manifest: %w", err)
	}
	if len(entries) == 0 {
		return nil, errors.New("classification: embedded asset manifest contains no entries")
	}

	manifestIDs := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		id := strings.TrimSpace(entry.ID)
		if id == "" {
			return nil, errors.New("classification: manifest entry has empty id")
		}
		if _, dup := manifestIDs[id]; dup {
			return nil, fmt.Errorf("classification: duplicate manifest id %q", id)
		}
		manifestIDs[id] = struct{}{}
	}

	if _, ok := manifestIDs[defaultApplicationAssetID]; !ok {
		return nil, fmt.Errorf("classification: manifest missing required fallback id %q", defaultApplicationAssetID)
	}

	copiedOverrides := make(map[string]string, len(overrides))
	for uid, assetID := range overrides {
		if strings.TrimSpace(uid) == "" {
			return nil, errors.New("classification: override uid must not be empty")
		}
		if _, ok := manifestIDs[assetID]; !ok {
			return nil, fmt.Errorf("classification: override for uid %q references unknown manifest id %q", uid, assetID)
		}
		copiedOverrides[uid] = assetID
	}

	catalog, err := newCatalog(entries)
	if err != nil {
		return nil, err
	}
	return &Classifier{
		catalog:     catalog,
		manifestIDs: manifestIDs,
		overrides:   copiedOverrides,
	}, nil
}

// Classify assigns a deterministic model.Asset to the given entity.
func (c *Classifier) Classify(e model.Entity) model.Asset {
	return c.catalog.annotate(c.classify(e), e)
}

func (c *Classifier) classify(e model.Entity) model.Asset {
	// 1. Explicit UID override.
	if e.UID != "" {
		if assetID, ok := c.overrides[e.UID]; ok {
			return model.Asset{
				AssetID:              assetID,
				Category:             categoryForManifestID(assetID),
				MatchedRule:          RulesVersion + "/override",
				Evidence:             "override:uid",
				ClassificationSource: SourceOverride,
				Confidence:           1.0,
			}
		}
	}

	// 2. Valid clusterium.io/asset hint from e.AssetHint.
	if hint := strings.TrimSpace(strings.ToLower(e.AssetHint)); hint != "" {
		if _, ok := c.manifestIDs[hint]; ok {
			return model.Asset{
				AssetID:              hint,
				Category:             categoryForManifestID(hint),
				MatchedRule:          RulesVersion + "/asset-hint",
				Evidence:             "hint:" + hint,
				ClassificationSource: SourceAssetHint,
				Confidence:           0.98,
			}
		}
	}

	// 3. Explicit functional metadata, followed by known Kubernetes components.
	if asset, ok := c.catalog.matchExplicitRole(e); ok {
		return asset
	}
	// Preserve detection for the control plane and node integrations.
	if asset, ok := matchK8sComponent(e); ok {
		return asset
	}

	// 4. Normalized image repository (ignoring tags, registries, digests).
	if asset, ok := c.catalog.matchProduct(e); ok {
		return asset
	}
	if asset, ok := matchImage(e); ok {
		return asset
	}

	// 5. Known labels and names.
	if asset, ok := matchLabelsAndNames(e); ok {
		return asset
	}

	// 6. Conservative heuristics.
	if asset, ok := matchHeuristics(e); ok {
		return asset
	}

	// 7. Fallback Generic Workload using application id.
	return model.Asset{
		AssetID:              c.fallbackID(),
		Category:             CategoryGenericWorkload,
		MatchedRule:          RulesVersion + "/fallback/generic-workload",
		Evidence:             "fallback:kind=" + allowlistedKind(e.Kind),
		ClassificationSource: SourceFallback,
		Confidence:           0.30,
	}
}

func (c *Classifier) fallbackID() string {
	if id := c.catalog.types["unknown"]; id != "" {
		return id
	}
	return defaultApplicationAssetID
}
