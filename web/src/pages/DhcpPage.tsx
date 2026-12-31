import { useState } from "react";
import { Alert, Badge, Button, Group, Select, Stack, Tabs } from "@mantine/core";
import { useKeaSubnets, useLeases, useReservations } from "../api/hooks";
import type { Lease, Reservation } from "../api/types";
import { DataList, type Column } from "../components/DataList";
import { DnsNameForm, type DnsTarget } from "../components/DnsNameForm";
import { FilterBar, shownOf } from "../components/FilterBar";
import { FormModal } from "../components/FormModal";
import { AddressPanel } from "../components/HostPanel";
import { AddIcon, AddLinkIcon, BookmarkAddIcon, DeleteIcon, DnsIcon, EditIcon, RestoreIcon } from "../components/icons";
import { EmptyState, ListSkeleton, LoadError, PageHeader } from "../components/PageParts";
import { ReservationForm } from "../components/ReservationForm";
import { RewriteForm } from "../components/RewriteForm";
import { useSort } from "../components/TableTools";
import { useDeleteReservation } from "../lib/deleteReservation";
import { suggestDnsName } from "../lib/dns";
import {
  filterLeases, filterReservations, leaseSort, readOnlyReason, reservationSort, subnetIds,
  type LeaseFilter, type LeaseKey, type ReservationFilter, type ReservationKey,
} from "../lib/filters";
import { formatTime } from "../lib/format";
import { sortRows } from "../lib/table";

function SubnetSelect({ ids, value, onChange }: { ids: number[]; value: number | null; onChange: (v: number | null) => void }) {
  return (
    <Select
      w={{ base: "100%", sm: 160 }} aria-label="Subnet" placeholder="All subnets" clearable
      data={ids.map((id) => ({ value: String(id), label: `Subnet ${id}` }))}
      value={value === null ? null : String(value)} onChange={(v) => onChange(v === null ? null : Number(v))}
    />
  );
}

/** The address whose card is open. Leases and reservations both have these. */
type Address = Pick<Lease, "ipAddress" | "subnetId">;

export function DhcpPage({ domain }: { domain: string }) {
  const [tab, setTab] = useState<string | null>("leases");
  const [address, setAddress] = useState<Address | null>(null);
  return (
    <Stack>
      <PageHeader title="DHCP">
        {tab === "reservations" && <AddReservation domain={domain} />}
      </PageHeader>
      <Tabs value={tab} onChange={setTab} keepMounted={false}>
        <Tabs.List>
          <Tabs.Tab value="leases">Leases</Tabs.Tab>
          <Tabs.Tab value="reservations">Reservations</Tabs.Tab>
        </Tabs.List>
        <Tabs.Panel value="leases" pt="md"><LeasesTab domain={domain} onOpen={setAddress} /></Tabs.Panel>
        <Tabs.Panel value="reservations" pt="md"><ReservationsTab domain={domain} onOpen={setAddress} /></Tabs.Panel>
      </Tabs>
      {address && <AddressPanel ip={address.ipAddress} keaSubnetId={address.subnetId} domain={domain} onClose={() => setAddress(null)} />}
    </Stack>
  );
}

/** The button and its form. The button is there only when the list has loaded, like on the DNS page. */
function AddReservation({ domain }: { domain: string }) {
  const list = useReservations();
  const keaSubnets = useKeaSubnets();
  const [open, setOpen] = useState(false);
  const close = () => setOpen(false);
  return (
    <>
      {list.isSuccess && <Button leftSection={<AddIcon />} onClick={() => setOpen(true)}>Add reservation</Button>}
      {open && (
        <FormModal title="Add reservation" onClose={close}>
          <ReservationForm keaSubnets={keaSubnets.data ?? []} domain={domain} onDone={close} onCancel={close} />
        </FormModal>
      )}
    </>
  );
}

const leaseColumns: Column<Lease>[] = [
  { key: "ip", label: "IP", priority: "title", render: (l) => <span className="mono">{l.ipAddress}</span> },
  { key: "hostname", label: "Hostname", priority: "always", render: (l) => l.hostname },
  { key: "mac", label: "MAC", priority: "always", render: (l) => <span className="mono">{l.hwAddress}</span> },
  { key: "subnet", label: "Subnet", priority: "wide", render: (l) => l.subnetId },
  { key: "expires", label: "Expires", priority: "always", render: (l) => formatTime(l.expires) },
  { key: "reserved", label: "Reserved", priority: "always", sortable: false, render: (l) => l.reserved && <Badge color="violet">Reserved</Badge> },
];

