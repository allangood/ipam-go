import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import type { IPEntry } from "../api/types";
import { renderWithProviders, setScreen } from "../test/render";
import { IPMapPage } from "./IPMapPage";

const entry = (n: number, extra: Partial<IPEntry> = {}): IPEntry => ({
  ip: `10.0.0.${n}`, status: "free", alive: false, rttMs: null, mac: "", hostname: "", dnsNames: null,
  firstSeen: null, lastSeen: null, leaseExpires: null, label: "", note: "", ...extra,
});
const subnet = { id: 1, cidr: "10.0.0.0/24", name: "lan", keaSubnetId: 1, scanEnabled: true, createdAt: "" };

function open(entries: IPEntry[]) {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => new Response(JSON.stringify(
    url === "/api/subnets" ? [subnet]
    : url === "/api/subnets/1/ipmap" ? { subnet, entries, lastScan: null, truncated: false }
    : url === "/api/reservations" ? { reservations: [] } : [],
  ), { status: 200 })));
  renderWithProviders(<MemoryRouter><IPMapPage domain="lan" /></MemoryRouter>);
}
afterEach(() => vi.unstubAllGlobals());

test.each(["wide", "phone"] as const)("%s: free addresses are hidden until one press shows them", async (size) => {
  setScreen(size);
  open([entry(1), entry(2, { label: "spare" }), entry(3, { status: "reserved" })]);
  expect(await screen.findByText("10.0.0.3")).toBeInTheDocument();
  expect(screen.getByText("10.0.0.2")).toBeInTheDocument(); // free, but it has a label
  expect(screen.queryByText("10.0.0.1")).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Show free (1)" }));
  expect(screen.getByText("10.0.0.1")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Hide free" }));
  expect(screen.queryByText("10.0.0.1")).not.toBeInTheDocument();
});

test("searching for a hidden free address offers to show it", async () => {
  open([entry(1), entry(3, { status: "reserved" })]);
  await screen.findByText("10.0.0.3");
  await userEvent.type(screen.getByRole("textbox", { name: "Search" }), "10.0.0.1");
  expect(screen.getByText("Only free addresses match, and they are hidden.")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Show free (1)" }));
  expect(screen.getByText("10.0.0.1")).toBeInTheDocument();
});

test("with a status filter on, the empty list doesn't claim that only free addresses match", async () => {
  open([entry(19), entry(9, { status: "dhcp" })]);
  await screen.findByText("10.0.0.9");
  await userEvent.click(screen.getByRole("checkbox", { name: /^Offline/ }));
  await userEvent.type(screen.getByRole("textbox", { name: "Search" }), "9");
  expect(screen.getByText("No addresses in use match these filters.")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Show free (1)" })).toBeInTheDocument();
});

test("closing the host panel returns focus to its row", async () => {
  open([entry(3, { status: "reserved" })]);
  const row = (await screen.findByText("10.0.0.3")).closest<HTMLElement>("[tabindex]")!;
  row.focus();
  await userEvent.keyboard("{Enter}");
  await userEvent.click(await screen.findByLabelText("Label"));
  await userEvent.keyboard("{Escape}");
  await waitFor(() => expect(row).toHaveFocus());
});
