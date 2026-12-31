import { useState } from "react";
import { Alert, Badge, Button, Code, Group, Loader, Modal, Select, Table, Tabs, Text, Tooltip } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import { useKeaSubnets, useLeases, useReservations } from "../api/hooks";
import type { Lease, MutationResult, Reservation } from "../api/types";
import { AddLinkIcon, BookmarkAddIcon, DeleteIcon, DnsIcon, EditIcon, RestoreIcon } from "../components/icons";
import { ReservationForm } from "../components/ReservationForm";
import { RewriteForm } from "../components/RewriteForm";
import { ActionsTh, RowAction, RowActions } from "../components/RowAction";
import { FilterCount, SearchInput, SortTh, useSort } from "../components/TableTools";
import { suggestDnsName } from "../lib/dns";
import {
  filterLeases, filterReservations, leaseSort, reservationSort, subnetIds,
  type LeaseFilter, type LeaseKey, type ReservationFilter, type ReservationKey,
} from "../lib/filters";
import { formatTime } from "../lib/format";
import { notifyError, notifyOk, notifyWarn } from "../lib/notify";
import { sortRows } from "../lib/table";

function SubnetSelect({ ids, value, onChange }: { ids: number[]; value: number | null; onChange: (v: number | null) => void }) {
  return (
    <Select
      w={{ base: "100%", xs: 160 }}
      aria-label="Subnet"
      placeholder="All subnets"
      data={ids.map((id) => ({ value: String(id), label: `Subnet ${id}` }))}
      value={value === null ? null : String(value)}
      onChange={(v) => onChange(v === null ? null : Number(v))}
      clearable
    />
  );
}

export function DhcpPage({ domain }: { domain: string }) {
  return (
    <Tabs defaultValue="leases" keepMounted={false}>
      <Tabs.List>
        <Tabs.Tab value="leases">Leases</Tabs.Tab>
        <Tabs.Tab value="reservations">Reservations</Tabs.Tab>
      </Tabs.List>
      <Tabs.Panel value="leases" pt="md"><LeasesTab domain={domain} /></Tabs.Panel>
      <Tabs.Panel value="reservations" pt="md"><ReservationsTab domain={domain} /></Tabs.Panel>
    </Tabs>
  );
}

