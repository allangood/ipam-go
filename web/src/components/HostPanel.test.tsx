import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { HostPanel } from "./HostPanel";
import type { IPEntry, Subnet } from "../api/types";

const entry: IPEntry = {
  ip: "192.168.1.9", status: "offline", alive: false, rttMs: null, mac: "", hostname: "", dnsNames: null,
  firstSeen: null, lastSeen: null, leaseExpires: null, label: "", note: "",
};
const subnet = { id: 1, cidr: "192.168.1.0/24", keaSubnetId: 1 } as unknown as Subnet;

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn(async () => new Response("[]", { status: 200 })));
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("write actions are enabled when both services are reachable", () => {
  renderWithProviders(<HostPanel entry={entry} subnet={subnet} domain="lan" onClose={() => {}} />);
  expect(screen.getByRole("button", { name: "Add reservation" })).toBeEnabled();
  expect(screen.getByRole("button", { name: "Add DNS name" })).toBeEnabled();
});

test("Kea down disables reservations with a reason; AdGuard down disables DNS with a reason", () => {
  renderWithProviders(<HostPanel entry={entry} subnet={subnet} domain="lan" keaError="connection refused" dnsError="timeout" onClose={() => {}} />);
  expect(screen.getByRole("button", { name: "Add reservation" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Add DNS name" })).toBeDisabled();
  expect(screen.getByText(/Kea can't be reached: connection refused/)).toBeInTheDocument();
  expect(screen.getByText(/AdGuard can't be reached: timeout/)).toBeInTheDocument();
});

test("each DNS name can be edited: the form updates that name", async () => {
  const calls: { url: string; method: string; body: unknown }[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init: RequestInit) => {
      calls.push({ url, method: init.method ?? "GET", body: init.body ? JSON.parse(init.body as string) : undefined });
      return new Response(url === "/api/dns" ? "{}" : "[]", { status: 200 });
    }),
  );
  const named = { ...entry, dnsNames: ["nas.lan", "files.lan"] };
  renderWithProviders(<HostPanel entry={named} subnet={subnet} domain="lan" onClose={() => {}} />);
  await userEvent.click(screen.getByRole("button", { name: "Edit files.lan" }));
  const name = await screen.findByLabelText(/^Name/);
  expect(name).toHaveValue("files.lan");
  await userEvent.clear(name);
  await userEvent.type(name, "share");
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(calls.some((c) => c.method === "PUT")).toBe(true));
  expect(calls.find((c) => c.method === "PUT")).toEqual({
    url: "/api/dns", method: "PUT",
    body: { old: { domain: "files.lan", answer: "192.168.1.9" }, new: { domain: "share.lan", answer: "192.168.1.9", confirm: false } },
  });
});

test("a reserved address can be un-reserved, optionally with its DNS name", async () => {
  const calls: { url: string; method: string; body: unknown }[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init: RequestInit) => {
      calls.push({ url, method: init.method ?? "GET", body: init.body ? JSON.parse(init.body as string) : undefined });
      return new Response(init.method === "DELETE" ? "{}" : "[]", { status: 200 });
    }),
  );
  vi.spyOn(window, "confirm").mockReturnValue(true);
  const reserved: IPEntry = { ...entry, status: "reserved", mac: "aa:bb:cc:00:01:51", dnsNames: ["tv.lan"] };
  renderWithProviders(<HostPanel entry={reserved} subnet={subnet} domain="lan" onClose={() => {}} />);
  expect(screen.queryByRole("button", { name: "Add reservation" })).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Remove reservation" }));
  await waitFor(() => expect(calls.some((c) => c.method === "DELETE")).toBe(true));
  expect(calls.find((c) => c.method === "DELETE")).toEqual({
    url: "/api/reservations/1/aa%3Abb%3Acc%3A00%3A01%3A51", method: "DELETE",
    body: { expectedIpAddress: "192.168.1.9", deleteDns: true },
  });
  expect(window.confirm).toHaveBeenCalledTimes(2);
});

test("declining the first question removes nothing", async () => {
  const fetchMock = vi.fn(async () => new Response("[]", { status: 200 }));
  vi.stubGlobal("fetch", fetchMock);
  vi.spyOn(window, "confirm").mockReturnValue(false);
  const reserved: IPEntry = { ...entry, status: "reserved", mac: "aa:bb:cc:00:01:51" };
  renderWithProviders(<HostPanel entry={reserved} subnet={subnet} domain="lan" onClose={() => {}} />);
  await userEvent.click(screen.getByRole("button", { name: "Remove reservation" }));
  expect(fetchMock.mock.calls.some((c) => (c as unknown as [string, RequestInit])[1]?.method === "DELETE")).toBe(false);
});
