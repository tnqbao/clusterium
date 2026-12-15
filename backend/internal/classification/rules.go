package classification

import (
	"strings"

	"github.com/tnqbao/clusterium/internal/model"
)

type ruleTarget struct {
	assetID  string
	category string
	rule     string
}

var manifestCategories = map[string]string{
	"application":                CategoryApplication,
	"application-compact":        CategoryApplication,
	"application-tower":          CategoryApplication,
	"application-lowrise":        CategoryApplication,
	"application-campus":         CategoryApplication,
	"application-urban-small":    CategoryApplication,
	"application-urban-tower":    CategoryApplication,
	"application-industrial":     CategoryApplication,
	"background-worker":          CategoryApplication,
	"database":                   CategoryDatabase,
	"redis":                      CategoryCache,
	"message-broker":             CategoryMessageBroker,
	"kafka":                      CategoryEventStreaming,
	"object-storage":             CategoryObjectStorage,
	"object-storage-animated":    CategoryObjectStorage,
	"search-engine":              CategorySearchEngine,
	"ingress-controller":         CategoryIngressController,
	"ingress-dispatch-center":    CategoryIngressController,
	"control-plane":              CategoryControlPlane,
	"control-plane-civic":        CategoryControlPlane,
	"control-plane-dome":         CategoryControlPlane,
	"kube-apiserver":             CategoryControlPlane,
	"kube-scheduler":             CategoryControlPlane,
	"kube-scheduler-planning":    CategoryControlPlane,
	"kube-controller-manager":    CategoryControlPlane,
	"kube-controller-operations": CategoryControlPlane,
	"etcd":                       CategoryControlPlane,
	"etcd-vault":                 CategoryControlPlane,
	"kubelet":                    CategoryNodeAgent,
	"kubelet-depot":              CategoryNodeAgent,
	"kube-proxy":                 CategoryNodeAgent,
	"kube-proxy-switchyard":      CategoryNodeAgent,
	"kube-proxy-utility":         CategoryNodeAgent,
	"container-runtime-workshop": CategoryContainerRuntime,
	"container-runtime-animated": CategoryContainerRuntime,
	"coredns-directory":          CategoryDNS,
	"reverse-proxy-transit":      CategoryReverseProxy,
	"external-lb-terminal":       CategoryExternalLoadBalancer,
}

func categoryForManifestID(id string) string {
	if cat, ok := manifestCategories[id]; ok {
		return cat
	}
	return CategoryGenericWorkload
}

var k8sComponentRules = map[string]ruleTarget{
	"kube-apiserver":          {assetID: "kube-apiserver", category: CategoryControlPlane, rule: "kube-apiserver"},
	"kube-scheduler":          {assetID: "kube-scheduler", category: CategoryControlPlane, rule: "kube-scheduler"},
	"kube-controller-manager": {assetID: "kube-controller-manager", category: CategoryControlPlane, rule: "kube-controller-manager"},
	"etcd":                    {assetID: "etcd", category: CategoryControlPlane, rule: "etcd"},
	"kubelet":                 {assetID: "kubelet", category: CategoryNodeAgent, rule: "kubelet"},
	"kube-proxy":              {assetID: "kube-proxy", category: CategoryNodeAgent, rule: "kube-proxy"},
	"coredns":                 {assetID: "coredns-directory", category: CategoryDNS, rule: "coredns"},
	"kube-dns":                {assetID: "coredns-directory", category: CategoryDNS, rule: "kube-dns"},
	"containerd":              {assetID: "container-runtime-workshop", category: CategoryContainerRuntime, rule: "containerd"},
	"cri-o":                   {assetID: "container-runtime-workshop", category: CategoryContainerRuntime, rule: "cri-o"},
	"metrics-server":          {assetID: "control-plane", category: CategoryControlPlane, rule: "metrics-server"},
}

