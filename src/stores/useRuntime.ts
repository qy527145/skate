import { useCallback, useEffect, useState } from "react";
import { Channel } from "../lib/rpc";
import { RuntimeService, StrategiesService, type RuntimeStatus, type TrafficSample } from "../mygo";
import { errorMessage } from "../lib/format";

export interface RuntimeState {
  status: RuntimeStatus | null;
  error: string | null;
  busy: boolean;
  traffic: TrafficSample | null;
  samples: TrafficSample[];
}

export function useRuntime() {
  const [status, setStatus] = useState<RuntimeStatus | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [traffic, setTraffic] = useState<TrafficSample | null>(null);
  const [samples, setSamples] = useState<TrafficSample[]>([]);

  const refresh = useCallback(async () => {
    try {
      const s = await RuntimeService.status();
      setStatus(s);
    } catch (e) {
      setError(errorMessage(e));
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const run = useCallback(
    async <T,>(fn: () => Promise<T>): Promise<T | undefined> => {
      setBusy(true);
      setError(null);
      try {
        const res = await fn();
        await refresh();
        return res;
      } catch (e) {
        setError(errorMessage(e));
        await refresh();
        return undefined;
      } finally {
        setBusy(false);
      }
    },
    [refresh],
  );

  const start = useCallback(
    (strategy: string, systemProxy: boolean) => run(() => RuntimeService.start(strategy, systemProxy)),
    [run],
  );
  const stop = useCallback(() => run(() => RuntimeService.stop()), [run]);
  const setStrategy = useCallback((strategy: string) => run(() => RuntimeService.setStrategy(strategy)), [run]);
  const setSystemProxy = useCallback((enabled: boolean) => run(() => RuntimeService.setSystemProxy(enabled)), [run]);
  const setTun = useCallback((enabled: boolean) => run(() => RuntimeService.setTun(enabled)), [run]);
  const setGateway = useCallback(
    (enabled: boolean, interfaces: string, cidrs: string) =>
      run(() => RuntimeService.setGateway(enabled, interfaces, cidrs)),
    [run],
  );
  const setCaptureAndMitmweb = useCallback(
    (enabled: boolean) => run(() => RuntimeService.setCaptureAndMitmweb(enabled)),
    [run],
  );
  const setCapture = useCallback((enabled: boolean) => run(() => RuntimeService.setCapture(enabled)), [run]);
  const setAllowLan = useCallback(
    (enabled: boolean) => run(() => RuntimeService.setAllowLan(enabled)),
    [run],
  );
  const setMixedPort = useCallback(
    (port: number) => run(() => RuntimeService.setMixedPort(port)),
    [run],
  );
  const selectNode = useCallback(
    (groupID: string, nodeID: string) =>
      run(async () => {
        const current = await RuntimeService.status();
        await StrategiesService.selectNode(current.strategy, groupID, nodeID);
      }),
    [run],
  );

  const running = status?.running ?? false;
  useEffect(() => {
    if (!running) {
      setTraffic(null);
      setSamples([]);
      return;
    }
    const ch = new Channel<TrafficSample>();
    let stopped = false;
    const done = RuntimeService.watchTraffic(ch).catch(() => {});
    (async () => {
      try {
        for await (const s of ch) {
          if (stopped) break;
          setTraffic(s);
          setSamples((prev) => [...prev.slice(-119), s]);
        }
      } catch {
        // Stream ended.
      }
    })();
    return () => {
      stopped = true;
      ch.close();
      void done;
    };
  }, [running]);

  return {
    status,
    error,
    busy,
    traffic,
    samples,
    refresh,
    start,
    stop,
    setStrategy,
    setSystemProxy,
    setTun,
    setGateway,
    setCapture,
    setCaptureAndMitmweb,
    setAllowLan,
    setMixedPort,
    selectNode,
    setError,
  };
}
