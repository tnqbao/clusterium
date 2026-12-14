# Clusterium WebSocket Stream Protocol (`/api/v1/stream`)

`GET /api/v1/stream` is served by `backend/internal/httpapi/stream.go` and streams cluster state snapshots and incremental deltas over WebSocket (`101 Switching Protocols`).

## 1. Handshake, Origin Check, and Capacity

- **Endpoint**: `GET /api/v1/stream`
- **Optional Query Parameters**:
  - `epoch` (`string`): Epoch identifier from a previously received `Snapshot` or `Delta`.
  - `after` (`uint64`): Last sequence number processed by the client within `epoch`.
- **HTTP Pre-Upgrade Responses**:
  - `101 Switching Protocols`: WebSocket upgrade succeeded.
  - `400 Bad Request`: Returned as JSON `{"error": "invalid after cursor"}` if after cannot be parsed as a base-10 unsigned 64-bit integer, or `{"error": "invalid epoch cursor"}` if epoch exceeds 128 bytes after trimming. Invalid WebSocket upgrade headers produce a plain-text HTTP error.
  - `403 Forbidden`: Returned when the `Origin` header is non-empty and fails the same-origin check (`http`/`https` scheme and case-insensitive `Host` match against `Request.Host`). Clients without an `Origin` header (such as CLI/Go clients) are allowed.
  - `503 Service Unavailable`: Returned as JSON `{"error": "too many stream subscribers"}` when active subscribers reach the cap (`defaultMaxSubscribers = 64`).

## 2. Initial Sync & Reconnect (`epoch` + `after`)

1. **Fresh connection** (no `epoch` query parameter):
   - The server reads `store.Snapshot()` (normalizing nil slices to `[]`), sends a `snapshot` message, and tracks `(curEpoch, curSeq)` from that snapshot.
2. **Reconnect resume** (`epoch` provided, with optional `after` defaulting to `0`):
   - The server calls `store.Since(epoch, after, 500)`.
   - **Resume succeeds (`ok == true`)**: If there are pending deltas (`len(deltas) > 0`), the server sends a `deltas` batch immediately without resending a full snapshot, and advances `curSeq` to the last delta's `sequence`.
   - **Resume fails (`ok == false`)**: When `epoch` does not match the store's current epoch or `after` predates the retained delta ring buffer, the server falls back to sending a full `snapshot` message and updates `(curEpoch, curSeq)`.

## 3. Message Formats (Illustrative Examples)

All server-to-client text frames are JSON objects matching `wsMessage` (`type`, plus `snapshot` or `deltas`). The JSON snippets below are **illustrative examples only**.

### Snapshot Message (Illustrative Example)

```json
{
  "type": "snapshot",
  "snapshot": {
    "epoch": "epoch-1",
    "sequence": 10,
    "entities": [
      {
        "uid": "pod-web-1",
        "kind": "Pod",
        "name": "web-1",
        "namespace": "prod",
        "node_name": "worker-1",
        "host_network": false,
        "terminating": false,
        "created": "2026-01-01T00:00:00Z"
      }
    ],
    "edges": [],
    "flows": [],
    "agents": []
  }
}
```

### Delta Batch Message (Illustrative Example)

Each tick (default `500ms`), the server fetches up to `defaultDeltaBatch = 500` deltas via `store.Since(curEpoch, curSeq, 500)`. If non-empty, it emits a single `deltas` message:

```json
{
  "type": "deltas",
  "deltas": [
    {
      "epoch": "epoch-1",
      "type": "entity_upsert",
      "id": "pod-new",
      "sequence": 11,
      "entity": {
        "uid": "pod-new",
        "kind": "Pod",
        "name": "new-1",
        "namespace": "prod",
        "node_name": "worker-1",
        "host_network": false,
        "terminating": false,
        "created": "2026-01-01T00:00:05Z"
      }
    }
  ]
}
```

Observed `delta.type` values emitted by the store and topology graph:
`entity_upsert`, `entity_remove`, `edge_upsert`, `edge_remove`, `flow_upsert`, `flow_remove`, `agent_upsert`, `agent_remove`, `lifecycle`.

## 4. Sequence Resync & Epoch Reset

If `store.Since(curEpoch, curSeq, 500)` returns `ok == false` during an active stream (for example, because the store reset its `epoch` or evicted older deltas before the client's `curSeq`), the server immediately takes a fresh `store.Snapshot()`, sends a `snapshot` message, and resets `(curEpoch, curSeq)` to the new snapshot.

## 5. Heartbeat & Connection Deadlines

- **Ping Interval**: `defaultPingPeriod = 15s` — the writer goroutine sends a WebSocket `Ping` control frame on this interval.
- **Pong Wait**: `defaultPongWait = 30s` — the reader goroutine sets a `30s` read deadline and extends it by `30s` whenever a `Pong` frame is received.
- **Write Wait**: `defaultWriteWait = 5s` — applied to every JSON message, `Ping`, and `Close` frame write.
- **Read Limit**: `maxWSReadBytes = 4096` bytes per incoming message.

## 6. Slow Consumer Behavior

Each subscriber has a bounded outbound buffer (`defaultSendBuffer = 16` messages).

- When the queue is full, the producer defers work without advancing the cursor; the WebSocket drop counter counts these pressure events, not necessarily lost deltas.
- Once capacity is available, replay resumes from the retained cursor. If a replay gap exists, the producer sends a fresh snapshot.
- A failed enqueue releases its reservation and requests a fresh snapshot on a later tick.
- Slow consumers never block the stream producer or other subscribers.

### Shared snapshot work budget
REST inventory and metrics requests and queued/in-flight WebSocket snapshots or delta batches share four work reservations. A saturated REST request returns 503; a WebSocket producer defers until capacity is available. Reservations are acquired before copying state and released after writing or discarding the message. Health/readiness probes and the static manifest do not consume these slots. Readiness requires every tracked discovery controller and a healthy store. These are concurrency bounds, not a measured heap or network throughput budget.

### Browser live-stream admission

The browser does not report a fresh connection as live until it accepts a complete snapshot. A valid resume may be idle. Invalid frames, cursor gaps and rejected snapshots preserve the last valid state and retry without a cursor using capped backoff. The client admits at most 500 deltas per frame and bounds the entity, edge, flow and agent mirrors to the current Core defaults, including derived and observed edges. These are record-count limits, not heap or network-byte guarantees. A slow REST fallback request is allowed to span poll intervals up to an independent deadline; late results from expired requests are ignored. The current numeric JSON protocol is unchanged; the browser refuses cursors outside JavaScript's safe integer range rather than rounding them.

### Replay and live activity

A delta message can include the optional boolean `live: true`. After a successful resume, Core freezes the store's sequence at connection setup and sends earlier records as state-only batches (the field is absent). No batch crosses that boundary. After a fresh snapshot, the boundary is the snapshot's sequence. The browser can update its topology without this marker, but does not animate network activity from such frames. Replay, REST snapshots and replacement snapshots are baselines, not newly observed trips.
