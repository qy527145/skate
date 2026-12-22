import type { NodeTest } from "../mygo";

export interface PrimaryDelay {
  ms: number;
  value: number;
  error: string;
  kind: "delay" | "tcping";
}

/**
 * The primary latency shown for a node: a successful real delay test first,
 * then a successful TCP probe. A failed delay test falls back to TCP when the
 * TCP probe passed, so a transient timeout does not hide a reachable node.
 */
export function primaryDelay(test?: Record<string, NodeTest>): PrimaryDelay | null {
  const d = test?.delay;
  const tc = test?.tcping;
  if (d && !d.error && d.value > 0) return { ms: Math.round(d.value), value: d.value, error: "", kind: "delay" };
  if (tc && !tc.error && tc.value > 0) return { ms: Math.round(tc.value), value: tc.value, error: "", kind: "tcping" };
  const failed = d?.error || tc?.error;
  if (!failed) return null;
  return { ms: Infinity, value: Number.POSITIVE_INFINITY, error: failed, kind: d?.error ? "delay" : "tcping" };
}
