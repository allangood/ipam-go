import { screen } from "@testing-library/react";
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
afterEach(() => vi.unstubAllGlobals());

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
