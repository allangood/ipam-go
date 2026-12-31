import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { renderWithProviders, setScreen } from "../test/render";
import { DhcpPage } from "./DhcpPage";
import { DnsPage } from "./DnsPage";
import { SubnetsPage } from "./SubnetsPage";

const lan = { id: 4, cidr: "10.0.1.0/24", name: "lan", keaSubnetId: 1, scanEnabled: true, createdAt: "" };
const entry = (ip: string, status: string) => ({
  ip, status, alive: false, rttMs: null, mac: "aa:bb:cc:00:00:05", hostname: "tv", dnsNames: null,
  firstSeen: null, lastSeen: null, leaseExpires: null, label: "", note: "from the map",
});
const map = { subnet: lan, entries: [entry("10.0.1.5", "dhcp"), entry("10.0.1.10", "reserved")], lastScan: null, truncated: false };

function stub(over: Record<string, () => { status?: number; body: unknown }> = {}) {
  const calls: { url: string; method: string }[] = [];
  const data: Record<string, unknown> = {
    "/api/subnets": [lan], "/api/kea/subnets": [], "/api/subnets/4/ipmap": map,
    "/api/leases": [{ ipAddress: "10.0.1.5", hwAddress: "aa:bb:cc:00:00:05", hostname: "tv", subnetId: 1, expires: "2026-01-01T00:00:00Z", reserved: false, suggestedDnsName: "" }],
    "/api/reservations": { reservations: [{ subnetId: 1, hwAddress: "aa:bb:cc:00:00:05", identifierType: "hw-address", identifier: "aa:bb:cc:00:00:05", readOnly: false, ipAddress: "10.0.1.10", hostname: "nas", dnsName: "", dnsLinkBroken: false }] },
    "/api/dns": { rewrites: [{ domain: "nas.lan", answer: "10.0.1.10" }], brokenLinks: [] },
  };
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    calls.push({ url, method: init.method ?? "GET" });
    const r = over[url]?.() ?? { body: data[url] ?? {} };
    return new Response(JSON.stringify(r.body), { status: r.status ?? 200 });
  }));
  return calls;
}
const dhcp = () => renderWithProviders(<MemoryRouter><DhcpPage domain="lan" /></MemoryRouter>);
afterEach(() => vi.unstubAllGlobals());

test.each(["wide", "phone"] as const)("%s: a lease opens the address card", async (size) => {
  setScreen(size);
  stub();
  dhcp();
  await userEvent.click(await screen.findByText("10.0.1.5"));
  const card = await screen.findByRole("dialog", { name: "10.0.1.5" });
  expect(await within(card).findByLabelText("Note")).toHaveValue("from the map");
  expect(within(card).getByRole("button", { name: "Convert to reserved" })).toBeInTheDocument();
  await userEvent.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  const target = size === "wide" ? screen.getByText("10.0.1.5").closest("tr") : screen.getByRole("button", { name: "Open 10.0.1.5" });
  await waitFor(() => expect(target).toHaveFocus());
});

test("a reservation opens the address card", async () => {
  stub();
  dhcp();
  await userEvent.click(screen.getByRole("tab", { name: "Reservations" }));
  await userEvent.click(await screen.findByText("10.0.1.10"));
  const card = await screen.findByRole("dialog", { name: "10.0.1.10" });
  expect(await within(card).findByRole("button", { name: "Delete reservation" })).toBeInTheDocument();
});

test("Escape closes a form of the card, not the card", async () => {
  stub();
  dhcp();
  await userEvent.click(await screen.findByText("10.0.1.5"));
  const card = await screen.findByRole("dialog", { name: "10.0.1.5" });
  await userEvent.click(await within(card).findByRole("button", { name: "Add DNS name" }));
  await screen.findByRole("dialog", { name: "Add DNS name" });
  await userEvent.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("dialog", { name: "Add DNS name" })).not.toBeInTheDocument());
  expect(screen.getByRole("dialog", { name: "10.0.1.5" })).toBeInTheDocument();
});

test("without the subnet in this app the card says where to add it", async () => {
  stub({ "/api/subnets": () => ({ body: [{ ...lan, keaSubnetId: null }] }) });
  dhcp();
  await userEvent.click(await screen.findByText("10.0.1.5"));
  const card = await screen.findByRole("dialog", { name: "10.0.1.5" });
  expect(await within(card).findByText(/Kea subnet 1 is not in this app yet/)).toBeInTheDocument();
  expect(within(card).getByRole("link", { name: "Open Subnets" })).toHaveAttribute("href", "/subnets");
});

test("a card that can't be loaded can be retried", async () => {
  let fail = true;
  stub({ "/api/subnets/4/ipmap": () => (fail ? { status: 500, body: { error: "database is locked" } } : { body: map }) });
  dhcp();
  await userEvent.click(await screen.findByText("10.0.1.5"));
  const card = await screen.findByRole("dialog", { name: "10.0.1.5" });
  expect(await within(card).findByText("database is locked")).toBeInTheDocument();
  fail = false;
  await userEvent.click(within(card).getByRole("button", { name: "Retry" }));
  expect(await within(card).findByLabelText("Note")).toBeInTheDocument();
});

test("an address that is no longer known says so", async () => {
  stub({ "/api/subnets/4/ipmap": () => ({ body: { ...map, entries: [] } }) });
  dhcp();
  await userEvent.click(await screen.findByText("10.0.1.5"));
  expect(await screen.findByText(/not in use any more/)).toBeInTheDocument();
});

test("a DNS name opens its form", async () => {
  stub();
  renderWithProviders(<DnsPage domain="lan" />);
  await userEvent.click(await screen.findByText("nas.lan"));
  const form = await screen.findByRole("dialog", { name: "Edit DNS name" });
  expect(within(form).getByLabelText(/^Name/)).toHaveValue("nas.lan");
});

test("a subnet opens its form, but its scan switch doesn't", async () => {
  const calls = stub({ "/api/subnets": () => ({ body: [{ ...lan, keaSubnetId: null }] }) });
  renderWithProviders(<SubnetsPage />);
  await userEvent.click(await screen.findByRole("switch", { name: "Scan 10.0.1.0/24" }));
  await waitFor(() => expect(calls.some((c) => c.method === "PUT")).toBe(true));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  await userEvent.click(screen.getByText("10.0.1.0/24"));
  expect(await screen.findByRole("dialog", { name: "Edit subnet" })).toBeInTheDocument();
});
