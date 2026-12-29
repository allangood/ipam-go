import { Code, Table, Text } from "@mantine/core";
import type { IPEntry } from "../api/types";
import { formatTime } from "../lib/format";
import { StatusBadge } from "./StatusBadge";

export function IPTable({ entries, onSelect }: { entries: IPEntry[]; onSelect: (e: IPEntry) => void }) {
  if (entries.length === 0) return <Text c="dimmed">No addresses match.</Text>;
  return (
    <Table.ScrollContainer minWidth={900} type="native">
      <Table striped highlightOnHover>
        <Table.Thead>
          <Table.Tr>
            <Table.Th>IP</Table.Th>
            <Table.Th>Status</Table.Th>
            <Table.Th>Ping</Table.Th>
            <Table.Th>MAC</Table.Th>
            <Table.Th>Hostname</Table.Th>
            <Table.Th>DNS names</Table.Th>
            <Table.Th>Last seen</Table.Th>
            <Table.Th>Label</Table.Th>
          </Table.Tr>
        </Table.Thead>
        <Table.Tbody>
          {entries.map((e) => (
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
