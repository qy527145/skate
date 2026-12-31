import type { NodeTest } from "../mygo";

export interface PrimaryDelay {
  ms: number;
  value: number;
  error: string;
  kind: "delay" | "tcping";
}

/**
 * The primary latency shown for a node: the latest delay test result when
 * one exists (a failure is reported as an error rather than hidden by an
 * older TCP probe); otherwise the TCP probe result.
 */
export function primaryDelay(test?: Record<string, NodeTest>): PrimaryDelay | null {
  const d = test?.delay;
  if (d) {
    if (!d.error && d.value > 0) return { ms: Math.round(d.value), value: d.value, error: "", kind: "delay" };
    return { ms: Infinity, value: Number.POSITIVE_INFINITY, error: d.error || "失败", kind: "delay" };
  }
  const tc = test?.tcping;
  if (tc) {
    if (!tc.error && tc.value > 0) return { ms: Math.round(tc.value), value: tc.value, error: "", kind: "tcping" };
    return { ms: Infinity, value: Number.POSITIVE_INFINITY, error: tc.error || "失败", kind: "tcping" };
  }
  return null;
}
