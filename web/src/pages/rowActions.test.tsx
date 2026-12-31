import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { DhcpPage } from "./DhcpPage";
import { DnsPage } from "./DnsPage";
import { SubnetsPage } from "./SubnetsPage";

const reservation = {
  subnetId: 1, hwAddress: "aa:bb:cc:00:00:01", identifierType: "hw-address", identifier: "aa:bb:cc:00:00:01",
  readOnly: false, dnsLinkBroken: false,
};
const data: Record<string, unknown> = {
  "/api/kea/subnets": [],
  "/api/subnets": [
    { id: 1, cidr: "10.0.1.0/24", name: "lan", keaSubnetId: 1, scanEnabled: true, createdAt: "2026-01-01T00:00:00Z" },
    { id: 2, cidr: "10.0.2.0/24", name: "lab", keaSubnetId: null, scanEnabled: true, createdAt: "2026-01-01T00:00:00Z" },
  ],
  "/api/leases": [
    { ipAddress: "10.0.1.5", hwAddress: "aa:bb:cc:00:00:05", hostname: "tv", subnetId: 1, expires: "2026-01-01T00:00:00Z", reserved: false, suggestedDnsName: "tv.lan" },
  ],
  "/api/reservations": {
    reservations: [
      { ...reservation, ipAddress: "10.0.1.10", hostname: "plain", dnsName: "" },
      { ...reservation, ipAddress: "10.0.1.11", hostname: "linked", dnsName: "linked.lan" },
      { ...reservation, ipAddress: "10.0.1.12", hostname: "broken", dnsName: "broken.lan", dnsLinkBroken: true },
    ],
  },
  "/api/dns": { rewrites: [{ domain: "nas.lan", answer: "10.0.1.10" }], brokenLinks: [] },
};

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => new Response(JSON.stringify(data[url]), { status: 200 })));
});
afterEach(() => vi.unstubAllGlobals());

// Every row action must be an icon with an accessible name, not a text button.
async function iconActions(cell: string): Promise<(string | null)[]> {
  const row = (await screen.findByText(cell)).closest("tr") as HTMLElement;
  expect(screen.getByRole("columnheader", { name: "Actions" })).toBeInTheDocument();
  return within(row).getAllByRole("button").map((b) => {
    expect(b).toHaveTextContent("");
    expect(b.querySelector("svg")).not.toBeNull();
    return b.getAttribute("aria-label");
  });
}

test("a lease row offers reserving as an icon", async () => {
  renderWithProviders(<DhcpPage domain="lan" />);
  expect(await iconActions("10.0.1.5")).toEqual(["Convert to reserved"]);
});

test("reservation rows offer the DNS action that fits their link", async () => {
  renderWithProviders(<DhcpPage domain="lan" />);
  await userEvent.click(screen.getByRole("tab", { name: "Reservations" }));
  expect(await iconActions("10.0.1.10")).toEqual(["Add DNS name", "Edit", "Delete"]);
  expect(await iconActions("10.0.1.11")).toEqual(["Edit DNS name", "Edit", "Delete"]);
  expect(await iconActions("10.0.1.12")).toEqual(["Recreate DNS name", "Edit", "Delete"]);
});

test("only subnets linked to Kea offer DHCP settings", async () => {
  renderWithProviders(<SubnetsPage />);
  expect(await iconActions("10.0.1.0/24")).toEqual(["DHCP settings", "Edit", "Delete"]);
  expect(await iconActions("10.0.2.0/24")).toEqual(["Edit", "Delete"]);
});

test("a DNS row offers its actions as icons", async () => {
  renderWithProviders(<DnsPage domain="lan" />);
  expect(await iconActions("nas.lan")).toEqual(["Sync client", "Edit", "Delete"]);
});