interface TabProps { domain: string; onOpen: (a: Address) => void }

function LeasesTab({ domain, onOpen }: TabProps) {
  const leases = useLeases();
  const keaSubnets = useKeaSubnets();
  const [convert, setConvert] = useState<Lease | null>(null);
  const [search, setSearch] = useState("");
  const [subnetId, setSubnetId] = useState<number | null>(null);
  const [kind, setKind] = useState<LeaseFilter>("all");
  const { sort, setSort, toggle } = useSort<LeaseKey>({ key: "ip", dir: "asc" });

  if (leases.isPending) return <ListSkeleton />;
  if (leases.isError) return <LoadError error={leases.error} onRetry={() => void leases.refetch()} />;
  if (leases.data.length === 0) return <EmptyState message="No active leases." />;
  const shown = sortRows(filterLeases(leases.data, search, subnetId, kind), sort, leaseSort);
  return (
    <Stack>
      <FilterBar
        search={search} onSearch={setSearch} placeholder="Search IP, MAC, hostname…"
        active={(subnetId === null ? 0 : 1) + (kind === "all" ? 0 : 1)} onClear={() => { setSubnetId(null); setKind("all"); }}
        count={shownOf(shown.length, leases.data.length)} sort={sort} onSort={setSort}
        sortOptions={leaseColumns.filter((c) => c.sortable !== false).map((c) => ({ value: c.key as LeaseKey, label: c.label }))}
        filters={
          <>
            <SubnetSelect ids={subnetIds(leases.data)} value={subnetId} onChange={setSubnetId} />
            <Select
              w={{ base: "100%", sm: 180 }} aria-label="Lease type" value={kind} allowDeselect={false}
              onChange={(v) => setKind((v as LeaseFilter | null) ?? "all")}
              data={[{ value: "all", label: "All leases" }, { value: "dynamic", label: "Not reserved" }, { value: "reserved", label: "Reserved" }]}
            />
          </>
        }
      />
      {shown.length === 0 ? <EmptyState message="No leases match." /> : (
        <DataList
          label="Leases" rows={shown} rowKey={(l) => `${l.subnetId}-${l.ipAddress}`} rowName={(l) => l.ipAddress} columns={leaseColumns} sort={sort} onSort={toggle} onOpen={onOpen}
          actions={(l) => (l.reserved ? [] : [{ label: "Convert to reserved", icon: BookmarkAddIcon, onClick: () => setConvert(l) }])}
        />
      )}
      {convert && (
        <FormModal title="Convert to reserved" onClose={() => setConvert(null)}>
          <ReservationForm
            keaSubnets={keaSubnets.data ?? []} domain={domain}
            initial={{ subnetId: convert.subnetId, hwAddress: convert.hwAddress, ipAddress: convert.ipAddress, hostname: convert.hostname, dnsName: convert.suggestedDnsName }}
            onDone={() => setConvert(null)} onCancel={() => setConvert(null)}
          />
        </FormModal>
      )}
    </Stack>
  );
}

const reservationColumns: Column<Reservation>[] = [
  { key: "ip", label: "IP", priority: "title", render: (r) => <span className="mono">{r.ipAddress}</span> },
  { key: "hostname", label: "Hostname", priority: "always", render: (r) => r.hostname },
  { key: "identifier", label: "Identifier", priority: "always", render: (r) => <span className="mono">{r.readOnly ? `${r.identifierType} ${r.identifier}` : r.hwAddress}</span> },
  {
    key: "dns", label: "DNS name", priority: "always",
    render: (r) => r.dnsName && <Group gap="xs"><span className="wrap">{r.dnsName}</span>{r.dnsLinkBroken && <Badge color="red">Missing in AdGuard</Badge>}</Group>,
  },
  { key: "subnet", label: "Subnet", priority: "wide", render: (r) => r.subnetId },
];

