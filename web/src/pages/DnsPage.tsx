import { useState } from "react";
import { Alert, Badge, Button, Group, Select, Stack, Text } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api } from "../api/client";
import { useDNS } from "../api/hooks";
import type { ClientSyncResult, DNSLink, RewriteView } from "../api/types";
import { DataList, type Column } from "../components/DataList";
import { DnsNameForm, type DnsTarget } from "../components/DnsNameForm";
import { FilterBar, shownOf } from "../components/FilterBar";
import { FormModal } from "../components/FormModal";
import { AddIcon, DeleteIcon, EditIcon, RestoreIcon, SyncIcon, UnlinkIcon } from "../components/icons";
import { EmptyState, ListSkeleton, LoadError, PageHeader } from "../components/PageParts";
import { RewriteForm } from "../components/RewriteForm";
import { useSort } from "../components/TableTools";
import { confirmAction } from "../lib/confirm";
import { clientSyncBlocker } from "../lib/dns";
import { filterRewrites, rewriteSort, type RewriteFilter, type RewriteKey } from "../lib/filters";
import { notifyError, notifyOk } from "../lib/notify";
import { sortRows } from "../lib/table";

const keyOf = (rw: RewriteView) => `${rw.domain}|${rw.answer}`;

const columns: Column<RewriteView>[] = [
  {
    key: "domain", label: "Domain", priority: "title",
    render: (rw) => <Group gap="xs"><span className="wrap">{rw.domain}</span>{rw.enabled === false && <Badge color="gray">Disabled in AdGuard</Badge>}</Group>,
  },
  { key: "answer", label: "Answer", priority: "always", render: (rw) => <span className="mono">{rw.answer}</span> },
  {
    key: "link", label: "Linked to", priority: "always",
    render: (rw) => rw.link && <>Reservation <span className="mono">{rw.link.hwAddress}</span> (subnet {rw.link.keaSubnetId})</>,
  },
];

export function DnsPage({ domain }: { domain: string }) {
  const qc = useQueryClient();
  const dns = useDNS();
  const [form, setForm] = useState<RewriteView | "new" | null>(null);
  const [recreating, setRecreating] = useState<DnsTarget | null>(null);
  const [syncing, setSyncing] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const [kind, setKind] = useState<RewriteFilter>("all");
  const { sort, setSort, toggle } = useSort<RewriteKey>({ key: "domain", dir: "asc" });

  async function run(action: () => Promise<unknown>, done: string, failed: string) {
    try {
      await action();
      await qc.invalidateQueries();
      notifyOk(done);
    } catch (e) {
      notifyError(e, failed);
    }
  }
  async function remove(rw: RewriteView) {
    const ok = await confirmAction({
      title: `Delete ${rw.domain}?`,
      message: rw.link ? `It belongs to the reservation for ${rw.link.hwAddress}. The reservation is kept.` : `It points to ${rw.answer}.`,
      action: "Delete DNS name", danger: true,
    });
    if (ok) await run(() => api("DELETE", "/dns", { domain: rw.domain, answer: rw.answer }), "DNS name deleted", "Delete failed");
  }
  async function syncClient(rw: RewriteView) {
    setSyncing(keyOf(rw));
    try {
      const r = await api<ClientSyncResult>("POST", "/dns/client", { domain: rw.domain, answer: rw.answer });
      notifyOk(
        r.action === "created" ? `AdGuard client ${r.name} created`
        : r.action === "updated" ? `AdGuard client ${r.name} updated`
        : `AdGuard client ${r.name} is already in sync`,
      );
    } catch (e) {
      notifyError(e, "Syncing the AdGuard client failed");
    } finally {
      setSyncing(null);
    }
  }
  const recreate = (l: DNSLink) => setRecreating({ subnetId: l.keaSubnetId, hwAddress: l.hwAddress, ipAddress: l.ip, name: l.dnsName, recreate: true });
  const forget = (l: DNSLink) => run(() => api("DELETE", `/dns/links/${l.id}`), "Link forgotten", "Forgetting failed");

  const add = <Button leftSection={<AddIcon />} onClick={() => setForm("new")}>Add DNS name</Button>;
  const all = dns.data?.rewrites ?? [];
  const broken = dns.data?.brokenLinks ?? [];
  const shown = sortRows(filterRewrites(all, search, kind), sort, rewriteSort);
  return (
    <Stack>
      <PageHeader title="DNS">{dns.isSuccess && add}</PageHeader>
      {broken.length > 0 && (
        <Alert color="orange" title="Linked names missing in AdGuard">
          <Stack gap="sm">
            {broken.map((l) => (
              <Group key={l.id} justify="space-between" gap="xs">
                <Text size="sm" className="wrap">{l.dnsName} → {l.ip} (reservation {l.hwAddress}, subnet {l.keaSubnetId})</Text>
                <Group gap="xs">
                  <Button size="xs" variant="default" leftSection={<UnlinkIcon />} onClick={() => void forget(l)}>Forget link</Button>
                  <Button size="xs" leftSection={<RestoreIcon />} onClick={() => recreate(l)}>Recreate DNS name</Button>
                </Group>
              </Group>
            ))}
          </Stack>
        </Alert>
      )}
      {dns.isPending ? <ListSkeleton /> : dns.isError ? <LoadError error={dns.error} onRetry={() => void dns.refetch()} /> : all.length === 0 ? (
        <EmptyState message="No DNS names yet." />
      ) : (
        <>
          <FilterBar
            search={search} onSearch={setSearch} placeholder="Search name, answer, MAC…"
            active={kind === "all" ? 0 : 1} onClear={() => setKind("all")} count={shownOf(shown.length, all.length)}
            sort={sort} onSort={setSort} sortOptions={columns.map((c) => ({ value: c.key as RewriteKey, label: c.label }))}
            filters={
              <Select
                w={{ base: "100%", sm: 220 }} aria-label="DNS name type" value={kind} allowDeselect={false}
                onChange={(v) => setKind((v as RewriteFilter | null) ?? "all")}
                data={[
                  { value: "all", label: "All names" }, { value: "linked", label: "Linked to a reservation" },
                  { value: "unlinked", label: "Not linked" }, { value: "disabled", label: "Disabled in AdGuard" },
                ]}
              />
            }
          />
          {shown.length === 0 ? <EmptyState message="No DNS names match." /> : (
            <DataList
              label="DNS names" rows={shown} rowKey={keyOf} rowName={(rw) => rw.domain} columns={columns} sort={sort} onSort={toggle} onOpen={setForm}
              actions={(rw) => [
                {
                  label: "Sync client", icon: SyncIcon, blocked: clientSyncBlocker(rw), loading: syncing === keyOf(rw),
                  hint: "Sync client: create or update the AdGuard client with this name and IP", onClick: () => void syncClient(rw),
                },
                { label: "Edit", icon: EditIcon, onClick: () => setForm(rw) },
                { label: "Delete", icon: DeleteIcon, danger: true, onClick: () => void remove(rw) },
              ]}
            />
          )}
        </>
      )}
      {form && (
        <FormModal title={form === "new" ? "Add DNS name" : "Edit DNS name"} onClose={() => setForm(null)}>
          <RewriteForm domain={domain} old={form === "new" ? undefined : form} onDone={() => setForm(null)} onCancel={() => setForm(null)} />
        </FormModal>
      )}
      {recreating && (
        <FormModal title="Recreate DNS name" onClose={() => setRecreating(null)}>
          <DnsNameForm target={recreating} domain={domain} onDone={() => setRecreating(null)} onCancel={() => setRecreating(null)} />
        </FormModal>
      )}
    </Stack>
  );
}
