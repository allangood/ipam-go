import type { IPEntry } from "../api/types";
import { groupFree, splitFree, type MapRow } from "./freeRuns";

const entry = (n: number, extra: Partial<IPEntry> = {}): IPEntry => ({
  ip: `10.0.0.${n}`, status: "free", alive: false, rttMs: null, mac: "", hostname: "", dnsNames: null,
  firstSeen: null, lastSeen: null, leaseExpires: null, label: "", note: "", ...extra,
});
const opts = { byIp: true, searching: false, open: new Set<string>() };
const show = (rows: MapRow[]) => rows.map((r) => (r.kind === "run" ? `${r.first}-${r.last} (${r.count})${r.open ? " open" : ""}` : r.entry.ip));

test("plain free addresses are split off; status filters leave them alone, search does not", () => {
  const list = [entry(1), entry(2, { note: "spare" }), entry(3, { status: "reserved" }), entry(4, { status: "dhcp" })];
  const ips = (s: ReturnType<typeof splitFree>) => [s.known.map((e) => e.ip), s.free.map((e) => e.ip)];
  expect(ips(splitFree(list, [], ""))).toEqual([["10.0.0.2", "10.0.0.3", "10.0.0.4"], ["10.0.0.1"]]);
  expect(ips(splitFree(list, ["dhcp"], ""))).toEqual([["10.0.0.4"], ["10.0.0.1"]]);
  expect(ips(splitFree(list, [], "10.0.0.1"))).toEqual([[], ["10.0.0.1"]]);
});

test("three or more free addresses in a row become one row", () => {
  const list = [entry(1), entry(2), entry(3), entry(4, { status: "reserved" }), entry(5), entry(6)];
  expect(show(groupFree(list, opts))).toEqual(["10.0.0.1-10.0.0.3 (3)", "10.0.0.4", "10.0.0.5", "10.0.0.6"]);
});

test("free addresses that carry information always show", () => {
  const list = [entry(1), entry(2), entry(3, { dnsNames: ["router.lan"] }), entry(4, { label: "x" }), entry(5, { note: "x" }), entry(6, { lastSeen: "2026-01-01T00:00:00Z" })];
  expect(show(groupFree(list, opts))).toEqual(list.map((e) => e.ip));
});

test("a gap in the addresses ends a run, and descending order works", () => {
  expect(show(groupFree([entry(1), entry(2), entry(3), entry(7), entry(8)], opts))).toEqual(["10.0.0.1-10.0.0.3 (3)", "10.0.0.7", "10.0.0.8"]);
  expect(show(groupFree([entry(9), entry(3), entry(2), entry(1)], opts))).toEqual(["10.0.0.9", "10.0.0.1-10.0.0.3 (3)"]);
});

test("an open run is followed by its addresses", () => {
  expect(show(groupFree([entry(1), entry(2), entry(3)], { ...opts, open: new Set(["10.0.0.1"]) })))
    .toEqual(["10.0.0.1-10.0.0.3 (3) open", "10.0.0.1", "10.0.0.2", "10.0.0.3"]);
});

test("searching lists every match, and other sort orders put runs last", () => {
  const list = [entry(1), entry(2), entry(3)];
  expect(show(groupFree(list, { ...opts, searching: true }))).toEqual(list.map((e) => e.ip));
  expect(show(groupFree([entry(2), entry(3), entry(1), entry(9, { status: "dhcp" })], { ...opts, byIp: false }))).toEqual(["10.0.0.9", "10.0.0.1-10.0.0.3 (3)"]);
});
