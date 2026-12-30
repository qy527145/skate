// Transport-neutral RPC client used by the generated src/mygo.ts bindings.
//
// Inside the mygo desktop window calls go through mygo-runtime's window.mygo
// bridge. In a normal browser they go through the headless server in
// internal/webui: regular calls POST JSON to /api/rpc, streaming calls POST
// JSON to /api/rpc/stream and consume newline-delimited JSON.

import { Channel as MygoChannel, callWith as mygoCallWith, isMyGo } from "mygo-runtime";

export interface CallOptions {
  signal?: AbortSignal;
}

export interface Cancellable<A extends unknown[], R> {
  (...args: A): Promise<R>;
  with(options: CallOptions): (...args: A) => Promise<R>;
}

interface DesktopChannelImpl {
  onmessage: ((value: unknown) => void) | null;
  onclose: (() => void) | null;
  close(): void;
}

/** True when the page runs inside the mygo desktop window. */
export function isDesktopRuntime(): boolean {
  return isMyGo();
}

let unauthorizedListener: (() => void) | null = null;

/**
 * Registers the callback fired when a browser RPC call gets HTTP 401, so the
 * app can return to the login screen. Only one listener (the app shell) is
 * expected.
 */
export function onUnauthorized(listener: (() => void) | null): void {
  unauthorizedListener = listener;
}

export class Channel<T = unknown> implements AsyncIterable<T> {
  onmessage: ((value: T) => void) | null = null;
  onclose: (() => void) | null = null;

  private _closed = false;
  private queue: T[] = [];
  private waiters: Array<(result: IteratorResult<T>) => void> = [];
  private desktopImpl: DesktopChannelImpl | null = null;
  private abortCall: (() => void) | null = null;

  constructor(onmessage?: (value: T) => void) {
    if (onmessage) this.onmessage = onmessage;
  }

  get closed(): boolean {
    return this._closed;
  }

  /** Delivers a value received from the transport. */
  _receive(value: T): void {
    if (this._closed) return;
    if (this.onmessage) {
      try {
        this.onmessage(value);
      } catch (e) {
        setTimeout(() => {
          throw e;
        });
      }
      return;
    }
    const waiter = this.waiters.shift();
    if (waiter) waiter({ value, done: false });
    else this.queue.push(value);
  }

  /** Marks the channel closed without canceling an underlying call. */
  _finish(): void {
    if (this._closed) return;
    this._closed = true;
    const waiters = this.waiters;
    this.waiters = [];
    for (const w of waiters) w({ value: undefined as unknown as T, done: true });
    if (this.onclose) {
      try {
        this.onclose();
      } catch (e) {
        setTimeout(() => {
          throw e;
        });
      }
    }
  }

  _attachDesktop(impl: DesktopChannelImpl): void {
    this.desktopImpl = impl;
  }

  _detachDesktop(): void {
    this.desktopImpl = null;
  }

  _setAbort(fn: () => void): void {
    this.abortCall = fn;
  }

  _clearAbort(): void {
    this.abortCall = null;
  }

  /**
   * Closes the channel. In the browser this aborts the request, which cancels
   * the Go method's context; on desktop it closes the mygo channel, which
   * does the same.
   */
  close(): void {
    if (this._closed) return;
    const abort = this.abortCall;
    const impl = this.desktopImpl;
    this.abortCall = null;
    this.desktopImpl = null;
    this._finish();
    if (abort) abort();
    if (impl) {
      try {
        impl.close();
      } catch {
        // Already closed.
      }
    }
  }

  [Symbol.asyncIterator](): AsyncIterator<T> {
    return {
      next: () => {
        if (this.queue.length > 0) {
          const value = this.queue.shift() as T;
          return Promise.resolve({ value, done: false });
        }
        if (this._closed) return Promise.resolve({ value: undefined as unknown as T, done: true });
        return new Promise<IteratorResult<T>>((resolve) => {
          this.waiters.push(resolve);
        });
      },
      return: () => {
        this.close();
        return Promise.resolve({ value: undefined as unknown as T, done: true });
      },
    };
  }
}

function callError(message: string): Error {
  const err = new Error(message);
  err.name = "CallError";
  return err;
}

function abortError(signal?: AbortSignal): Error {
  if (signal?.reason instanceof Error) return signal.reason;
  const err = new Error("mygo: the call was aborted");
  err.name = "AbortError";
  return err;
}

function isAbortError(err: unknown): boolean {
  return err instanceof Error && err.name === "AbortError";
}

