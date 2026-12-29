import type { Lease, Reservation, RewriteView, Subnet } from "../api/types";
import {
  filterLeases, filterReservations, filterRewrites, filterSubnets, rewriteSort, subnetIds, subnetSort,
} from "./filters";
import { sortRows } from "./table";

const lease = (ip: string, extra: Partial<Lease> = {}): Lease => ({
  ipAddress: ip, hwAddress: "", hostname: "", subnetId: 1, expires: "", reserved: false, suggestedDnsName: "", ...extra,
});

test("filterLeases by search, subnet and reserved", () => {
  const leases = [
    lease("10.0.0.5", { hostname: "TV", hwAddress: "aa:bb:cc:00:00:01" }),
    lease("10.0.1.5", { subnetId: 2, reserved: true }),
  ];
  expect(filterLeases(leases, "tv", null, "all")).toHaveLength(1);
  expect(filterLeases(leases, "AA:BB", null, "all")).toHaveLength(1);
  expect(filterLeases(leases, "", 2, "all")[0].ipAddress).toBe("10.0.1.5");
  expect(filterLeases(leases, "", null, "reserved")[0].ipAddress).toBe("10.0.1.5");
  expect(filterLeases(leases, "", null, "dynamic")[0].ipAddress).toBe("10.0.0.5");
  expect(subnetIds([{ subnetId: 3 }, { subnetId: 1 }, { subnetId: 3 }])).toEqual([1, 3]);
});

const res = (ip: string, extra: Partial<Reservation> = {}): Reservation => ({
  subnetId: 1, hwAddress: "aa:bb:cc:00:00:01", ipAddress: ip, hostname: "", identifierType: "hw-address",
  identifier: "aabbcc000001", readOnly: false, dnsName: "", dnsLinkBroken: false, ...extra,
});

test("filterReservations by DNS state and identifier", () => {
  const list = [
    res("10.0.0.2", { dnsName: "nas.lan" }),
    res("10.0.0.3", { dnsName: "tv.lan", dnsLinkBroken: true }),
    res("10.0.0.4", { readOnly: true, identifierType: "client-id", identifier: "01ff" }),
  ];
  const ips = (r: Reservation[]) => r.map((x) => x.ipAddress);
  expect(ips(filterReservations(list, "", null, "withDns"))).toEqual(["10.0.0.2", "10.0.0.3"]);
  expect(ips(filterReservations(list, "", null, "withoutDns"))).toEqual(["10.0.0.4"]);
  expect(ips(filterReservations(list, "", null, "broken"))).toEqual(["10.0.0.3"]);
  expect(ips(filterReservations(list, "", null, "readOnly"))).toEqual(["10.0.0.4"]);
  expect(ips(filterReservations(list, "client-id 01", null, "all"))).toEqual(["10.0.0.4"]);
  expect(ips(filterReservations(list, "", 2, "all"))).toEqual([]);
});

test("filterRewrites and answer sort put IPs in order before host names", () => {
  const link = { id: 1, keaSubnetId: 1, hwAddress: "aa:bb:cc:00:00:09", ip: "", dnsName: "", createdAt: "" };
  const list: RewriteView[] = [
    { domain: "proxy.lan", answer: "nas.lan" },
    { domain: "a.lan", answer: "10.0.0.10", link },
    { domain: "b.lan", answer: "10.0.0.9", enabled: false },
  ];
  expect(filterRewrites(list, "00:09", "all").map((r) => r.domain)).toEqual(["a.lan"]);
  expect(filterRewrites(list, "", "unlinked").map((r) => r.domain)).toEqual(["proxy.lan", "b.lan"]);
  expect(filterRewrites(list, "", "disabled").map((r) => r.domain)).toEqual(["b.lan"]);
  expect(sortRows(list, { key: "answer", dir: "asc" }, rewriteSort).map((r) => r.answer)).toEqual(["10.0.0.9", "10.0.0.10", "nas.lan"]);
});

test("filterSubnets and CIDR sort", () => {
  const sub = (id: number, cidr: string, extra: Partial<Subnet> = {}): Subnet => ({
    id, cidr, name: "", keaSubnetId: null, scanEnabled: true, createdAt: "", ...extra,
  });
  const list = [sub(1, "192.168.10.0/24", { name: "IoT", keaSubnetId: 2 }), sub(2, "192.168.2.0/24", { scanEnabled: false })];
  expect(filterSubnets(list, "iot", "all")).toHaveLength(1);
  expect(filterSubnets(list, "", "notScanned")[0].id).toBe(2);
  expect(filterSubnets(list, "", "noKea")[0].id).toBe(2);
  expect(sortRows(list, { key: "cidr", dir: "asc" }, subnetSort).map((s) => s.id)).toEqual([2, 1]);
});
