import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { Box3 } from "three";
import { GLTFLoader } from "three/addons/loaders/GLTFLoader.js";
import manifest from "../../backend/assets/manifest.json";
import { ALLOWLISTED_ASSET_IDS } from "../src/city-layout";

const required = [
  "application", "web_server", "worker", "scheduler", "workflow_engine", "ai_inference",
  "database", "cache", "search_engine", "object_storage", "block_storage", "file_storage", "backup",
  "message_broker", "event_streaming", "mail_server", "api_gateway", "load_balancer", "reverse_proxy",
  "dns", "service_discovery", "service_mesh", "cni", "tunnel", "identity_provider", "secret_manager",
  "certificate_manager", "security_scanner", "runtime_security", "metrics", "logging", "tracing",
  "dashboard", "alerting", "telemetry_collector", "container_registry", "configuration", "ci", "cd",
  "autoscaler", "policy_engine", "operator", "unknown",
];

test("every functional type has one default and every gallery file is a self-contained GLB", async () => {
  const roles = manifest.flatMap((item) => item.default_for_type ? [item.component_type] : []);
  assert.deepEqual(roles.sort(), [...required].sort());
  for (const row of manifest) {
    assert.ok(ALLOWLISTED_ASSET_IDS.has(row.id));
    const b = await readFile(new URL("../public/models/" + row.file, import.meta.url));
    assert.equal(b.length, row.bytes, row.id);
    assert.equal(b.readUInt32LE(4), 2, row.id);
    const glb = JSON.parse(b.subarray(20, 20 + b.readUInt32LE(12)).toString());
    assert.ok(glb.buffers?.every((item: { uri?: string }) => !item.uri), row.id);
    assert.ok(!glb.images || glb.images.every((item: { uri?: string }) => !item.uri), row.id);
    if (glb.nodes.length === 1 && row.component_type && !glb.images?.length) {
      assert.ok(glb.materials.length <= 7 && !glb.animations?.length, row.id);
      const gltf = await new GLTFLoader().parseAsync(new Uint8Array(b).buffer, "");
      assert.ok(Math.abs(new Box3().setFromObject(gltf.scene).min.y) < .001, row.id);
    }
  }
});
