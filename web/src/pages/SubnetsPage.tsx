import { useState } from "react";
import { Button, Select, Stack, Switch } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api } from "../api/client";
import { useSubnets } from "../api/hooks";
import type { Subnet } from "../api/types";
import { DataList, type Column } from "../components/DataList";
import { FilterBar, shownOf } from "../components/FilterBar";
import { FormModal } from "../components/FormModal";
import { AddIcon, DeleteIcon, EditIcon, ImportIcon, SettingsIcon } from "../components/icons";
import { EmptyState, ListSkeleton, LoadError, PageHeader } from "../components/PageParts";
import { SubnetForm } from "../components/SubnetForm";
import { SubnetSettingsModal } from "../components/SubnetSettingsModal";
import { useSort } from "../components/TableTools";
import { confirmAction } from "../lib/confirm";
import { filterSubnets, subnetSort, type SubnetFilter, type SubnetKey } from "../lib/filters";
import { notifyError, notifyOk } from "../lib/notify";
import { sortRows } from "../lib/table";

export function SubnetsPage() {
  const qc = useQueryClient();
  const subnets = useSubnets();
  const [form, setForm] = useState<Subnet | "new" | null>(null);
  const [settingsFor, setSettingsFor] = useState<number | null>(null);
  const [importing, setImporting] = useState(false);
  const [search, setSearch] = useState("");
  const [kind, setKind] = useState<SubnetFilter>("all");
  const { sort, setSort, toggle } = useSort<SubnetKey>({ key: "cidr", dir: "asc" });

  async function run(action: () => Promise<unknown>, done: string, failed: string) {
    try {
      await action();
      await qc.invalidateQueries();
      notifyOk(done);
    } catch (e) {
      notifyError(e, failed);
    }
  }
  async function importKea() {
    setImporting(true);
    await run(() => api("POST", "/subnets/import-kea"), "Imported subnets from Kea", "Import failed");
    setImporting(false);
  }
  const setScan = (s: Subnet, scanEnabled: boolean) =>
    run(() => api("PUT", `/subnets/${s.id}`, { name: s.name, keaSubnetId: s.keaSubnetId, scanEnabled }), "Subnet updated", "Update failed");
  async function remove(s: Subnet) {
    const ok = await confirmAction({
      title: `Delete ${s.cidr}?`,
      message: "Its scan history and notes are deleted from this app. Kea and AdGuard are not changed.",
      action: "Delete subnet", danger: true,
    });
    if (ok) await run(() => api("DELETE", `/subnets/${s.id}`), "Subnet deleted", "Delete failed");
  }

  const columns: Column<Subnet>[] = [
    { key: "cidr", label: "CIDR", priority: "title", render: (s) => <span className="mono">{s.cidr}</span> },
    { key: "name", label: "Name", priority: "always", render: (s) => s.name },
    { key: "kea", label: "Kea subnet", priority: "always", render: (s) => s.keaSubnetId },
    { key: "scan", label: "Scan", priority: "always", render: (s) => <Switch aria-label={`Scan ${s.cidr}`} checked={s.scanEnabled} onChange={(e) => void setScan(s, e.currentTarget.checked)} /> },
  ];
  const buttons = (
    <>
      <Button variant="default" leftSection={<ImportIcon />} loading={importing} onClick={() => void importKea()}>Import from Kea</Button>
      <Button leftSection={<AddIcon />} onClick={() => setForm("new")}>Add subnet</Button>
    </>
  );
  const all = subnets.data ?? [];
  const shown = sortRows(filterSubnets(all, search, kind), sort, subnetSort);
  return (
    <Stack>
      <PageHeader title="Subnets">{all.length > 0 && buttons}</PageHeader>
      {subnets.isPending ? <ListSkeleton /> : subnets.isError ? <LoadError error={subnets.error} onRetry={() => void subnets.refetch()} /> : all.length === 0 ? (
        <EmptyState message="No subnets yet. Add one, or import them from Kea.">{buttons}</EmptyState>
      ) : (
        <>
          <FilterBar
            search={search} onSearch={setSearch} placeholder="Search CIDR, name, Kea id…"
            active={kind === "all" ? 0 : 1} onClear={() => setKind("all")} count={shownOf(shown.length, all.length)}
            sort={sort} onSort={setSort} sortOptions={columns.map((c) => ({ value: c.key as SubnetKey, label: c.label }))}
            filters={
              <Select
                w={{ base: "100%", sm: 200 }} aria-label="Subnet type" value={kind} allowDeselect={false}
                onChange={(v) => setKind((v as SubnetFilter | null) ?? "all")}
                data={[
                  { value: "all", label: "All subnets" }, { value: "scanned", label: "Scanned" },
                  { value: "notScanned", label: "Not scanned" }, { value: "noKea", label: "No Kea subnet" },
                ]}
              />
            }
          />
          {shown.length === 0 ? <EmptyState message="No subnets match." /> : (
            <DataList
              label="Subnets" rows={shown} rowKey={(s) => String(s.id)} rowName={(s) => s.cidr} columns={columns} sort={sort} onSort={toggle}
              actions={(s) => [
                ...(s.keaSubnetId !== null ? [{ label: "DHCP settings", icon: SettingsIcon, onClick: () => setSettingsFor(s.keaSubnetId) }] : []),
                { label: "Edit", icon: EditIcon, onClick: () => setForm(s) },
                { label: "Delete", icon: DeleteIcon, danger: true, onClick: () => void remove(s) },
              ]}
            />
          )}
        </>
      )}
      {form && (
        <FormModal title={form === "new" ? "Add subnet" : "Edit subnet"} onClose={() => setForm(null)}>
          <SubnetForm subnet={form === "new" ? undefined : form} onDone={() => setForm(null)} onCancel={() => setForm(null)} />
        </FormModal>
      )}
      {settingsFor !== null && <SubnetSettingsModal keaSubnetId={settingsFor} onClose={() => setSettingsFor(null)} />}
    </Stack>
  );
}
