"""Install the requested Blender exports and refresh the embedded catalog."""
import json
from pathlib import Path
import shutil
import struct
import sys

root = Path(__file__).resolve().parents[3]
path = root / "backend/assets/manifest.json"
models = root / "frontend/public/models"
exports = Path(sys.argv[1])
groups = {
    "compute": (
        "compute:web_server:web-showroom", "compute:worker:worker-workshop",
        "compute:scheduler:scheduler-dispatch", "compute:workflow_engine:workflow-factory",
        "compute:ai_inference:inference-lab", "data:cache:cache-express",
        "data:search_engine:search-library", "data:database:database-generic",
    ),
    "network": (
        "storage:block_storage:block-storage-modules", "storage:file_storage:file-storage-archive",
        "storage:backup:backup-bunker", "messaging:message_broker:message-broker",
        "messaging:mail_server:mail-post-office", "networking:api_gateway:api-gateway",
        "networking:load_balancer:external-lb-terminal", "networking:service_discovery:discovery-office",
        "networking:service_mesh:mesh-control-hub", "networking:cni:cni-infrastructure",
        "networking:tunnel:tunnel-station",
    ),
    "ops": (
        "security:identity_provider:identity-checkpoint", "security:secret_manager:secure-vault",
        "security:certificate_manager:certification-office", "security:security_scanner:inspection-station",
        "security:runtime_security:runtime-watchtower", "observability:metrics:monitoring-station",
        "observability:logging:records-center", "observability:tracing:tracking-center",
        "observability:dashboard:dashboard-command-center", "observability:alerting:emergency-station",
        "observability:telemetry_collector:telemetry-collection",
    ),
    "platform": (
        "platform:container_registry:registry-warehouse", "platform:configuration:configuration-office",
        "platform:ci:ci-assembly-plant", "platform:cd:cd-deployment-center",
        "platform:autoscaler:autoscaler-dispatch", "platform:policy_engine:policy-office",
        "platform:operator:operator-workshop", "unknown:unknown:generic-building",
    ),
}

manifest = json.loads(path.read_text())
index = {item["id"]: item for item in manifest}
for key in sys.argv[2:]:
    for entry in groups[key]:
        family, role, name = entry.split(":")
        file = name + ".glb"
        data = (exports / file).read_bytes()
        version, size, json_size, json_magic = struct.unpack_from("<IIII", data, 4)
        if data[:4] != b"glTF" or version != 2 or size != len(data) or json_magic != 0x4E4F534A:
            raise ValueError(f"invalid export: {name}")
        g = json.loads(data[20:20 + json_size])
        p = [primitive for mesh in g["meshes"] for primitive in mesh["primitives"]]
        triangles = sum(g["accessors"][x["indices"]]["count"] // 3 for x in p)
        coords = [g["accessors"][x["attributes"]["POSITION"]] for x in p]
        lo = [min(a["min"][i] for a in coords) for i in range(3)]
        hi = [max(a["max"][i] for a in coords) for i in range(3)]
        bounds = [round(hi[i] - lo[i], 3) for i in (0, 2, 1)]
        if abs(lo[1]) > .001 or len(g["nodes"]) != 1 or g.get("animations") or g.get("images"):
            raise ValueError(f"wrong origin or unexpected animation/objects: {name}")
        if len(g["materials"]) > 6 or triangles > 2_400 or len(data) > 140_000:
            raise ValueError(f"model budget exceeded: {name} ({triangles}, {len(data)})")
        item = index.get(name)
        if item is None:
            item = {"id": name, "file": file, "sheet": "Functional catalog"}
            manifest.append(item)
        item.update(component_category=family, component_type=role, variant=name,
                    bounds_m=bounds, pivot="bottom-center", base_triangles=triangles,
                    exported_nodes=1, exported_triangles=triangles, bytes=len(data))
        shutil.copyfile(exports / file, models / file)
        print(name, bounds, triangles, len(data))
path.write_text(json.dumps(manifest, indent=2, ensure_ascii=False) + "\n")
