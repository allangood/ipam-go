import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { IPTable, type IPKey } from "./IPTable";
import { useSort } from "./TableTools";
import type { IPEntry } from "../api/types";

const entry = (ip: string, status: IPEntry["status"], extra: Partial<IPEntry> = {}): IPEntry => ({
  ip, status, alive: false, rttMs: null, mac: "", hostname: "", dnsNames: null,
  firstSeen: null, lastSeen: null, leaseExpires: null, label: "", note: "", ...extra,
});

function Harness({ entries, onSelect = () => {} }: { entries: IPEntry[]; onSelect?: (e: IPEntry) => void }) {
  const { sort, toggle } = useSort<IPKey>({ key: "ip", dir: "asc" });
  return <IPTable entries={entries} searching={false} sort={sort} onSort={toggle} onSelect={onSelect} />;
}


test("shows one row per address with its status, ping and names", async () => {
  const onSelect = vi.fn();
  const entries = [
    entry("192.168.1.1", "reserved", { mac: "aa:bb:cc:00:00:01", hostname: "router" }),
    entry("192.168.1.3", "fixed", { alive: true, rttMs: 1.5, dnsNames: ["nas.lan", "files.lan"] }),
    entry("192.168.1.4", "offline", { rttMs: 2 }),
  ];
  renderWithProviders(<Harness entries={entries} onSelect={onSelect} />);
  expect(screen.getByText("Reserved")).toBeInTheDocument();
  expect(screen.getByText("Fixed")).toBeInTheDocument();
  expect(screen.getByText("Offline")).toBeInTheDocument();
  expect(screen.getByText("1.5 ms")).toBeInTheDocument();
  expect(screen.queryByText("2.0 ms")).not.toBeInTheDocument(); // offline hosts show no ping
  expect(screen.getByText("nas.lan, files.lan")).toBeInTheDocument();
  await userEvent.click(screen.getByText("router"));
  expect(onSelect).toHaveBeenCalledWith(entries[0]);
});

test("empty list shows a message", () => {
  renderWithProviders(<Harness entries={[]} onSelect={() => {}} />);
  expect(screen.getByText("No addresses match.")).toBeInTheDocument();
});

test("clicking a header sorts by it, and again reverses", async () => {
  const entries = [
    entry("192.168.1.10", "dhcp", { hostname: "beta" }),
    entry("192.168.1.9", "reserved", { hostname: "alpha" }),
    entry("192.168.1.2", "free"),
  ];
  renderWithProviders(<Harness entries={entries} onSelect={() => {}} />);
  const firstCells = () => screen.getAllByRole("row").slice(1).map((r) => r.querySelector("td")!.textContent);
  expect(firstCells()).toEqual(["192.168.1.2", "192.168.1.9", "192.168.1.10"]); // IPs in numeric order
  await userEvent.click(screen.getByRole("button", { name: /Hostname/ }));
  expect(firstCells()).toEqual(["192.168.1.9", "192.168.1.10", "192.168.1.2"]);
  await userEvent.click(screen.getByRole("button", { name: /Hostname/ }));
  expect(firstCells()).toEqual(["192.168.1.10", "192.168.1.9", "192.168.1.2"]); // empty hostname stays last
  expect(screen.getByRole("columnheader", { name: /Hostname/ })).toHaveAttribute("aria-sort", "descending");
});

test("a free range opens in place and closes again", async () => {
  const onSelect = vi.fn();
  renderWithProviders(<Harness entries={[entry("10.0.0.1", "free"), entry("10.0.0.2", "free"), entry("10.0.0.3", "free")]} onSelect={onSelect} />);
  expect(screen.queryByText("10.0.0.2")).not.toBeInTheDocument();
  const range = screen.getByRole("button", { name: /10\.0\.0\.1 – 10\.0\.0\.3.*3 free/ });
  await userEvent.click(range);
  expect(range).toHaveAttribute("aria-expanded", "true");
  await userEvent.click(screen.getByText("10.0.0.2"));
  expect(onSelect).toHaveBeenCalledOnce();
  await userEvent.click(range);
  expect(screen.queryByText("10.0.0.2")).not.toBeInTheDocument();
});