var imageRepoRules = map[string]ruleTarget{
	"kube-apiserver":           {assetID: "kube-apiserver", category: CategoryControlPlane, rule: "kube-apiserver"},
	"kube-scheduler":           {assetID: "kube-scheduler", category: CategoryControlPlane, rule: "kube-scheduler"},
	"kube-controller-manager":  {assetID: "kube-controller-manager", category: CategoryControlPlane, rule: "kube-controller-manager"},
	"etcd":                     {assetID: "etcd", category: CategoryControlPlane, rule: "etcd"},
	"kube-proxy":               {assetID: "kube-proxy", category: CategoryNodeAgent, rule: "kube-proxy"},
	"kubelet":                  {assetID: "kubelet", category: CategoryNodeAgent, rule: "kubelet"},
	"cilium":                   {assetID: "kube-proxy", category: CategoryNodeAgent, rule: "cilium"},
	"calico-node":              {assetID: "kube-proxy", category: CategoryNodeAgent, rule: "calico-node"},
	"flannel":                  {assetID: "kube-proxy", category: CategoryNodeAgent, rule: "flannel"},
	"containerd":               {assetID: "container-runtime-workshop", category: CategoryContainerRuntime, rule: "containerd"},
	"cri-o":                    {assetID: "container-runtime-workshop", category: CategoryContainerRuntime, rule: "cri-o"},
	"coredns":                  {assetID: "coredns-directory", category: CategoryDNS, rule: "coredns"},
	"kube-dns":                 {assetID: "coredns-directory", category: CategoryDNS, rule: "kube-dns"},
	"ingress-nginx":            {assetID: "ingress-controller", category: CategoryIngressController, rule: "ingress-nginx"},
	"nginx-ingress-controller": {assetID: "ingress-controller", category: CategoryIngressController, rule: "nginx-ingress-controller"},
	"traefik":                  {assetID: "ingress-controller", category: CategoryIngressController, rule: "traefik"},
	"envoy":                    {assetID: "reverse-proxy-transit", category: CategoryReverseProxy, rule: "envoy"},
	"haproxy":                  {assetID: "reverse-proxy-transit", category: CategoryReverseProxy, rule: "haproxy"},
	"haproxy-ingress":          {assetID: "ingress-controller", category: CategoryIngressController, rule: "haproxy-ingress"},
	"metallb":                  {assetID: "external-lb-terminal", category: CategoryExternalLoadBalancer, rule: "metallb"},
	"kube-vip":                 {assetID: "external-lb-terminal", category: CategoryExternalLoadBalancer, rule: "kube-vip"},
	"postgres":                 {assetID: "database", category: CategoryDatabase, rule: "postgres"},
	"postgresql":               {assetID: "database", category: CategoryDatabase, rule: "postgresql"},
	"mysql":                    {assetID: "database-generic", category: CategoryDatabase, rule: "mysql"},
	"mariadb":                  {assetID: "database-generic", category: CategoryDatabase, rule: "mariadb"},
	"mongo":                    {assetID: "database-generic", category: CategoryDatabase, rule: "mongo"},
	"mongodb":                  {assetID: "database-generic", category: CategoryDatabase, rule: "mongodb"},
	"cockroach":                {assetID: "database-generic", category: CategoryDatabase, rule: "cockroach"},
	"clickhouse-server":        {assetID: "database-generic", category: CategoryDatabase, rule: "clickhouse"},
	"redis":                    {assetID: "cache-express", category: CategoryCache, rule: "redis"},
	"valkey":                   {assetID: "cache-express", category: CategoryCache, rule: "valkey"},
	"memcached":                {assetID: "cache-express", category: CategoryCache, rule: "memcached"},
	"kafka":                    {assetID: "kafka", category: CategoryEventStreaming, rule: "kafka"},
	"cp-kafka":                 {assetID: "kafka", category: CategoryEventStreaming, rule: "kafka"},
	"kafka-native":             {assetID: "kafka", category: CategoryEventStreaming, rule: "kafka"},
	"rabbitmq":                 {assetID: "message-broker", category: CategoryMessageBroker, rule: "rabbitmq"},
	"nats":                     {assetID: "message-broker", category: CategoryMessageBroker, rule: "nats"},
	"redpanda":                 {assetID: "kafka", category: CategoryEventStreaming, rule: "redpanda"},
	"minio":                    {assetID: "object-storage", category: CategoryObjectStorage, rule: "minio"},
	"seaweedfs":                {assetID: "object-storage", category: CategoryObjectStorage, rule: "seaweedfs"},
	"elasticsearch":            {assetID: "search-engine", category: CategorySearchEngine, rule: "elasticsearch"},
	"opensearch":               {assetID: "search-engine", category: CategorySearchEngine, rule: "opensearch"},
	"meilisearch":              {assetID: "search-engine", category: CategorySearchEngine, rule: "meilisearch"},
}

