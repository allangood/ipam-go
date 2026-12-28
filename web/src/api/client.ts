export class ApiError extends Error {
  status: number;
  detail?: string;
  step?: string;
  warnings?: string[];
  constructor(status: number, message: string, detail?: string, step?: string, warnings?: string[]) {
    super(message);
    this.status = status;
    this.detail = detail;
    this.step = step;
    this.warnings = warnings;
  }
}

// A 401 from these means "not signed in yet", not "session expired".
const NO_SIGNOUT_EVENT = new Set(["/login", "/me", "/logout"]);

export async function api<T>(method: "GET" | "POST" | "PUT" | "DELETE", path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, credentials: "same-origin" };
  if (method !== "GET") {
    init.headers = { "Content-Type": "application/json" };
    init.body = JSON.stringify(body ?? {});
  }
  const res = await fetch(`/api${path}`, init);
  const text = await res.text();
  let data: { error?: string; detail?: string; step?: string; warnings?: string[] } | undefined;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
  }
  if (!res.ok) {
    if (res.status === 401 && !NO_SIGNOUT_EVENT.has(path)) {
      window.dispatchEvent(new Event("ipam:unauthorized"));
    }
    throw new ApiError(res.status, data?.error ?? res.statusText, data?.detail, data?.step, data?.warnings);
  }
  return data as T;
}

export function describeError(e: unknown): string {
  if (e instanceof ApiError) return e.detail ? `${e.message}: ${e.detail}` : e.message;
  return e instanceof Error ? e.message : String(e);
}
