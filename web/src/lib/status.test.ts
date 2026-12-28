import { countByStatus, filterEntries, statusLabel } from "./status";
import type { IPEntry } from "../api/types";

const entry = (ip: string, status: IPEntry["status"], extra: Partial<IPEntry> = {}): IPEntry => ({
  ip, status, alive: false, rttMs: null, mac: "", hostname: "", dnsNames: null,
  firstSeen: null, lastSeen: null, leaseExpires: null, label: "", note: "", ...extra,
});

const entries = [
  entry("192.168.1.1", "reserved", { hostname: "router" }),
  entry("192.168.1.2", "dhcp", { mac: "aa:bb:cc:00:00:02" }),
  entry("192.168.1.3", "fixed", { dnsNames: ["nas.lan"] }),
  entry("192.168.1.4", "free", { note: "Spare for printer" }),
];

test("no filter returns everything", () => {
  expect(filterEntries(entries, [], "")).toHaveLength(4);
});

test("filters by status", () => {
  expect(filterEntries(entries, ["dhcp", "fixed"], "").map((e) => e.ip)).toEqual(["192.168.1.2", "192.168.1.3"]);
});

test("search looks at ip, mac, hostname, dns names, label and note, case-insensitive", () => {
  expect(filterEntries(entries, [], "ROUTER").map((e) => e.ip)).toEqual(["192.168.1.1"]);
  expect(filterEntries(entries, [], "00:02").map((e) => e.ip)).toEqual(["192.168.1.2"]);
  expect(filterEntries(entries, [], "nas.lan").map((e) => e.ip)).toEqual(["192.168.1.3"]);
  expect(filterEntries(entries, [], "printer").map((e) => e.ip)).toEqual(["192.168.1.4"]);
  expect(filterEntries(entries, ["dhcp"], "router")).toHaveLength(0);
});

test("counts and labels", () => {
  expect(countByStatus(entries)).toEqual({ reserved: 1, dhcp: 1, fixed: 1, offline: 0, free: 1 });
  expect(statusLabel.dhcp).toBe("DHCP");
});