function ReservationsTab({ domain, onOpen }: TabProps) {
  const list = useReservations();
  const keaSubnets = useKeaSubnets();
  const remove = useDeleteReservation();
  const [editing, setEditing] = useState<Reservation | null>(null);
  const [editingDns, setEditingDns] = useState<Reservation | null>(null);
  const [addingDns, setAddingDns] = useState<DnsTarget | null>(null);
  const [search, setSearch] = useState("");
  const [subnetId, setSubnetId] = useState<number | null>(null);
  const [kind, setKind] = useState<ReservationFilter>("all");
  const { sort, setSort, toggle } = useSort<ReservationKey>({ key: "ip", dir: "asc" });

  const dnsAction = (r: Reservation) => {
    if (r.dnsName && !r.dnsLinkBroken) return { label: "Edit DNS name", icon: DnsIcon, onClick: () => setEditingDns(r) };
    const target = { subnetId: r.subnetId, hwAddress: r.hwAddress, ipAddress: r.ipAddress, name: r.dnsName || suggestDnsName(r.hostname, domain), recreate: r.dnsLinkBroken };
    return { label: r.dnsLinkBroken ? "Recreate DNS name" : "Add DNS name", icon: r.dnsLinkBroken ? RestoreIcon : AddLinkIcon, onClick: () => setAddingDns(target) };
  };

  if (list.isPending) return <ListSkeleton />;
  if (list.isError) return <LoadError error={list.error} onRetry={() => void list.refetch()} />;
  const all = list.data.reservations;
  const shown = sortRows(filterReservations(all, search, subnetId, kind), sort, reservationSort);
  return (
    <Stack>
      {list.data.dnsError && <Alert color="orange" title="AdGuard can't be reached">DNS links can't be checked right now: {list.data.dnsError}</Alert>}
      {all.length === 0 ? <EmptyState message="No reservations yet." /> : (
        <>
          <FilterBar
            search={search} onSearch={setSearch} placeholder="Search MAC, IP, hostname, DNS name…"
            active={(subnetId === null ? 0 : 1) + (kind === "all" ? 0 : 1)} onClear={() => { setSubnetId(null); setKind("all"); }}
            count={shownOf(shown.length, all.length)} sort={sort} onSort={setSort}
            sortOptions={reservationColumns.map((c) => ({ value: c.key as ReservationKey, label: c.label }))}
            filters={
              <>
                <SubnetSelect ids={subnetIds(all)} value={subnetId} onChange={setSubnetId} />
                <Select
                  w={{ base: "100%", sm: 220 }} aria-label="Reservation type" value={kind} allowDeselect={false}
                  onChange={(v) => setKind((v as ReservationFilter | null) ?? "all")}
                  data={[
                    { value: "all", label: "All reservations" }, { value: "withDns", label: "With a DNS name" },
                    { value: "withoutDns", label: "Without a DNS name" }, { value: "broken", label: "DNS missing in AdGuard" },
                    { value: "readOnly", label: "Read-only" },
                  ]}
                />
              </>
            }
          />
          {shown.length === 0 ? <EmptyState message="No reservations match." /> : (
            <DataList
              label="Reservations" rows={shown} rowKey={(r) => `${r.subnetId}-${r.identifierType}-${r.identifier}-${r.ipAddress}`} rowName={(r) => r.ipAddress}
              columns={reservationColumns} sort={sort} onSort={toggle}
              readOnly={readOnlyReason} onOpen={onOpen}
              actions={(r) => [
                dnsAction(r),
                { label: "Edit", icon: EditIcon, onClick: () => setEditing(r) },
                { label: "Delete", icon: DeleteIcon, danger: true, onClick: () => void remove(r) },
              ]}
            />
          )}
        </>
      )}
      {editing && (
        <FormModal title="Edit reservation" onClose={() => setEditing(null)}>
          <ReservationForm keaSubnets={keaSubnets.data ?? []} domain={domain} edit={editing} onDone={() => setEditing(null)} onCancel={() => setEditing(null)} />
        </FormModal>
      )}
      {editingDns && (
        <FormModal title="Edit DNS name" onClose={() => setEditingDns(null)}>
          <RewriteForm domain={domain} old={{ domain: editingDns.dnsName, answer: editingDns.ipAddress }} onDone={() => setEditingDns(null)} onCancel={() => setEditingDns(null)} />
        </FormModal>
      )}
      {addingDns && (
        <FormModal title={addingDns.recreate ? "Recreate DNS name" : "Add DNS name"} onClose={() => setAddingDns(null)}>
          <DnsNameForm target={addingDns} domain={domain} onDone={() => setAddingDns(null)} onCancel={() => setAddingDns(null)} />
        </FormModal>
      )}
    </Stack>
  );
}