var keywordRules = []struct {
	keyword string
	target  ruleTarget
}{
	{"kube-apiserver", ruleTarget{assetID: "kube-apiserver", category: CategoryControlPlane, rule: "kube-apiserver"}},
	{"kube-scheduler", ruleTarget{assetID: "kube-scheduler", category: CategoryControlPlane, rule: "kube-scheduler"}},
	{"kube-controller-manager", ruleTarget{assetID: "kube-controller-manager", category: CategoryControlPlane, rule: "kube-controller-manager"}},
	{"etcd", ruleTarget{assetID: "etcd", category: CategoryControlPlane, rule: "etcd"}},
	{"kubelet", ruleTarget{assetID: "kubelet", category: CategoryNodeAgent, rule: "kubelet"}},
	{"kube-proxy", ruleTarget{assetID: "kube-proxy", category: CategoryNodeAgent, rule: "kube-proxy"}},
	{"coredns", ruleTarget{assetID: "coredns-directory", category: CategoryDNS, rule: "coredns"}},
	{"kube-dns", ruleTarget{assetID: "coredns-directory", category: CategoryDNS, rule: "kube-dns"}},
	{"ingress-nginx", ruleTarget{assetID: "ingress-controller", category: CategoryIngressController, rule: "ingress-nginx"}},
	{"traefik", ruleTarget{assetID: "ingress-controller", category: CategoryIngressController, rule: "traefik"}},
	{"postgres", ruleTarget{assetID: "database", category: CategoryDatabase, rule: "postgres"}},
	{"mysql", ruleTarget{assetID: "database-generic", category: CategoryDatabase, rule: "mysql"}},
	{"mariadb", ruleTarget{assetID: "database-generic", category: CategoryDatabase, rule: "mariadb"}},
	{"mongo", ruleTarget{assetID: "database-generic", category: CategoryDatabase, rule: "mongodb"}},
	{"redis", ruleTarget{assetID: "cache-express", category: CategoryCache, rule: "redis"}},
	{"valkey", ruleTarget{assetID: "cache-express", category: CategoryCache, rule: "valkey"}},
	{"memcached", ruleTarget{assetID: "cache-express", category: CategoryCache, rule: "memcached"}},
	{"kafka", ruleTarget{assetID: "kafka", category: CategoryEventStreaming, rule: "kafka"}},
	{"rabbitmq", ruleTarget{assetID: "message-broker", category: CategoryMessageBroker, rule: "rabbitmq"}},
	{"nats", ruleTarget{assetID: "message-broker", category: CategoryMessageBroker, rule: "nats"}},
	{"minio", ruleTarget{assetID: "object-storage", category: CategoryObjectStorage, rule: "minio"}},
	{"elasticsearch", ruleTarget{assetID: "search-engine", category: CategorySearchEngine, rule: "elasticsearch"}},
	{"opensearch", ruleTarget{assetID: "search-engine", category: CategorySearchEngine, rule: "opensearch"}},
	{"identity", ruleTarget{assetID: "application", category: CategoryApplication, rule: "business-service"}},
	{"notification", ruleTarget{assetID: "application", category: CategoryApplication, rule: "business-service"}},
	{"payment", ruleTarget{assetID: "application", category: CategoryApplication, rule: "business-service"}},
	{"worker", ruleTarget{assetID: "application", category: CategoryApplication, rule: "business-service"}},
	{"api", ruleTarget{assetID: "application", category: CategoryApplication, rule: "business-service"}},
}

func matchK8sComponent(e model.Entity) (model.Asset, bool) {
	labelKeys := []string{"component", "app.kubernetes.io/component", "k8s-app"}
	for _, key := range labelKeys {
		val := strings.TrimSpace(strings.ToLower(e.Labels[key]))
		if val == "" {
			continue
		}
		if target, ok := k8sComponentRules[val]; ok {
			return model.Asset{
				AssetID:              target.assetID,
				Category:             target.category,
				MatchedRule:          RulesVersion + "/k8s-component/" + target.rule,
				Evidence:             "component=" + val,
				ClassificationSource: SourceK8sComponent,
				Confidence:           0.95,
			}, true
		}
	}
	if strings.EqualFold(strings.TrimSpace(e.Labels["tier"]), "control-plane") {
		return model.Asset{
			AssetID:              "control-plane",
			Category:             CategoryControlPlane,
			MatchedRule:          RulesVersion + "/k8s-component/tier-control-plane",
			Evidence:             "label:tier=control-plane",
			ClassificationSource: SourceK8sComponent,
			Confidence:           0.90,
		}, true
	}
	return model.Asset{}, false
}

func matchImage(e model.Entity) (model.Asset, bool) {
	for _, c := range e.Containers {
		repo := normalizeImageRepo(c.Image)
		if repo == "" {
			continue
		}
		if target, ok := lookupImageTarget(repo); ok {
			return model.Asset{
				AssetID:              target.assetID,
				Category:             target.category,
				MatchedRule:          RulesVersion + "/image/" + target.rule,
				Evidence:             "image=" + repo,
				ClassificationSource: SourceImage,
				Confidence:           0.92,
			}, true
		}
	}
	return model.Asset{}, false
}

