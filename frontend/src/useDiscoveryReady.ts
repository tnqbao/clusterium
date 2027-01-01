"use client";

import { useEffect, useState } from "react";
import { isDiscoveryReady } from "./incidents";

/** One bounded same-origin probe; WebSocket transport alone is not readiness. */
export function useDiscoveryReady(enabled: boolean): boolean {
  const [ready, setReady] = useState(false);
  useEffect(() => {
    setReady(false);
    if (!enabled) return;
    let active = true;
    let next: ReturnType<typeof setTimeout>;
    let controller: AbortController | undefined;
    const poll = async () => {
      controller = new AbortController();
      const timeout = setTimeout(() => controller?.abort(), 3000);
      try {
        const response = await fetch("/readyz", { cache: "no-store", signal: controller.signal });
        const confirmed = response.ok && isDiscoveryReady(await response.json());
        if (active) setReady(confirmed);
      } catch {
        if (active) setReady(false);
      } finally {
        clearTimeout(timeout);
        if (active) next = setTimeout(poll, 5000);
      }
    };
    void poll();
    return () => {
      active = false;
      clearTimeout(next);
      controller?.abort();
    };
  }, [enabled]);
  return enabled && ready;
}
