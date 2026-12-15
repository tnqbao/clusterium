# PostgreSQL warehouse (Clusterium self-contained GLB)

Run build_database_warehouse.py in Blender with WAREHOUSE_OUT set to an absolute
output directory. This creates a review scene and exports only the warehouse
mesh collection as database.glb, excluding the review lights, cameras and ground.
postgresql-warehouse.blend retains independently editable shutters, staging
pallets, unlit dock indicators, forklift and forks.

The original local bounds are retained: Blender X ±4.50, Y ±2.74, Z 0–4.14 m.
The GLB is Y-up, with a bottom-center origin and the loading docks facing GLB +Z.
The existing demo forklift movement still identifies Forklift and Fork tine
components. It is illustrative, not database telemetry. No GLB animation clips
or live status changes are included. For future door, pallet or indicator
motion, opt the relevant GLB nodes out of static batching in the renderer.

The sign uses the unmodified [PostgreSQL press-kit Slonik icon](https://www.postgresql.org/media/img/about/press/elephant64.png).
PostgreSQL and the Slonik Logo are registered trademarks of the PostgreSQL
Community Association. See the [PostgreSQL trademark policy](https://www.postgresql.org/about/policies/trademarks/).

The city animates at most four visible warehouses at a time, prioritizing the selected warehouse, and caps idle decorative draws near 30 FPS. In views with more than 24 models or repeated slow frames, forklifts stay parked until the view is narrowed. Camera motion,
observed network traffic, and construction keep their normal drawing cadence.
Browser fixtures exercise GLB decoding, the four-warehouse animation cap and parked forklifts on a 100-Pod map.

## CoreDNS directory station

Set `DNS_OUT` to an export directory and execute `build_coredns_directory.py` in Blender (or via Blender MCP).
The scene-only `.blend` includes two review cameras. The GLB excludes cameras,
lighting, and the review floor. The roof globe and lookup panel are static landmarks:
they never indicate queries or traffic. Keep the original bottom-center pivot
and the one-mesh, seven-material renderer budget when updating the model.

The Directory Center uses matte indigo roofing, restrained purple accents,
and cyan on steel for the lookup display. Pavement belongs to the model, but
landscape colors belong to the map. No emission or texture is required.
