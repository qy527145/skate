import { create } from "zustand";
import { DiagnosticsService, type DiagnosticsReport } from "../mygo";
import { errorMessage } from "../lib/format";

interface DiagnosticsState {
  report: DiagnosticsReport | null;
  running: boolean;
  error: string | null;
  notice: string | null;
  fixingId: string | null;
  /** Whether a diagnosis has been started at least once this session. */
  started: boolean;
}

/**
 * Diagnostics state lives outside the page component so switching pages
 * keeps the last report and does not restart a running diagnosis.
 */
export const useDiagnosticsStore = create<DiagnosticsState>(() => ({
  report: null,
  running: false,
  error: null,
  notice: null,
  fixingId: null,
  started: false,
}));

export function setDiagnosticsError(error: string | null) {
  useDiagnosticsStore.setState({ error });
}

export function setDiagnosticsNotice(notice: string | null) {
  useDiagnosticsStore.setState({ notice });
}

export async function runDiagnostics() {
  if (useDiagnosticsStore.getState().running) return;
  useDiagnosticsStore.setState({ running: true, error: null, notice: null, started: true });
  try {
    const rep = await DiagnosticsService.run();
    useDiagnosticsStore.setState({ report: rep });
  } catch (e) {
    useDiagnosticsStore.setState({ error: errorMessage(e) });
  } finally {
    useDiagnosticsStore.setState({ running: false });
  }
}

/** Starts the first diagnosis of the session; later visits reuse the report. */
export function ensureDiagnostics() {
  if (useDiagnosticsStore.getState().started) return;
  void runDiagnostics();
}

export async function fixDiagnostic(id: string) {
  if (useDiagnosticsStore.getState().fixingId) return;
  useDiagnosticsStore.setState({ fixingId: id, error: null, notice: null });
  try {
    const rep = await DiagnosticsService.fix(id);
    useDiagnosticsStore.setState({ report: rep, notice: "修复完成，已重新检测" });
  } catch (e) {
    useDiagnosticsStore.setState({ error: errorMessage(e) });
  } finally {
    useDiagnosticsStore.setState({ fixingId: null });
  }
}
