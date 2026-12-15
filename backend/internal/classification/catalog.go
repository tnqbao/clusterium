package classification

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/tnqbao/clusterium/internal/model"
)

const componentTypeLabel = "clusterium.io/component-type"

var catalogToken = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
var catalogColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

type productEntry struct {
	ID           string   `json:"id"`
	Images       []string `json:"images"`
	Capabilities []string `json:"capabilities"`
	Accent       string   `json:"accent"`
	Trim         string   `json:"trim"`
}

type catalogProduct struct {
	assetID string
	entry   productEntry
}

type catalogIndex struct {
	assets   map[string]manifestEntry
	types    map[string]string
	products map[string]catalogProduct
}

func newCatalog(entries []manifestEntry) (catalogIndex, error) {
	out := catalogIndex{assets: make(map[string]manifestEntry), types: make(map[string]string), products: make(map[string]catalogProduct)}
	for _, entry := range entries {
		if entry.ComponentType == "" {
			continue
		}
		if !catalogToken.MatchString(entry.ComponentType) || !catalogToken.MatchString(entry.ComponentCategory) || !catalogToken.MatchString(entry.Variant) {
			return out, fmt.Errorf("invalid semantic catalog entry %q", entry.ID)
		}
		out.assets[entry.ID] = entry
		if entry.Default {
			if out.types[entry.ComponentType] != "" {
				return out, fmt.Errorf("duplicate default for %q", entry.ComponentType)
			}
			out.types[entry.ComponentType] = entry.ID
		}
		for _, p := range entry.Products {
			if !catalogToken.MatchString(p.ID) || len(p.Images) == 0 || len(p.Images) > 16 || len(p.Capabilities) > 8 ||
				(p.Accent != "" && !catalogColor.MatchString(p.Accent)) || (p.Trim != "" && !catalogColor.MatchString(p.Trim)) {
				return out, fmt.Errorf("invalid product catalog entry %q", p.ID)
			}
			for _, capability := range p.Capabilities {
				if !catalogToken.MatchString(capability) {
					return out, fmt.Errorf("invalid capability %q", capability)
				}
			}
			for _, image := range p.Images {
				if image == "" || normalizeImageRepo(image) != image || out.products[image].assetID != "" {
					return out, fmt.Errorf("invalid or duplicate product image %q", image)
				}
				out.products[image] = catalogProduct{assetID: entry.ID, entry: p}
			}
		}
	}
	return out, nil
}

func (cat catalogIndex) lookupImage(repo string) (catalogProduct, bool) {
	if product, ok := cat.products[repo]; ok {
		return product, true
	}
	if i := strings.LastIndex(repo, "/"); i != -1 {
		product, ok := cat.products[repo[i+1:]]
		return product, ok
	}
	return catalogProduct{}, false
}

func (cat catalogIndex) matchProduct(e model.Entity) (model.Asset, bool) {
	for _, container := range e.Containers {
		if p, ok := cat.lookupImage(normalizeImageRepo(container.Image)); ok {
			target := cat.assets[p.assetID]
			return model.Asset{
				AssetID: p.assetID, Category: labelForRole(target.ComponentType),
				MatchedRule: RulesVersion + "/image/product/" + p.entry.ID,
				Evidence:    "catalog-product=" + p.entry.ID, ClassificationSource: SourceImage, Confidence: .92,
			}, true
		}
	}
	return model.Asset{}, false
}

func (cat catalogIndex) matchExplicitRole(e model.Entity) (model.Asset, bool) {
	role := strings.ToLower(strings.TrimSpace(e.Labels[componentTypeLabel]))
	if id, ok := cat.types[role]; ok {
		return model.Asset{
			AssetID: id, Category: labelForRole(role),
			MatchedRule: RulesVersion + "/label/component-type", Evidence: "component-type=" + role,
			ClassificationSource: SourceLabel, Confidence: .97,
		}, true
	}
	return model.Asset{}, false
}

func (cat catalogIndex) annotate(a model.Asset, e model.Entity) model.Asset {
	entry, ok := cat.assets[a.AssetID]
	if !ok {
		return a
	}
	a.ComponentCategory, a.ComponentType, a.Variant = entry.ComponentCategory, entry.ComponentType, entry.Variant
	if a.Category == CategoryGenericWorkload && entry.ComponentType != "unknown" {
		a.Category = labelForRole(entry.ComponentType)
	}
	hasProduct := false
	caps := [8]string{}
	count := 0
	add := func(s string) {
		if s == "" || s == a.ComponentType || count == len(caps) {
			return
		}
		for _, old := range caps[:count] {
			if old == s {
				return
			}
		}
		caps[count] = s
		count++
	}
	for _, c := range e.Containers {
		if p, found := cat.lookupImage(normalizeImageRepo(c.Image)); found {
			if p.assetID == a.AssetID && !hasProduct {
				hasProduct = true
				a.Product, a.Accent, a.Trim = p.entry.ID, p.entry.Accent, p.entry.Trim
			}
			add(cat.assets[p.assetID].ComponentType)
			for _, cap := range p.entry.Capabilities {
				add(cap)
			}
		}
	}
	sort.Strings(caps[:count])
	// Scalar storage preserves the Asset value-copy contract. The token format
	// forbids commas, so consumers can use Split to recover the capability list.
	a.Capabilities = strings.Join(caps[:count], ",")
	return a
}

func labelForRole(role string) string {
	switch role {
	case "api_gateway":
		return "API Gateway"
	case "dns":
		return CategoryDNS
	case "cni":
		return "CNI"
	case "ci":
		return "CI"
	case "cd":
		return "CD"
	case "unknown":
		return CategoryGenericWorkload
	case "event_streaming":
		return CategoryEventStreaming
	case "reverse_proxy":
		return CategoryReverseProxy
	}
	if role == "" {
		return CategoryGenericWorkload
	}
	words := strings.Split(role, "_")
	for i, word := range words {
		if word != "" {
			words[i] = strings.ToUpper(word[:1]) + word[1:]
		}
	}
	return strings.Join(words, " ")
}
