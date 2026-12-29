import { Code, Table, Text } from "@mantine/core";
import type { IPEntry } from "../api/types";
import { formatTime } from "../lib/format";
import { STATUSES } from "../lib/status";
import { ipToNumber, sortRows, timeSortValue } from "../lib/table";
import { StatusBadge } from "./StatusBadge";
import { SortTh, useSort } from "./TableTools";

type Key = "ip" | "status" | "ping" | "mac" | "hostname" | "dns" | "lastSeen" | "label";

const sortBy: Record<Key, (e: IPEntry) => string | number | null> = {
  ip: (e) => ipToNumber(e.ip),
  status: (e) => STATUSES.indexOf(e.status),
  ping: (e) => (e.alive ? e.rttMs : null),
  mac: (e) => e.mac,
  hostname: (e) => e.hostname,
  dns: (e) => (e.dnsNames ?? []).join(", "),
  lastSeen: (e) => timeSortValue(e.lastSeen),
  label: (e) => e.label,
};

export function IPTable({ entries, onSelect }: { entries: IPEntry[]; onSelect: (e: IPEntry) => void }) {
  const { sort, toggle } = useSort<Key>({ key: "ip", dir: "asc" });
  if (entries.length === 0) return <Text c="dimmed">No addresses match.</Text>;
  return (
    <Table.ScrollContainer minWidth={900} type="native">
      <Table striped highlightOnHover>
        <Table.Thead>
          <Table.Tr>
            <SortTh k="ip" sort={sort} onSort={toggle}>IP</SortTh>
            <SortTh k="status" sort={sort} onSort={toggle}>Status</SortTh>
            <SortTh k="ping" sort={sort} onSort={toggle}>Ping</SortTh>
            <SortTh k="mac" sort={sort} onSort={toggle}>MAC</SortTh>
            <SortTh k="hostname" sort={sort} onSort={toggle}>Hostname</SortTh>
            <SortTh k="dns" sort={sort} onSort={toggle}>DNS names</SortTh>
            <SortTh k="lastSeen" sort={sort} onSort={toggle}>Last seen</SortTh>
            <SortTh k="label" sort={sort} onSort={toggle}>Label</SortTh>
          </Table.Tr>
        </Table.Thead>
        <Table.Tbody>
          {sortRows(entries, sort, sortBy).map((e) => (
            <Table.Tr key={e.ip} onClick={() => onSelect(e)} style={{ cursor: "pointer" }}>
              <Table.Td><Code>{e.ip}</Code></Table.Td>
              <Table.Td><StatusBadge status={e.status} /></Table.Td>
              <Table.Td>{e.alive && e.rttMs !== null ? `${e.rttMs.toFixed(1)} ms` : "—"}</Table.Td>
              <Table.Td>{e.mac || "—"}</Table.Td>
              <Table.Td>{e.hostname || "—"}</Table.Td>
              <Table.Td>{(e.dnsNames ?? []).join(", ") || "—"}</Table.Td>
              <Table.Td>{formatTime(e.lastSeen)}</Table.Td>
              <Table.Td>{e.label}</Table.Td>
            </Table.Tr>
          ))}
        </Table.Tbody>
      </Table>
    </Table.ScrollContainer>
  );
}
