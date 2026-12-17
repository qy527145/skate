import { useCallback, useEffect, useState } from "react";
import {
  NodesService,
  type Node,
  type NodeTest,
  type Subscription,
} from "../mygo";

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

  const reload = useCallback(async () => {
    try {
      const [nodes, subscriptions, tests] = await Promise.all([
        NodesService.listNodes(),
        NodesService.listSubscriptions(),
        NodesService.listTests(),
      ]);
      setState({ loading: false, error: null, nodes, subscriptions, tests });
    } catch (e) {
      setState((s) => ({ ...s, loading: false, error: String(e) }));
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  const testTCPing = useCallback(async (ids: string[]) => {
    try {
      await NodesService.testTCPing(ids);
      await reload();
    } catch (e) {
      setState((s) => ({ ...s, error: String(e) }));
    }
  }, [reload]);

  return { ...state, reload, testTCPing };
}
