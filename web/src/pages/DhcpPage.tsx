import { useState } from "react";
import { Alert, Badge, Button, Code, Group, Loader, Modal, Table, Tabs, Text, Tooltip } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import { useKeaSubnets, useLeases, useReservations } from "../api/hooks";
import type { Lease, MutationResult, Reservation } from "../api/types";
import { ReservationForm } from "../components/ReservationForm";
import { RewriteForm } from "../components/RewriteForm";
import { suggestDnsName } from "../lib/dns";
import { formatTime } from "../lib/format";
import { notifyError, notifyOk, notifyWarn } from "../lib/notify";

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

  if (leases.isPending) return <Loader />;
  if (leases.isError) return <Alert color="red">{describeError(leases.error)}</Alert>;
  if (leases.data.length === 0) return <Text c="dimmed">No active leases.</Text>;
  return (
    <>
      <Table.ScrollContainer minWidth={640} type="native">
        <Table striped highlightOnHover>
          <Table.Thead>
            <Table.Tr>
              <Table.Th>IP</Table.Th><Table.Th>MAC</Table.Th><Table.Th>Hostname</Table.Th>
              <Table.Th>Subnet</Table.Th><Table.Th>Expires</Table.Th><Table.Th />
            </Table.Tr>
          </Table.Thead>
          <Table.Tbody>
            {leases.data.map((l) => (
              <Table.Tr key={`${l.subnetId}-${l.ipAddress}`}>
                <Table.Td><Code>{l.ipAddress}</Code></Table.Td>
                <Table.Td>{l.hwAddress}</Table.Td>
                <Table.Td>{l.hostname || "—"}</Table.Td>
                <Table.Td>{l.subnetId}</Table.Td>
                <Table.Td>{formatTime(l.expires)}</Table.Td>
                <Table.Td>
                  {l.reserved ? (
                    <Badge color="violet" variant="light">Reserved</Badge>
                  ) : (
                    <Button size="xs" onClick={() => setConvert(l)}>Convert to reserved</Button>
                  )}
                </Table.Td>
              </Table.Tr>
            ))}
          </Table.Tbody>
        </Table>
      </Table.ScrollContainer>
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
      <Table.ScrollContainer minWidth={720} type="native">
        <Table striped highlightOnHover>
          <Table.Thead>
            <Table.Tr>
              <Table.Th>Subnet</Table.Th><Table.Th>Identifier</Table.Th><Table.Th>IP</Table.Th>
              <Table.Th>Hostname</Table.Th><Table.Th>DNS name</Table.Th><Table.Th />
            </Table.Tr>
          </Table.Thead>
          <Table.Tbody>
            {list.data.reservations.map((r) => (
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
                      <Text size="xs" c="dimmed">read-only</Text>
                    </Tooltip>
                  ) : (
                    <Group gap="xs" justify="flex-end" wrap="nowrap">
                      {(!r.dnsName || r.dnsLinkBroken) && (
                        <Button size="xs" variant="light" onClick={() => attachDns(r)}>
                          {r.dnsLinkBroken ? "Recreate DNS" : "Add DNS"}
                        </Button>
                      )}
                      {r.dnsName && !r.dnsLinkBroken && (
                        <Button size="xs" variant="light" onClick={() => setEditingDns(r)}>Edit DNS</Button>
                      )}
                      <Button size="xs" variant="default" onClick={() => setEditing(r)}>Edit</Button>
                      <Button size="xs" color="red" variant="light" onClick={() => remove(r)}>Delete</Button>
                    </Group>
                  )}
                </Table.Td>
              </Table.Tr>
            ))}
          </Table.Tbody>
        </Table>
      </Table.ScrollContainer>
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