// normalizeImageRepo strips registry host, tags, and digests from an image reference.
func normalizeImageRepo(image string) string {
	ref := strings.TrimSpace(strings.ToLower(image))
	if ref == "" {
		return ""
	}
	if idx := strings.Index(ref, "@"); idx != -1 {
		ref = ref[:idx]
	}
	lastSlash := strings.LastIndex(ref, "/")
	if colon := strings.LastIndex(ref, ":"); colon > lastSlash {
		ref = ref[:colon]
	}
	parts := strings.Split(ref, "/")
	if len(parts) > 1 && (strings.Contains(parts[0], ".") || strings.Contains(parts[0], ":") || parts[0] == "localhost") {
		parts = parts[1:]
	}
	return strings.Join(parts, "/")
}

func lookupImageTarget(repo string) (ruleTarget, bool) {
	if target, ok := imageRepoRules[repo]; ok {
		return target, true
	}
	if idx := strings.LastIndex(repo, "/"); idx != -1 {
		base := repo[idx+1:]
		if target, ok := imageRepoRules[base]; ok {
			return target, true
		}
	}
	return ruleTarget{}, false
}

func matchLabelsAndNames(e model.Entity) (model.Asset, bool) {
	labelKeys := []string{"app.kubernetes.io/name", "app", "k8s-app", "name"}
	for _, key := range labelKeys {
		val := strings.TrimSpace(strings.ToLower(e.Labels[key]))
		if val == "" {
			continue
		}
		if target, ok := matchKeyword(val); ok {
			return model.Asset{
				AssetID:              target.assetID,
				Category:             target.category,
				MatchedRule:          RulesVersion + "/label/" + target.rule,
				Evidence:             "label:" + key + "=" + target.rule,
				ClassificationSource: SourceLabel,
				Confidence:           0.85,
			}, true
		}
	}

	for _, candidate := range []string{e.Name, e.ServiceName} {
		val := strings.TrimSpace(strings.ToLower(candidate))
		if val == "" {
			continue
		}
		if target, ok := matchKeyword(val); ok {
			return model.Asset{
				AssetID:              target.assetID,
				Category:             target.category,
				MatchedRule:          RulesVersion + "/name/" + target.rule,
				Evidence:             "name=" + target.rule,
				ClassificationSource: SourceName,
				Confidence:           0.80,
			}, true
		}
	}
	return model.Asset{}, false
}

func matchKeyword(val string) (ruleTarget, bool) {
	tokens := strings.FieldsFunc(val, func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || r == '/'
	})
	for _, kr := range keywordRules {
		if val == kr.keyword {
			return kr.target, true
		}
		for _, tok := range tokens {
			if tok == kr.keyword {
				return kr.target, true
			}
		}
	}
	return ruleTarget{}, false
}

var portRules = map[int32]ruleTarget{
	5432: {assetID: "database-generic", category: CategoryDatabase, rule: "port-5432"},
	3306: {assetID: "database-generic", category: CategoryDatabase, rule: "port-3306"},
	6379: {assetID: "cache-express", category: CategoryCache, rule: "port-6379"},
	9092: {assetID: "message-broker", category: CategoryMessageBroker, rule: "port-9092"},
	9200: {assetID: "search-engine", category: CategorySearchEngine, rule: "port-9200"},
}

func matchHeuristics(e model.Entity) (model.Asset, bool) {
	if strings.EqualFold(strings.TrimSpace(e.Kind), "Ingress") {
		return model.Asset{
			AssetID:              "ingress-controller",
			Category:             CategoryIngressController,
			MatchedRule:          RulesVersion + "/heuristic/ingress-kind",
			Evidence:             "kind=Ingress",
			ClassificationSource: SourceHeuristic,
			Confidence:           0.70,
		}, true
	}

	for _, p := range e.Ports {
		if target, ok := portRules[p.Port]; ok {
			return model.Asset{
				AssetID:              target.assetID,
				Category:             target.category,
				MatchedRule:          RulesVersion + "/heuristic/" + target.rule,
				Evidence:             target.rule,
				ClassificationSource: SourceHeuristic,
				Confidence:           0.65,
			}, true
		}
	}
	return model.Asset{}, false
}

func allowlistedKind(kind string) string {
	switch strings.TrimSpace(kind) {
	case "Pod", "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "CronJob", "Service", "Ingress", "Node":
		return strings.TrimSpace(kind)
	default:
		return "Unknown"
	}
}
