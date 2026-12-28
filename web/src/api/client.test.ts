import { api, ApiError, describeError } from "./client";

afterEach(() => vi.unstubAllGlobals());

function stubFetch(status: number, body: string) {
  const fn = vi.fn(async (_url: string, _init?: RequestInit) => new Response(body, { status }));
  vi.stubGlobal("fetch", fn);
  return fn;
}

test("GET sends no body; JSON is parsed", async () => {
  const fn = stubFetch(200, '{"user":"admin"}');
  await expect(api("GET", "/me")).resolves.toEqual({ user: "admin" });
  expect(fn.mock.calls[0][0]).toBe("/api/me");
  expect(fn.mock.calls[0][1]?.body).toBeUndefined();
});

test("writes always send a JSON body", async () => {
  const fn = stubFetch(200, '{"ok":true}');
  await api("DELETE", "/subnets/1");
  const init = fn.mock.calls[0][1]!;
  expect(init.body).toBe("{}");
  expect((init.headers as Record<string, string>)["Content-Type"]).toBe("application/json");
});

test("error bodies become ApiError", async () => {
  stubFetch(502, '{"error":"save Kea config failed","detail":"disk full","step":"save Kea config"}');
  const err = (await api("POST", "/reservations", {}).catch((e) => e)) as ApiError;
  expect(err).toBeInstanceOf(ApiError);
  expect(err.status).toBe(502);
  expect(err.step).toBe("save Kea config");
  expect(describeError(err)).toBe("save Kea config failed: disk full");
});

test("401 on a normal endpoint signals sign-out; on /me it does not", async () => {
  const listener = vi.fn();
  window.addEventListener("ipam:unauthorized", listener);
  stubFetch(401, '{"error":"not signed in"}');
  await api("GET", "/subnets").catch(() => {});
  await api("GET", "/me").catch(() => {});
  window.removeEventListener("ipam:unauthorized", listener);
  expect(listener).toHaveBeenCalledTimes(1);
});
