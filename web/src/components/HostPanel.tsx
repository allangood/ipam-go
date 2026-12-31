import { useEffect, useState, type ReactNode } from "react";
import { Alert, Button, Divider, Drawer, Group, Loader, Stack, Text, TextInput, Textarea } from "@mantine/core";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router";
import { api, describeError } from "../api/client";
import { useIPMap, useKeaSubnets, useReservations, useSubnets } from "../api/hooks";
import type { IPEntry, Subnet } from "../api/types";
import { useConfirmRequest } from "../lib/confirm";
import { useDeleteReservation } from "../lib/deleteReservation";
import { suggestDnsName } from "../lib/dns";
import { formatTime } from "../lib/format";
import { readOnlyReason } from "../lib/filters";
import { notifyError, notifyOk } from "../lib/notify";
import { useScreen } from "../lib/screen";
import { FormModal } from "./FormModal";
import { AddLinkIcon, BookmarkAddIcon, DeleteIcon, DnsIcon } from "./icons";
import { EmptyState, LoadError } from "./PageParts";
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

/** The window open above the card: a form, or a DNS name that is being edited. */
type OpenForm = "reserve" | "dns" | { name: string } | null;
interface FormState { form: OpenForm; setForm: (f: OpenForm) => void }

function AddressDrawer({ ip, onClose, children }: { ip: string; onClose: () => void; children: (s: FormState) => ReactNode }) {
  const phone = useScreen() === "phone";
  const asking = useConfirmRequest() !== null;
  const [form, setForm] = useState<OpenForm>(null);
  return (
    <>
      <ReturnFocus />
      <Drawer
        opened onClose={onClose} position="right" size={phone ? "100%" : "md"}
        closeOnEscape={!asking && form === null} // Escape closes only the window on top
        closeButtonProps={{ "aria-label": "Close" }}
        title={<Text fw={650} className="mono">{ip}</Text>}
      >
        {children({ form, setForm })}
      </Drawer>
    </>
  );
}

interface DetailsProps {
  entry: IPEntry;
  subnet: Subnet;
  domain: string;
  keaError?: string;
  dnsError?: string;
}

/** The card of an address on the IP Map. */
export function HostPanel({ entry, onClose, ...rest }: Omit<DetailsProps, "entry"> & { entry: IPEntry | null; onClose: () => void }) {
  return entry && <AddressDrawer ip={entry.ip} onClose={onClose}>{(s) => <HostDetails entry={entry} {...rest} {...s} />}</AddressDrawer>;
}

/** The same card for an address that comes from Kea. It loads the rest from the IP Map. */
export function AddressPanel({ ip, keaSubnetId, domain, onClose }: { ip: string; keaSubnetId: number; domain: string; onClose: () => void }) {
  const subnets = useSubnets();
  const subnet = subnets.data?.find((s) => s.keaSubnetId === keaSubnetId);
  const map = useIPMap(subnet?.id ?? null);
  const entry = map.data?.entries.find((e) => e.ip === ip);
  const failed = [subnets, map].find((q) => q.isError && !q.data);
  return (
    <AddressDrawer ip={ip} onClose={onClose}>
      {(s) => map.data && entry ? (
        <HostDetails entry={entry} subnet={map.data.subnet} domain={domain} keaError={map.data.keaError} dnsError={map.data.dnsError} {...s} />
      ) : failed ? (
        <LoadError error={failed.error} onRetry={() => void failed.refetch()} />
      ) : subnets.data && !subnet ? (
        <EmptyState message={`Kea subnet ${keaSubnetId} is not in this app yet. Import it from Kea or link it on the Subnets page.`}>
          <Button component={Link} to="/subnets" variant="default">Open Subnets</Button>
        </EmptyState>
      ) : map.data ? (
        <EmptyState message="This address is not in use any more, or it is outside its subnet." />
      ) : (
        <Loader aria-label="Loading the address" />
      )}
    </AddressDrawer>
  );
}