function LeasesTab({ domain }: { domain: string }) {
  const leases = useLeases();
  const keaSubnets = useKeaSubnets();
  const [convert, setConvert] = useState<Lease | null>(null);
  const [search, setSearch] = useState("");
  const [subnetId, setSubnetId] = useState<number | null>(null);
  const [kind, setKind] = useState<LeaseFilter>("all");
  const { sort, toggle } = useSort<LeaseKey>({ key: "ip", dir: "asc" });

  if (leases.isPending) return <Loader />;
  if (leases.isError) return <Alert color="red">{describeError(leases.error)}</Alert>;
  if (leases.data.length === 0) return <Text c="dimmed">No active leases.</Text>;
  const shown = sortRows(filterLeases(leases.data, search, subnetId, kind), sort, leaseSort);
  return (
    <>
      <Group mb="md">
        <SearchInput placeholder="Search IP, MAC, hostname…" value={search} onChange={setSearch} />
        <SubnetSelect ids={subnetIds(leases.data)} value={subnetId} onChange={setSubnetId} />
        <Select
          w={{ base: "100%", xs: 180 }}
          aria-label="Lease type"
          data={[
            { value: "all", label: "All leases" },
            { value: "dynamic", label: "Not reserved" },
            { value: "reserved", label: "Reserved" },
          ]}
          value={kind}
          onChange={(v) => setKind((v as LeaseFilter | null) ?? "all")}
          allowDeselect={false}
        />
        <FilterCount shown={shown.length} total={leases.data.length} />
      </Group>
      {shown.length === 0 ? <Text c="dimmed">No leases match.</Text> : (
        <Table.ScrollContainer minWidth={640} type="native">
          <Table striped highlightOnHover>
            <Table.Thead>
              <Table.Tr>
                <SortTh k="ip" sort={sort} onSort={toggle}>IP</SortTh>
                <SortTh k="mac" sort={sort} onSort={toggle}>MAC</SortTh>
                <SortTh k="hostname" sort={sort} onSort={toggle}>Hostname</SortTh>
                <SortTh k="subnet" sort={sort} onSort={toggle}>Subnet</SortTh>
                <SortTh k="expires" sort={sort} onSort={toggle}>Expires</SortTh>
                <ActionsTh />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {shown.map((l) => (
                <Table.Tr key={`${l.subnetId}-${l.ipAddress}`}>
                  <Table.Td><Code>{l.ipAddress}</Code></Table.Td>
                  <Table.Td>{l.hwAddress}</Table.Td>
                  <Table.Td>{l.hostname || "—"}</Table.Td>
                  <Table.Td>{l.subnetId}</Table.Td>
                  <Table.Td>{formatTime(l.expires)}</Table.Td>
                  <Table.Td>
                    <RowActions>
                      {l.reserved ? (
                        <Badge color="violet" variant="light" miw="max-content">Reserved</Badge>
                      ) : (
                        <RowAction label="Convert to reserved" icon={BookmarkAddIcon} onClick={() => setConvert(l)} />
                      )}
                    </RowActions>
                  </Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      <Modal opened={convert !== null} onClose={() => setConvert(null)} title="Convert to reserved">
        {convert && (
          <ReservationForm
            keaSubnets={keaSubnets.data ?? []}
            domain={domain}
            initial={{
              subnetId: convert.subnetId, hwAddress: convert.hwAddress, ipAddress: convert.ipAddress,
              hostname: convert.hostname, dnsName: convert.suggestedDnsName,
            }}
            onDone={() => setConvert(null)}
            onCancel={() => setConvert(null)}
          />
        )}
      </Modal>
    </>
  );
}

function ReservationsTab({ domain }: { domain: string }) {
  const qc = useQueryClient();
  const list = useReservations();
  const keaSubnets = useKeaSubnets();
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<Reservation | null>(null);
  const [editingDns, setEditingDns] = useState<Reservation | null>(null);
  const [search, setSearch] = useState("");
  const [subnetId, setSubnetId] = useState<number | null>(null);
  const [kind, setKind] = useState<ReservationFilter>("all");
  const { sort, toggle } = useSort<ReservationKey>({ key: "ip", dir: "asc" });

  async function remove(r: Reservation) {
    if (!window.confirm(`Delete the reservation ${r.ipAddress} for ${r.hwAddress}?`)) return;
    const deleteDns = !!r.dnsName && window.confirm(`Also delete the DNS name ${r.dnsName}?`);
    try {
      const res = await api<MutationResult>("DELETE", `/reservations/${r.subnetId}/${encodeURIComponent(r.hwAddress)}`, {
        expectedIpAddress: r.ipAddress,
        deleteDns,
      });
      await qc.invalidateQueries();
      if (res.dnsError) notifyWarn("Reservation deleted, but the DNS name was not", res.dnsError);
      else notifyOk("Reservation deleted");
    } catch (e) {
      notifyError(e, "Delete failed");
    }
  }

  async function attachDns(r: Reservation) {
    const name = window.prompt("DNS name for this reservation", r.dnsName || suggestDnsName(r.hostname, domain))?.trim();
    if (!name) return;
    try {
      await api("POST", `/reservations/${r.subnetId}/${encodeURIComponent(r.hwAddress)}/dns`, { dnsName: name });
      await qc.invalidateQueries();
      notifyOk(`DNS name ${name} added`);
    } catch (e) {
      notifyError(e, "Adding the DNS name failed");
    }
  }

  if (list.isPending) return <Loader />;
  if (list.isError) return <Alert color="red">{describeError(list.error)}</Alert>;
  const all = list.data.reservations;
  const shown = sortRows(filterReservations(all, search, subnetId, kind), sort, reservationSort);
  return (
    <>
      <Group justify="space-between" mb="md">
        {list.data.dnsError ? (
          <Alert color="orange" title="AdGuard unreachable">DNS links can't be checked right now: {list.data.dnsError}</Alert>
        ) : (
          <span />
        )}
        <Button onClick={() => setAdding(true)}>Add reservation</Button>
      </Group>
      <Group mb="md">
        <SearchInput placeholder="Search MAC, IP, hostname, DNS name…" value={search} onChange={setSearch} />
        <SubnetSelect ids={subnetIds(all)} value={subnetId} onChange={setSubnetId} />
        <Select
          w={{ base: "100%", xs: 200 }}
          aria-label="Reservation type"
          data={[
            { value: "all", label: "All reservations" },
            { value: "withDns", label: "With a DNS name" },
            { value: "withoutDns", label: "Without a DNS name" },
            { value: "broken", label: "DNS missing in AdGuard" },
            { value: "readOnly", label: "Read-only" },
          ]}
          value={kind}
          onChange={(v) => setKind((v as ReservationFilter | null) ?? "all")}
          allowDeselect={false}
        />
        <FilterCount shown={shown.length} total={all.length} />
      </Group>
      {shown.length === 0 ? (
        <Text c="dimmed">{all.length === 0 ? "No reservations yet." : "No reservations match."}</Text>
      ) : (
        <Table.ScrollContainer minWidth={720} type="native">
          <Table striped highlightOnHover>
            <Table.Thead>
              <Table.Tr>
                <SortTh k="subnet" sort={sort} onSort={toggle}>Subnet</SortTh>
                <SortTh k="identifier" sort={sort} onSort={toggle}>Identifier</SortTh>
                <SortTh k="ip" sort={sort} onSort={toggle}>IP</SortTh>
                <SortTh k="hostname" sort={sort} onSort={toggle}>Hostname</SortTh>
                <SortTh k="dns" sort={sort} onSort={toggle}>DNS name</SortTh>
                <ActionsTh />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {shown.map((r) => (
                <Table.Tr key={`${r.subnetId}-${r.identifierType}-${r.identifier}`}>
                  <Table.Td>{r.subnetId}</Table.Td>
                  <Table.Td>{r.readOnly ? `${r.identifierType} ${r.identifier}` : r.hwAddress}</Table.Td>
                  <Table.Td><Code>{r.ipAddress}</Code></Table.Td>
                  <Table.Td>{r.hostname || "—"}</Table.Td>
                  <Table.Td>
                    <Group gap="xs">
                      {r.dnsName || "—"}
                      {r.dnsLinkBroken && <Badge color="red" variant="light">missing in AdGuard</Badge>}
                    </Group>
                  </Table.Td>
                  <Table.Td>
                    {r.readOnly ? (
                      <Tooltip label={`Identified by ${r.identifierType}, not a MAC address: change it in Kea directly`}>
                        <Text size="xs" c="dimmed" ta="right">read-only</Text>
                      </Tooltip>
                    ) : (
                      <RowActions>
                        {(!r.dnsName || r.dnsLinkBroken) && (
                          <RowAction
                            label={r.dnsLinkBroken ? "Recreate DNS" : "Add DNS"}
                            icon={r.dnsLinkBroken ? RestoreIcon : AddLinkIcon}
                            onClick={() => attachDns(r)}
                          />
                        )}
                        {r.dnsName && !r.dnsLinkBroken && (
                          <RowAction label="Edit DNS" icon={DnsIcon} onClick={() => setEditingDns(r)} />
                        )}
                        <RowAction label="Edit" icon={EditIcon} onClick={() => setEditing(r)} />
                        <RowAction label="Delete" icon={DeleteIcon} color="red" onClick={() => remove(r)} />
                      </RowActions>
                    )}
                  </Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      <Modal opened={adding} onClose={() => setAdding(false)} title="Add reservation">
        <ReservationForm keaSubnets={keaSubnets.data ?? []} domain={domain} onDone={() => setAdding(false)} onCancel={() => setAdding(false)} />
      </Modal>
      <Modal opened={editingDns !== null} onClose={() => setEditingDns(null)} title="Edit DNS name">
        {editingDns && (
          <RewriteForm
            domain={domain}
            old={{ domain: editingDns.dnsName, answer: editingDns.ipAddress }}
            onDone={() => setEditingDns(null)}
            onCancel={() => setEditingDns(null)}
          />
        )}
      </Modal>
      <Modal opened={editing !== null} onClose={() => setEditing(null)} title="Edit reservation">
        {editing && (
          <ReservationForm keaSubnets={keaSubnets.data ?? []} domain={domain} edit={editing} onDone={() => setEditing(null)} onCancel={() => setEditing(null)} />
        )}
      </Modal>
    </>
  );
}
