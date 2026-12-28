import type { IPEntry, Status } from "../api/types";

export const STATUSES: Status[] = ["reserved", "dhcp", "fixed", "offline", "free"];

export const statusLabel: Record<Status, string> = {
  reserved: "Reserved", dhcp: "DHCP", fixed: "Fixed", offline: "Offline", free: "Free",
};

export const statusColor: Record<Status, string> = {
  reserved: "violet", dhcp: "blue", fixed: "orange", offline: "red", free: "gray",
};

export function filterEntries(entries: IPEntry[], statuses: Status[], search: string): IPEntry[] {
  const q = search.trim().toLowerCase();
  return entries.filter(
    (e) =>
      (statuses.length === 0 || statuses.includes(e.status)) &&
      (!q || [e.ip, e.mac, e.hostname, e.label, e.note, ...(e.dnsNames ?? [])].some((v) => v.toLowerCase().includes(q))),
  );
}

export function countByStatus(entries: IPEntry[]): Record<Status, number> {
  const counts: Record<Status, number> = { reserved: 0, dhcp: 0, fixed: 0, offline: 0, free: 0 };
  for (const e of entries) counts[e.status]++;
  return counts;
}
