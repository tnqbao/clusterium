const MODEL_FETCH_DEADLINE_MS = 15_000;

export async function fetchModelBytes(
  url: string,
  scope: AbortSignal,
  deadlineMs = MODEL_FETCH_DEADLINE_MS,
): Promise<ArrayBuffer> {
  scope.throwIfAborted();
  const request = new AbortController();
  const abort = () => request.abort(scope.reason);
  scope.addEventListener("abort", abort, { once: true });
  const deadline = setTimeout(() => request.abort(), deadlineMs);
  try {
    const response = await fetch(url, { signal: request.signal });
    if (!response.ok) {
      request.abort();
      throw new Error(`Model request failed: HTTP ${response.status}`);
    }

    return await response.arrayBuffer();
  } finally {
    clearTimeout(deadline);
    scope.removeEventListener("abort", abort);
  }
}
