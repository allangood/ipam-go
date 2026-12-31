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

const reserved: IPEntry = { ...entry, status: "reserved", mac: "aa:bb:cc:00:01:51", dnsNames: ["tv.lan", "other.lan"] };

function stubReserved() {
  const calls: { url: string; method: string; body: unknown }[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    calls.push({ url, method: init.method ?? "GET", body: init.body ? JSON.parse(init.body as string) : undefined });
    const list = { reservations: [{ subnetId: 1, hwAddress: "aa:bb:cc:00:01:51", ipAddress: "192.168.1.9", dnsName: "tv.lan", dnsLinkBroken: false }] };
    return new Response(JSON.stringify(init.method === "DELETE" ? {} : url === "/api/reservations" ? list : []), { status: 200 });
  }));
  return calls;
}

test("deleting a reservation offers only its linked DNS name", async () => {
  const calls = stubReserved();
  renderWithProviders(<HostPanel entry={reserved} subnet={subnet} domain="lan" onClose={() => {}} />);
  const button = await screen.findByRole("button", { name: "Delete reservation" });
  await waitFor(() => expect(button).toBeEnabled());
  await userEvent.click(button);
  await userEvent.click(await screen.findByLabelText("Also delete the DNS name tv.lan"));
  await userEvent.click(screen.getAllByRole("button", { name: "Delete reservation" }).at(-1)!);
  await waitFor(() => expect(calls.find((c) => c.method === "DELETE")).toEqual({
    url: "/api/reservations/1/aa%3Abb%3Acc%3A00%3A01%3A51", method: "DELETE",
    body: { expectedIpAddress: "192.168.1.9", deleteDns: true },
  }));
});

test("Escape closes the question, not the panel below it", async () => {
  const calls = stubReserved();
  const onClose = vi.fn();
  renderWithProviders(<HostPanel entry={reserved} subnet={subnet} domain="lan" onClose={onClose} />);
  const button = await screen.findByRole("button", { name: "Delete reservation" });
  await waitFor(() => expect(button).toBeEnabled());
  await userEvent.click(button);
  await screen.findByLabelText("Also delete the DNS name tv.lan");
  await userEvent.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByLabelText("Also delete the DNS name tv.lan")).not.toBeInTheDocument());
  expect(onClose).not.toHaveBeenCalled();
  expect(calls.some((c) => c.method === "DELETE")).toBe(false);
});

test("a reservation can't be deleted while its DNS name is unknown", async () => {
  let fail = true;
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (url !== "/api/reservations") return new Response("[]", { status: 200 });
    return fail
      ? new Response(JSON.stringify({ error: "Kea timed out" }), { status: 503 })
      : new Response(JSON.stringify({ reservations: [{ subnetId: 1, hwAddress: "aa:bb:cc:00:01:51", ipAddress: "192.168.1.9", dnsName: "tv.lan", dnsLinkBroken: false }] }), { status: 200 });
  }));
  renderWithProviders(<HostPanel entry={reserved} subnet={subnet} domain="lan" onClose={() => {}} />);
  expect(await screen.findByText(/Reservations can't be loaded.*Kea timed out/)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Delete reservation" })).toBeDisabled();
  fail = false;
  await userEvent.click(screen.getByRole("button", { name: "Retry" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "Delete reservation" })).toBeEnabled());
});

test("a reservation without a MAC address can't be deleted here, even when a lease gives one", async () => {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => new Response(JSON.stringify(url === "/api/reservations"
    ? { reservations: [{ subnetId: 1, hwAddress: "", identifierType: "client-id", identifier: "01AA", readOnly: true, ipAddress: "192.168.1.9", dnsName: "", dnsLinkBroken: false }] }
    : []), { status: 200 })));
  renderWithProviders(<HostPanel entry={reserved} subnet={subnet} domain="lan" onClose={() => {}} />);
  expect(await screen.findByText(/Identified by client-id, not a MAC address/)).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Delete reservation" })).not.toBeInTheDocument();
});
