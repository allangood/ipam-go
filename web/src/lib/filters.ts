import type { Lease, Reservation, RewriteView, Subnet } from "../api/types";
import { cidrSortValue, ipToNumber, matchesSearch, timeSortValue, type SortValue } from "./table";

/** Subnet ids to offer in a subnet filter, smallest first. */
export function subnetIds(rows: { subnetId: number }[]): number[] {
  return [...new Set(rows.map((r) => r.subnetId))].sort((a, b) => a - b);
}

export type LeaseFilter = "all" | "dynamic" | "reserved";
export type LeaseKey = "ip" | "mac" | "hostname" | "subnet" | "expires";

export function filterLeases(leases: Lease[], search: string, subnetId: number | null, kind: LeaseFilter): Lease[] {
  return leases.filter(
    (l) =>
      (subnetId === null || l.subnetId === subnetId) &&
      (kind === "all" || l.reserved === (kind === "reserved")) &&
      matchesSearch(search, [l.ipAddress, l.hwAddress, l.hostname]),
  );
}

export const leaseSort: Record<LeaseKey, (l: Lease) => SortValue> = {
  ip: (l) => ipToNumber(l.ipAddress),
  mac: (l) => l.hwAddress,
  hostname: (l) => l.hostname,
  subnet: (l) => l.subnetId,
  expires: (l) => timeSortValue(l.expires),
};

export type ReservationFilter = "all" | "withDns" | "withoutDns" | "broken" | "readOnly";
export type ReservationKey = "subnet" | "identifier" | "ip" | "hostname" | "dns";

const reservationId = (r: Reservation) => (r.readOnly ? `${r.identifierType} ${r.identifier}` : r.hwAddress);

const reservationKinds: Record<ReservationFilter, (r: Reservation) => boolean> = {
  all: () => true,
  withDns: (r) => !!r.dnsName,
  withoutDns: (r) => !r.dnsName,
  broken: (r) => r.dnsLinkBroken,
  readOnly: (r) => r.readOnly,
};

export function filterReservations(list: Reservation[], search: string, subnetId: number | null, kind: ReservationFilter): Reservation[] {
  return list.filter(
    (r) =>
      (subnetId === null || r.subnetId === subnetId) &&
      reservationKinds[kind](r) &&
      matchesSearch(search, [reservationId(r), r.ipAddress, r.hostname, r.dnsName]),
  );
}

export const reservationSort: Record<ReservationKey, (r: Reservation) => SortValue> = {
  subnet: (r) => r.subnetId,
  identifier: reservationId,
  ip: (r) => ipToNumber(r.ipAddress),
  hostname: (r) => r.hostname,
  dns: (r) => r.dnsName,
};

export type RewriteFilter = "all" | "linked" | "unlinked" | "disabled";
export type RewriteKey = "domain" | "answer" | "link";

const rewriteKinds: Record<RewriteFilter, (rw: RewriteView) => boolean> = {
  all: () => true,
  linked: (rw) => !!rw.link,
  unlinked: (rw) => !rw.link,
  disabled: (rw) => rw.enabled === false,
};

export function filterRewrites(list: RewriteView[], search: string, kind: RewriteFilter): RewriteView[] {
  return list.filter((rw) => rewriteKinds[kind](rw) && matchesSearch(search, [rw.domain, rw.answer, rw.link?.hwAddress]));
}

export const rewriteSort: Record<RewriteKey, (rw: RewriteView) => SortValue> = {
  domain: (rw) => rw.domain,
  answer: (rw) => rw.answer, // the numeric collator sorts IPs by octet, before host names
  link: (rw) => rw.link?.hwAddress,
};

export type SubnetFilter = "all" | "scanned" | "notScanned" | "noKea";
export type SubnetKey = "cidr" | "name" | "kea" | "scan";

const subnetKinds: Record<SubnetFilter, (s: Subnet) => boolean> = {
  all: () => true,
  scanned: (s) => s.scanEnabled,
  notScanned: (s) => !s.scanEnabled,
  noKea: (s) => s.keaSubnetId === null,
};

export function filterSubnets(list: Subnet[], search: string, kind: SubnetFilter): Subnet[] {
  return list.filter((s) => subnetKinds[kind](s) && matchesSearch(search, [s.cidr, s.name, s.keaSubnetId]));
}

export const subnetSort: Record<SubnetKey, (s: Subnet) => SortValue> = {
  cidr: (s) => cidrSortValue(s.cidr),
  name: (s) => s.name,
  kea: (s) => s.keaSubnetId,
  scan: (s) => (s.scanEnabled ? 0 : 1),
};

/** Why a reservation can only be changed in Kea, or null. */
export const readOnlyReason = (r: Reservation) =>
  r.readOnly ? `Identified by ${r.identifierType}, not a MAC address. Change it in Kea directly.` : null;
