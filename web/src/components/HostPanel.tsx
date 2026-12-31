import { useEffect, useState } from "react";
import { Alert, Button, Drawer, Group, Modal, Stack, Text, TextInput, Textarea } from "@mantine/core";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "../api/client";
import { useKeaSubnets } from "../api/hooks";
import type { IPEntry, MutationResult, Subnet } from "../api/types";
import { suggestDnsName } from "../lib/dns";
import { formatTime } from "../lib/format";
import { notifyError, notifyOk, notifyWarn } from "../lib/notify";
import { EditIcon } from "./icons";
import { ReservationForm } from "./ReservationForm";
import { RewriteForm } from "./RewriteForm";
import { RowAction } from "./RowAction";
import { StatusBadge } from "./StatusBadge";

function Detail({ label, value }: { label: string; value: string }) {
  return (
    <Group justify="space-between" wrap="nowrap">
      <Text size="sm" c="dimmed">{label}</Text>
      <Text size="sm" ta="right">{value || "—"}</Text>
    </Group>
  );
}

interface Props {
  entry: IPEntry | null;
  subnet: Subnet;
  domain: string;
  keaError?: string;
  dnsError?: string;
  onClose: () => void;
}

export function HostPanel({ entry, subnet, domain, keaError, dnsError, onClose }: Props) {
  const qc = useQueryClient();
  const keaSubnets = useKeaSubnets();
  const [reserveOpen, setReserveOpen] = useState(false);
  const [dnsOpen, setDnsOpen] = useState(false);
  const [editingName, setEditingName] = useState<string | null>(null);
  const [label, setLabel] = useState("");
  const [note, setNote] = useState("");

  useEffect(() => {
    setLabel(entry?.label ?? "");
    setNote(entry?.note ?? "");
  }, [entry?.ip, entry?.label, entry?.note]);

  const saveNote = useMutation({
    mutationFn: (ip: string) => api("PUT", `/hosts/${encodeURIComponent(ip)}`, { label, note }),
    onSuccess: () => {
      void qc.invalidateQueries();
      notifyOk("Label and note saved");
    },
    onError: (e) => notifyError(e),
  });

  async function unreserve(keaSubnetId: number, e: IPEntry) {
    if (!window.confirm(`Remove the reservation ${e.ip} for ${e.mac}? The device keeps its address until its lease runs out.`)) return;
    const names = e.dnsNames ?? [];
    const deleteDns = names.length > 0 && window.confirm(`Also delete its DNS name (${names.join(", ")})?`);
    try {
      const res = await api<MutationResult>("DELETE", `/reservations/${keaSubnetId}/${encodeURIComponent(e.mac)}`, {
        expectedIpAddress: e.ip,
        deleteDns,
      });
      await qc.invalidateQueries();
      if (res.dnsError) notifyWarn("Reservation removed, but the DNS name was not", res.dnsError);
      else notifyOk("Reservation removed");
    } catch (err) {
      notifyError(err, "Removing the reservation failed");
    }
  }

  if (!entry) return null;
  return (
    <Drawer opened onClose={onClose} position="right" size="md" title={<Text fw={600}>{entry.ip}</Text>}>
      <Stack>
        <Group>
          <StatusBadge status={entry.status} />
          {entry.alive && entry.rttMs !== null && <Text size="sm">{entry.rttMs.toFixed(1)} ms</Text>}
        </Group>
        <Detail label="MAC" value={entry.mac} />
        <Detail label="Hostname" value={entry.hostname} />
        {(entry.dnsNames ?? []).length === 0 ? (
          <Detail label="DNS names" value="" />
        ) : (
          (entry.dnsNames ?? []).map((n) => (
            <Group key={n} justify="space-between" wrap="nowrap">
              <Text size="sm" c="dimmed">DNS name</Text>
              <Group gap="xs" wrap="nowrap">
                <Text size="sm">{n}</Text>
                <RowAction label={`Edit ${n}`} icon={EditIcon} disabled={!!dnsError} onClick={() => setEditingName(n)} />
              </Group>
            </Group>
          ))
        )}
        <Detail label="First seen" value={entry.firstSeen ? formatTime(entry.firstSeen) : ""} />
        <Detail label="Last seen" value={entry.lastSeen ? formatTime(entry.lastSeen) : ""} />
        <Detail label="Lease expires" value={entry.leaseExpires ? formatTime(entry.leaseExpires) : ""} />

        {entry.status !== "reserved" &&
          (subnet.keaSubnetId === null ? (
            <Alert color="gray">Link this subnet to a Kea subnet on the Subnets page to make reservations here.</Alert>
          ) : (
            <>
              <Button onClick={() => setReserveOpen(true)} disabled={!!keaError}>
                {entry.status === "dhcp" ? "Convert to reserved" : "Add reservation"}
              </Button>
              {keaError && <Text size="xs" c="dimmed">Unavailable while Kea can't be reached: {keaError}</Text>}
            </>
          ))}
        {entry.status === "reserved" && subnet.keaSubnetId !== null && entry.mac && (
          <>
            <Button color="red" variant="light" onClick={() => void unreserve(subnet.keaSubnetId as number, entry)} disabled={!!keaError}>
              Remove reservation
            </Button>
            {keaError && <Text size="xs" c="dimmed">Unavailable while Kea can't be reached: {keaError}</Text>}
          </>
        )}
        <Button variant="light" onClick={() => setDnsOpen(true)} disabled={!!dnsError}>Add DNS name</Button>
        {dnsError && <Text size="xs" c="dimmed">Unavailable while AdGuard can't be reached: {dnsError}</Text>}

        <TextInput label="Label" value={label} onChange={(e) => setLabel(e.currentTarget.value)} />
        <Textarea label="Note" autosize minRows={2} value={note} onChange={(e) => setNote(e.currentTarget.value)} />
        <Button variant="default" loading={saveNote.isPending} onClick={() => saveNote.mutate(entry.ip)}>
          Save label and note
        </Button>
      </Stack>

      <Modal opened={reserveOpen} onClose={() => setReserveOpen(false)} title={entry.status === "dhcp" ? "Convert to reserved" : "Add reservation"}>
        <ReservationForm
          keaSubnets={keaSubnets.data ?? []}
          domain={domain}
          initial={{ subnetId: subnet.keaSubnetId ?? undefined, hwAddress: entry.mac, ipAddress: entry.ip, hostname: entry.hostname }}
          onDone={() => setReserveOpen(false)}
          onCancel={() => setReserveOpen(false)}
        />
      </Modal>
      <Modal opened={editingName !== null} onClose={() => setEditingName(null)} title="Edit DNS name">
        {editingName !== null && (
          <RewriteForm
            domain={domain}
            old={{ domain: editingName, answer: entry.ip }}
            onDone={() => setEditingName(null)}
            onCancel={() => setEditingName(null)}
          />
        )}
      </Modal>
      <Modal opened={dnsOpen} onClose={() => setDnsOpen(false)} title="Add DNS name">
        <RewriteForm domain={domain} defaultName={suggestDnsName(entry.label || entry.hostname, domain)} defaultAnswer={entry.ip} onDone={() => setDnsOpen(false)} onCancel={() => setDnsOpen(false)} />
      </Modal>
    </Drawer>
  );
}
