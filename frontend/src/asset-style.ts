export type AssetStyle = "simple" | "detailed";
export const ASSET_STYLE_KEY = "clusterium:asset-style:v1";

const compactTypes: Readonly<Record<string, string>> = {
  application: "application-compact", web_server: "application-compact",
  worker: "background-worker", scheduler: "background-worker", workflow_engine: "background-worker",
  ai_inference: "application-compact",
  database: "database-generic", cache: "cache-express", search_engine: "database-generic",
  object_storage: "object-storage", block_storage: "database-generic", file_storage: "database-generic",
  backup: "database-generic", container_registry: "object-storage",
  message_broker: "message-broker", event_streaming: "message-broker", mail_server: "message-broker",
  api_gateway: "ingress-dispatch-center", load_balancer: "external-lb-terminal",
  reverse_proxy: "ingress-dispatch-center", dns: "coredns-directory", service_discovery: "coredns-directory",
  service_mesh: "ingress-dispatch-center", cni: "kube-proxy-switchyard", tunnel: "ingress-dispatch-center",
  identity_provider: "application-compact", secret_manager: "etcd-vault", certificate_manager: "application-compact",
  security_scanner: "background-worker", runtime_security: "application-compact",
  metrics: "application-compact", logging: "application-compact", tracing: "application-compact",
  dashboard: "application-compact", alerting: "application-compact", telemetry_collector: "application-compact",
  configuration: "application-compact", ci: "background-worker", cd: "application-compact",
  autoscaler: "background-worker", policy_engine: "application-compact", operator: "background-worker",
  unknown: "generic-building",
};

const compactLegacy: Readonly<Record<string, string>> = {
  "application-urban-small": "application-compact", "object-storage-animated": "object-storage",
  "reverse-proxy-transit": "ingress-dispatch-center", database: "database-generic",
  kafka: "message-broker", redis: "cache-express",
};

export function assetForStyle(asset: string, type: string | undefined, style: AssetStyle): string {
  if (style === "detailed") return asset;
  if (type && Object.hasOwn(compactTypes, type)) return compactTypes[type];
  return Object.hasOwn(compactLegacy, asset) ? compactLegacy[asset] : asset;
}

/** Limit fetch/decode fan-out; once work starts it may finish, even if priority changes. */
export class AssetLoadQueue {
  private pending = new Map<string, () => Promise<void>>();
  private active = 0;
  private closed = false;

  constructor(private readonly limit = 3) {}

  add(id: string, run: () => Promise<void>) {
    if (this.closed || this.pending.has(id)) return;
    this.pending.set(id, run);
    this.pump();
  }

  close() {
    this.closed = true;
    this.pending.clear();
  }

  private pump() {
    while (!this.closed && this.active < this.limit) {
      const next = this.pending.entries().next();
      if (next.done) return;
      const [id, run] = next.value;
      this.pending.delete(id);
      this.active++;
      void Promise.resolve().then(() => this.closed ? undefined : run()).catch(() => {}).finally(() => {
        this.active--;
        this.pump();
      });
    }
  }
}