async function desktopCall(method: string, args: unknown[], options?: CallOptions): Promise<unknown> {
  const mapped = args.map((arg) => {
    if (arg instanceof Channel) {
      const impl = new (MygoChannel as new () => DesktopChannelImpl)();
      impl.onmessage = (value: unknown) => arg._receive(value);
      impl.onclose = () => arg._finish();
      arg._attachDesktop(impl);
      return impl;
    }
    return arg;
  });
  try {
    return await mygoCallWith(method, mapped, options);
  } finally {
    for (const arg of args) {
      if (arg instanceof Channel) {
        arg._detachDesktop();
        arg._finish();
      }
    }
  }
}

async function rpcError(res: Response): Promise<Error> {
  const text = await res.text();
  let message = text.trim();
  try {
    const parsed = JSON.parse(message) as { error?: string };
    if (parsed?.error) message = parsed.error;
  } catch {
    // Plain-text error body.
  }
  if (!message) message = `HTTP ${res.status}`;
  return callError(message);
}

async function webUnaryCall(method: string, body: string, signal: AbortSignal): Promise<unknown> {
  const res = await fetch("/api/rpc", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body,
    signal,
    credentials: "same-origin",
    cache: "no-store",
  });
  if (res.status === 401) {
    unauthorizedListener?.();
    throw callError("需要登录");
  }
  if (!res.ok) throw await rpcError(res);
  const data = (await res.json()) as { result?: unknown; error?: string };
  if (data.error) throw callError(data.error);
  return data.result;
}

async function webStreamCall(
  body: string,
  channels: Array<{ index: number; ch: Channel<unknown> }>,
  signal: AbortSignal,
): Promise<unknown> {
  const res = await fetch("/api/rpc/stream", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body,
    signal,
    credentials: "same-origin",
    cache: "no-store",
  });
  if (res.status === 401) {
    unauthorizedListener?.();
    throw callError("需要登录");
  }
  if (!res.ok) throw await rpcError(res);
  if (!res.body) throw callError("响应没有内容");

  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  let result: unknown = undefined;
  let callErr: Error | null = null;

  const handleLine = (line: string) => {
    if (!line.trim()) return;
    const msg = JSON.parse(line) as {
      type: string;
      channel?: number;
      value?: unknown;
      result?: unknown;
      error?: string;
    };
    if (msg.type === "value") {
      const target = channels.find((c) => c.index === msg.channel)?.ch;
      target?._receive(msg.value);
    } else if (msg.type === "result") {
      result = msg.result;
    } else if (msg.type === "error") {
      callErr = callError(msg.error || "调用失败");
    }
  };

  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let nl = buffer.indexOf("\n");
    while (nl >= 0) {
      handleLine(buffer.slice(0, nl));
      buffer = buffer.slice(nl + 1);
      nl = buffer.indexOf("\n");
    }
  }
  buffer += decoder.decode();
  if (buffer.trim()) handleLine(buffer);
  if (callErr) throw callErr;
  return result;
}

async function webCall(method: string, args: unknown[], options?: CallOptions): Promise<unknown> {
  const channels: Array<{ index: number; ch: Channel<unknown> }> = [];
  const mapped = args.map((arg) => {
    if (arg instanceof Channel) {
      channels.push({ index: channels.length, ch: arg as Channel<unknown> });
      return null;
    }
    return arg;
  });

  const controller = new AbortController();
  let channelClosed = false;
  const abortByChannel = () => {
    channelClosed = true;
    controller.abort();
  };
  for (const { ch } of channels) ch._setAbort(abortByChannel);

  const external = options?.signal;
  const onExternalAbort = () => controller.abort();
  const cleanup = () => {
    external?.removeEventListener("abort", onExternalAbort);
    for (const { ch } of channels) {
      ch._clearAbort();
      ch._finish();
    }
  };
  if (external?.aborted) {
    cleanup();
    throw abortError(external);
  }
  external?.addEventListener("abort", onExternalAbort, { once: true });

  const body = JSON.stringify({ method, args: mapped });
  try {
    if (channels.length > 0) {
      return await webStreamCall(body, channels, controller.signal);
    }
    return await webUnaryCall(method, body, controller.signal);
  } catch (e) {
    if (channelClosed && !external?.aborted) return undefined;
    if (isAbortError(e) || external?.aborted) throw abortError(external);
    throw e;
  } finally {
    cleanup();
  }
}

/** Calls a bound Go method by name. */
export function callWith<R = unknown>(method: string, args: unknown[], options?: CallOptions): Promise<R> {
  const promise = isDesktopRuntime()
    ? desktopCall(method, args, options)
    : webCall(method, args, options);
  return promise as Promise<R>;
}

/** Binds a bound Go method by name, mirroring mygo-runtime's bind. */
export function bind<A extends unknown[], R>(method: string, args: (...a: A) => unknown[]): Cancellable<A, R> {
  const bound = ((...a: A) => callWith<R>(method, args(...a))) as Cancellable<A, R>;
  bound.with = (options: CallOptions) => (...a: A) => callWith<R>(method, args(...a), options);
  return bound;
}
