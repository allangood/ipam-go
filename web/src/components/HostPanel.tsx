import { useEffect, useState } from "react";
import { Alert, Button, Divider, Drawer, Group, Stack, Text, TextInput, Textarea } from "@mantine/core";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import { useKeaSubnets, useReservations } from "../api/hooks";
import type { IPEntry, Subnet } from "../api/types";
import { useConfirmRequest } from "../lib/confirm";
import { useDeleteReservation } from "../lib/deleteReservation";
import { suggestDnsName } from "../lib/dns";
import { formatTime } from "../lib/format";
import { notifyError, notifyOk } from "../lib/notify";
import { useScreen } from "../lib/screen";
import { FormModal } from "./FormModal";
import { AddLinkIcon, BookmarkAddIcon, DeleteIcon, DnsIcon } from "./icons";
import { ReturnFocus } from "./ReturnFocus";
import { ReservationForm } from "./ReservationForm";
import { RewriteForm } from "./RewriteForm";
import { RowAction } from "./RowAction";
import { StatusBadge } from "./StatusBadge";

function Detail({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <Group justify="space-between" wrap="nowrap" align="baseline">
      <Text size="sm" c="dimmed" style={{ flexShrink: 0 }}>{label}</Text>
      <Text size="sm" ta="right" className={mono ? "wrap mono" : "wrap"}>{value || "—"}</Text>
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
  const phone = useScreen() === "phone";
  const asking = useConfirmRequest() !== null;
  const reservations = useReservations();
  const deleteReservation = useDeleteReservation();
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

  if (!entry) return null;
  const formOpen = reserveOpen || dnsOpen || editingName !== null;
  // The server deletes only the linked DNS name, so ask about that one, not every name of the address.
  const linked = reservations.data?.reservations?.find((r) => r.subnetId === subnet.keaSubnetId && r.hwAddress === entry.mac);
  const keaDown = keaError && <Text size="xs" c="dimmed">Unavailable while Kea can't be reached: {keaError}</Text>;
  const reserveTitle = entry.status === "dhcp" ? "Convert to reserved" : "Add reservation";
  const suggestedName = suggestDnsName(entry.label || entry.hostname, domain);
  return (
    <>
      <ReturnFocus />
      <Drawer
        opened onClose={onClose} position="right" size={phone ? "100%" : "md"}
        closeOnEscape={!asking && !formOpen} // Escape closes only the window on top
        closeButtonProps={{ "aria-label": "Close" }}
        title={<Text fw={650} className="mono">{entry.ip}</Text>}
      >
        <Stack>
          <Group>
            <StatusBadge status={entry.status} />
            {entry.alive && entry.rttMs !== null && <Text size="sm">{entry.rttMs.toFixed(1)} ms</Text>}
          </Group>
          <Detail label="MAC" value={entry.mac} mono />
          <Detail label="Hostname" value={entry.hostname} />
          {(entry.dnsNames ?? []).length === 0 ? (
            <Detail label="DNS names" value="" />
          ) : (
            (entry.dnsNames ?? []).map((n) => (
              <Group key={n} justify="space-between" wrap="nowrap">
                <Text size="sm" c="dimmed" style={{ flexShrink: 0 }}>DNS name</Text>
                <Group gap="xs" wrap="nowrap" className="wrap">
                  <Text size="sm" className="wrap">{n}</Text>
                  <RowAction label={`Edit ${n}`} icon={DnsIcon} disabled={!!dnsError} onClick={() => setEditingName(n)} />
                </Group>
              </Group>
            ))
          )}
          <Detail label="First seen" value={entry.firstSeen ? formatTime(entry.firstSeen) : ""} />
          <Detail label="Last seen" value={entry.lastSeen ? formatTime(entry.lastSeen) : ""} />
          <Detail label="Lease expires" value={entry.leaseExpires ? formatTime(entry.leaseExpires) : ""} />

          <Divider />
          <TextInput label="Label" value={label} onChange={(e) => setLabel(e.currentTarget.value)} />
          <Textarea label="Note" autosize minRows={2} value={note} onChange={(e) => setNote(e.currentTarget.value)} />
          <Button variant="default" loading={saveNote.isPending} onClick={() => saveNote.mutate(entry.ip)}>
            Save label and note
          </Button>

          <Divider />
          {entry.status !== "reserved" &&
            (subnet.keaSubnetId === null ? (
              <Alert color="gray">Link this subnet to a Kea subnet on the Subnets page to make reservations here.</Alert>
            ) : (
              <>
                <Button leftSection={<BookmarkAddIcon />} onClick={() => setReserveOpen(true)} disabled={!!keaError}>{reserveTitle}</Button>
                {keaDown}
              </>
            ))}
          <Button variant="light" leftSection={<AddLinkIcon />} onClick={() => setDnsOpen(true)} disabled={!!dnsError}>Add DNS name</Button>
          {dnsError && <Text size="xs" c="dimmed">Unavailable while AdGuard can't be reached: {dnsError}</Text>}
          {entry.status === "reserved" && subnet.keaSubnetId !== null && entry.mac && (
            <>
              <Button
                color="red" variant="light" leftSection={<DeleteIcon />} disabled={!!keaError || !reservations.data}
                onClick={() => void deleteReservation({
                  subnetId: subnet.keaSubnetId as number, hwAddress: entry.mac, ipAddress: entry.ip,
                  dnsName: linked?.dnsName ?? "", dnsLinkBroken: linked?.dnsLinkBroken ?? false,
                })}
              >
                Delete reservation
              </Button>
              {keaDown}
              {!keaError && reservations.isError && !reservations.data && ( // without them the linked DNS name is unknown
                <Group gap="xs" justify="space-between" wrap="nowrap">
                  <Text size="xs" c="dimmed" className="wrap">Reservations can't be loaded: {describeError(reservations.error)}</Text>
                  <Button variant="default" size="xs" loading={reservations.isFetching} onClick={() => void reservations.refetch()}>Retry</Button>
                </Group>
              )}
            </>
          )}
        </Stack>

        {reserveOpen && (
          <FormModal title={reserveTitle} onClose={() => setReserveOpen(false)}>
            <ReservationForm
              keaSubnets={keaSubnets.data ?? []}
              domain={domain}
              initial={{ subnetId: subnet.keaSubnetId ?? undefined, hwAddress: entry.mac, ipAddress: entry.ip, hostname: entry.hostname }}
              onDone={() => setReserveOpen(false)}
              onCancel={() => setReserveOpen(false)}
            />
          </FormModal>
        )}
        {editingName !== null && (
          <FormModal title="Edit DNS name" onClose={() => setEditingName(null)}>
            <RewriteForm domain={domain} old={{ domain: editingName, answer: entry.ip }} onDone={() => setEditingName(null)} onCancel={() => setEditingName(null)} />
          </FormModal>
        )}
        {dnsOpen && (
          <FormModal title="Add DNS name" onClose={() => setDnsOpen(false)}>
            <RewriteForm domain={domain} defaultName={suggestedName} defaultAnswer={entry.ip} onDone={() => setDnsOpen(false)} onCancel={() => setDnsOpen(false)} />
          </FormModal>
        )}
      </Drawer>
    </>
  );
}