function HostDetails({ entry, subnet, domain, keaError, dnsError, form, setForm }: DetailsProps & FormState) {
  const qc = useQueryClient();
  const keaSubnets = useKeaSubnets();
  const reservations = useReservations();
  const deleteReservation = useDeleteReservation();
  const closeForm = () => setForm(null);
  useEffect(() => () => setForm(null), [setForm]); // the address can disappear while a form is open
  const [label, setLabel] = useState("");
  const [note, setNote] = useState("");

  useEffect(() => {
    setLabel(entry.label);
    setNote(entry.note);
  }, [entry.ip, entry.label, entry.note]);

  const saveNote = useMutation({
    mutationFn: (ip: string) => api("PUT", `/hosts/${encodeURIComponent(ip)}`, { label, note }),
    onSuccess: () => {
      void qc.invalidateQueries();
      notifyOk("Label and note saved");
    },
    onError: (e) => notifyError(e),
  });

  // The server deletes only the linked DNS name, so ask about that one, not every name of the address.
  const reservation = reservations.data?.reservations?.find((r) => r.subnetId === subnet.keaSubnetId && r.ipAddress === entry.ip);
  const keaDown = keaError && <Text size="xs" c="dimmed">Unavailable while Kea can't be reached: {keaError}</Text>;
  const reserveTitle = entry.status === "dhcp" ? "Convert to reserved" : "Add reservation";
  const suggestedName = suggestDnsName(entry.label || entry.hostname, domain);
  return (
    <>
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
                <RowAction label={`Edit ${n}`} icon={DnsIcon} disabled={!!dnsError} onClick={() => setForm({ name: n })} />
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
              <Button leftSection={<BookmarkAddIcon />} onClick={() => setForm("reserve")} disabled={!!keaError}>{reserveTitle}</Button>
              {keaDown}
            </>
          ))}
        <Button variant="light" leftSection={<AddLinkIcon />} onClick={() => setForm("dns")} disabled={!!dnsError}>Add DNS name</Button>
        {dnsError && <Text size="xs" c="dimmed">Unavailable while AdGuard can't be reached: {dnsError}</Text>}
        {reservation?.readOnly && <Text size="sm" c="dimmed">{readOnlyReason(reservation)}</Text>}
        {entry.status === "reserved" && subnet.keaSubnetId !== null && entry.mac && !reservation?.readOnly && (
          <>
            <Button
              color="red" variant="light" leftSection={<DeleteIcon />} disabled={!!keaError || !reservations.data}
              onClick={() => void deleteReservation({
                subnetId: subnet.keaSubnetId as number, hwAddress: entry.mac, ipAddress: entry.ip,
                dnsName: reservation?.dnsName ?? "", dnsLinkBroken: reservation?.dnsLinkBroken ?? false,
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

      {form === "reserve" && (
        <FormModal title={reserveTitle} onClose={closeForm}>
          <ReservationForm
            keaSubnets={keaSubnets.data ?? []}
            domain={domain}
            initial={{ subnetId: subnet.keaSubnetId ?? undefined, hwAddress: entry.mac, ipAddress: entry.ip, hostname: entry.hostname }}
            onDone={closeForm}
            onCancel={closeForm}
          />
        </FormModal>
      )}
      {form !== null && typeof form === "object" && (
        <FormModal title="Edit DNS name" onClose={closeForm}>
          <RewriteForm domain={domain} old={{ domain: form.name, answer: entry.ip }} onDone={closeForm} onCancel={closeForm} />
        </FormModal>
      )}
      {form === "dns" && (
        <FormModal title="Add DNS name" onClose={closeForm}>
          <RewriteForm domain={domain} defaultName={suggestedName} defaultAnswer={entry.ip} onDone={closeForm} onCancel={closeForm} />
        </FormModal>
      )}
    </>
  );
}
