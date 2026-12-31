// Web console authentication client. Only used in the browser; the desktop
// app has no login gate.

export interface AuthStatus {
  configured: boolean;
  authenticated: boolean;
  language?: "zh" | "en";
  /** Source IP of the browser that made the request, as seen by the server. */
  clientIp?: string;
}

export class AuthError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = "AuthError";
    this.status = status;
  }
}

async function authFetch<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      credentials: "same-origin",
      cache: "no-store",
      ...init,
    });
  } catch {
    throw new AuthError("无法连接服务端，请检查 skate 是否正在运行", 0);
  }
  const text = await res.text();
  let data: { error?: string } & Record<string, unknown> = {};
  if (text.trim()) {
    try {
      data = JSON.parse(text);
    } catch {
      // Non-JSON error body.
    }
  }
  if (!res.ok) {
    throw new AuthError(data.error || text.trim() || `请求失败（HTTP ${res.status}）`, res.status);
  }
  return data as T;
}

function postJSON<T>(path: string, body: unknown): Promise<T> {
  return authFetch<T>(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
}

export const AuthService = {
  status(): Promise<AuthStatus> {
    return authFetch<AuthStatus>("/api/auth/status");
  },
  setup(password: string): Promise<{ ok: boolean }> {
    return postJSON("/api/auth/setup", { password });
  },
  login(password: string): Promise<{ ok: boolean }> {
    return postJSON("/api/auth/login", { password });
  },
  logout(): Promise<{ ok: boolean }> {
    return postJSON("/api/auth/logout", {});
  },
  changePassword(currentPassword: string, newPassword: string): Promise<{ ok: boolean }> {
    return postJSON("/api/auth/password", { currentPassword, newPassword });
  },
};
