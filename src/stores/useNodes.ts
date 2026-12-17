import { useCallback, useEffect, useRef, useState } from "react";
import { Channel } from "mygo-runtime";
import {
  NodesService,
  ProbeService,
  type Node,
  type NodeTest,
  type Subscription,
  type TestProgress,
} from "../mygo";
import { errorMessage } from "../lib/format";

export type TestKind = "tcping" | "delay" | "speed";

export interface TestTask {
  kind: TestKind;
  done: number;
  total: number;
  current?: string;
}

export interface NodesState {
  loading: boolean;
  error: string | null;
  nodes: Node[];
  subscriptions: Subscription[];
  tests: Record<string, Record<string, NodeTest>>;
}

export function useNodes() {
  const [state, setState] = useState<NodesState>({
    loading: true,
    error: null,
    nodes: [],
    subscriptions: [],
    tests: {},
  });
  const [task, setTask] = useState<TestTask | null>(null);
  const channelRef = useRef<Channel<TestProgress> | null>(null);

  const reload = useCallback(async () => {
    try {
      const [nodes, subscriptions, tests] = await Promise.all([
        NodesService.listNodes(),
        NodesService.listSubscriptions(),
        NodesService.listTests(),
      ]);
      setState({ loading: false, error: null, nodes, subscriptions, tests });
    } catch (e) {
      setState((s) => ({ ...s, loading: false, error: errorMessage(e) }));
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  // Cancel a running test if the page unmounts.
  useEffect(() => {
    return () => {
      channelRef.current?.close();
    };
  }, []);

  const applyTest = useCallback((p: TestProgress) => {
    if (!p.nodeId) return;
    const id = p.nodeId;
    const tr: NodeTest = {
      nodeId: id,
      kind: p.kind,
      value: p.value,
      error: p.error ?? "",
      testedAt: p.testedAt ?? Math.floor(Date.now() / 1000),
    };
    setState((s) => ({
      ...s,
      tests: { ...s.tests, [id]: { ...(s.tests[id] ?? {}), [p.kind]: tr } },
    }));
  }, []);

  const runTest = useCallback(
    async (kind: TestKind, ids: string[]) => {
      if (channelRef.current) return;
      const ch = new Channel<TestProgress>();
      channelRef.current = ch;
      setTask({ kind, done: 0, total: 0 });
      const call =
        kind === "tcping"
          ? ProbeService.testTCPing(ids, ch)
          : kind === "delay"
            ? ProbeService.testDelay(ids, ch)
            : ProbeService.testSpeed(ids, ch);
      const done = call.catch((e: unknown) => {
        setState((s) => ({ ...s, error: errorMessage(e) }));
      });
      try {
        for await (const p of ch) {
          if (!p.started) applyTest(p);
          setTask((t) => (t ? { ...t, done: p.done, total: p.total, current: p.nodeId } : t));
        }
      } catch {
        // Channel closed by cancel or page unmount.
      }
      await done;
      channelRef.current = null;
      setTask(null);
      await reload();
    },
    [applyTest, reload],
  );

  const cancelTest = useCallback(() => {
    channelRef.current?.close();
  }, []);

  const clearError = useCallback(() => setState((s) => ({ ...s, error: null })), []);

  return { ...state, task, reload, runTest, cancelTest, clearError };
}
