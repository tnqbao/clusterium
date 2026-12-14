import { access, cp, mkdtemp, rename, rm } from "node:fs/promises";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const source = fileURLToPath(new URL("../out/", import.meta.url));
const parent = fileURLToPath(new URL("../../backend/internal/webui/", import.meta.url));
const destination = join(parent, "dist");
await access(join(source, "index.html"));
await access(join(source, "_next", "static"));
const staging = await mkdtemp(join(parent, ".dist-stage-"));
try {
  await cp(source, join(staging, "dist"), { recursive: true, errorOnExist: true, force: false });
  await rm(destination, { recursive: true, force: true });
  await rename(join(staging, "dist"), destination);
} finally {
  await rm(staging, { recursive: true, force: true });
}
