import { useState, type ReactNode } from "react";
import { Badge, Group, Text, UnstyledButton } from "@mantine/core";
import type { IPEntry } from "../api/types";
import { formatTime } from "../lib/format";
import { groupFree, type MapRow } from "../lib/freeRuns";
import { STATUSES } from "../lib/status";
import { ipToNumber, sortRows, timeSortValue, type Sort } from "../lib/table";
import { DataList, type Column } from "./DataList";
import { CollapseIcon, ExpandIcon } from "./icons";
import { EmptyState } from "./PageParts";
import { StatusBadge } from "./StatusBadge";

export type IPKey = "ip" | "status" | "ping" | "mac" | "hostname" | "dns" | "lastSeen" | "label";

const sortBy: Record<IPKey, (e: IPEntry) => string | number | null> = {
  ip: (e) => ipToNumber(e.ip),
  status: (e) => STATUSES.indexOf(e.status),
  ping: (e) => (e.alive ? e.rttMs : null),
  mac: (e) => e.mac,
  hostname: (e) => e.hostname,
  dns: (e) => (e.dnsNames ?? []).join(", "),
  lastSeen: (e) => timeSortValue(e.lastSeen),
  label: (e) => e.label,
};

const col = (key: IPKey, label: string, priority: Column<MapRow>["priority"], show: (e: IPEntry) => ReactNode): Column<MapRow> =>
  ({ key, label, priority, render: (r) => (r.kind === "entry" ? show(r.entry) : null) });

export const ipColumns: Column<MapRow>[] = [
  col("ip", "IP", "title", (e) => <span className="mono">{e.ip}</span>),
  col("status", "Status", "always", (e) => <StatusBadge status={e.status} />),
  col("hostname", "Hostname", "always", (e) => e.hostname),
  col("dns", "DNS names", "always", (e) => (e.dnsNames ?? []).join(", ")),
  col("mac", "MAC", "always", (e) => e.mac && <span className="mono">{e.mac}</span>),
  col("ping", "Ping", "wide", (e) => e.alive && e.rttMs !== null && `${e.rttMs.toFixed(1)} ms`),
  col("lastSeen", "Last seen", "wide", (e) => e.lastSeen && formatTime(e.lastSeen)),
  col("label", "Label", "wide", (e) => e.label),
];

interface Props { entries: IPEntry[]; searching: boolean; sort: Sort<IPKey> | null; onSort: (k: IPKey) => void; onSelect: (e: IPEntry) => void }

export function IPTable({ entries, searching, sort, onSort, onSelect }: Props) {
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  if (entries.length === 0) return <EmptyState message="No addresses match." />; // the page offers more
  const toggle = (key: string) => setOpen((s) => {
    const next = new Set(s);
    if (!next.delete(key)) next.add(key);
    return next;
  });
  return (
    <DataList<MapRow, IPKey>
      label="Addresses" columns={ipColumns} sort={sort} onSort={onSort}
      rows={groupFree(sortRows(entries, sort, sortBy), { byIp: sort?.key === "ip", searching, open })}
      rowKey={(r) => (r.kind === "run" ? `run-${r.key}` : r.entry.ip)}
      rowName={(r) => (r.kind === "run" ? r.first : r.entry.ip)}
      onOpen={(r) => r.kind === "entry" && onSelect(r.entry)}
      group={(r) => r.kind === "run" && (
        <UnstyledButton w="100%" mih={44} px="md" py="xs" aria-expanded={r.open} onClick={() => toggle(r.key)}>
          <Group justify="space-between" wrap="nowrap">
            <Group gap="sm"><Text span size="sm" className="mono" c="dimmed">{r.first} – {r.last}</Text><Badge color="gray">{r.count} free</Badge></Group>
            {r.open ? <CollapseIcon size={20} /> : <ExpandIcon size={20} />}
          </Group>
        </UnstyledButton>
      )}
    />
  );
}
