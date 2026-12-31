import { useState, type FormEvent } from "react";
import { Alert, Button, Code, Group, Loader, Paper, Select, Stack, Switch, Table, Text, TextInput, Title } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import { useKeaSubnets, useSubnets } from "../api/hooks";
import type { Subnet } from "../api/types";
import { DeleteIcon, EditIcon, SettingsIcon } from "../components/icons";
import { ActionsTh, RowAction, RowActions } from "../components/RowAction";
import { SubnetSettingsModal } from "../components/SubnetSettingsModal";
import { FilterCount, SearchInput, SortTh, useSort } from "../components/TableTools";
import { filterSubnets, subnetSort, type SubnetFilter, type SubnetKey } from "../lib/filters";
import { notifyError, notifyOk } from "../lib/notify";
import { sortRows } from "../lib/table";

export function SubnetsPage() {
  const qc = useQueryClient();
  const subnets = useSubnets();
  const keaSubnets = useKeaSubnets();
  const [cidr, setCidr] = useState("");
  const [name, setName] = useState("");
  const [keaId, setKeaId] = useState<string | null>(null);
  const [scan, setScan] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [search, setSearch] = useState("");
  const [settingsFor, setSettingsFor] = useState<number | null>(null);
  const [kind, setKind] = useState<SubnetFilter>("all");
  const { sort, toggle } = useSort<SubnetKey>({ key: "cidr", dir: "asc" });

  async function run(action: () => Promise<unknown>, done: string, failed: string) {
    try {
      await action();
      await qc.invalidateQueries();
      notifyOk(done);
      return true;
    } catch (e) {
      notifyError(e, failed);
      return false;
    }
  }

  async function add(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      await api("POST", "/subnets", { cidr, name, keaSubnetId: keaId ? Number(keaId) : null, scanEnabled: scan });
      await qc.invalidateQueries();
      notifyOk(`Subnet ${cidr} added`);
      setCidr("");
      setName("");
      setKeaId(null);
    } catch (err) {
      setError(describeError(err));
    } finally {
      setBusy(false);
    }
  }

  const update = (s: Subnet, change: Partial<Pick<Subnet, "name" | "scanEnabled">>) =>
    run(
      () => api("PUT", `/subnets/${s.id}`, { name: s.name, keaSubnetId: s.keaSubnetId, scanEnabled: s.scanEnabled, ...change }),
      "Subnet updated",
      "Update failed",
    );

  function rename(s: Subnet) {
    const n = window.prompt("Name for this subnet", s.name);
    if (n !== null) void update(s, { name: n.trim() });
  }

  function remove(s: Subnet) {
    if (!window.confirm(`Remove ${s.cidr} from the app? Its scan history and notes are deleted. Kea and AdGuard are not changed.`)) return;
    void run(() => api("DELETE", `/subnets/${s.id}`), "Subnet removed", "Remove failed");
  }

  if (subnets.isPending) return <Loader />;
  if (subnets.isError) return <Alert color="red">{describeError(subnets.error)}</Alert>;
  const shown = sortRows(filterSubnets(subnets.data, search, kind), sort, subnetSort);
  return (
    <Stack>
      <Group justify="space-between">
        <Title order={3}>Subnets</Title>
        <Button variant="light" onClick={() => run(() => api("POST", "/subnets/import-kea"), "Imported subnets from Kea", "Import failed")}>
          Import from Kea
        </Button>
      </Group>
      {subnets.data.length > 0 && (
        <Group>
          <SearchInput placeholder="Search CIDR, name, Kea id…" value={search} onChange={setSearch} />
          <Select
            w={{ base: "100%", xs: 200 }}
            aria-label="Subnet type"
            data={[
              { value: "all", label: "All subnets" },
              { value: "scanned", label: "Scanned" },
              { value: "notScanned", label: "Not scanned" },
              { value: "noKea", label: "No Kea subnet" },
            ]}
            value={kind}
            onChange={(v) => setKind((v as SubnetFilter | null) ?? "all")}
            allowDeselect={false}
          />
          <FilterCount shown={shown.length} total={subnets.data.length} />
        </Group>
      )}
      {shown.length === 0 ? (
        <Text c="dimmed">{subnets.data.length === 0 ? "No subnets yet. Add one below or import them from Kea." : "No subnets match."}</Text>
      ) : (
        <Table.ScrollContainer minWidth={680} type="native">
          <Table striped>
            <Table.Thead>
              <Table.Tr>
                <SortTh k="cidr" sort={sort} onSort={toggle}>CIDR</SortTh>
                <SortTh k="name" sort={sort} onSort={toggle}>Name</SortTh>
                <SortTh k="kea" sort={sort} onSort={toggle}>Kea subnet</SortTh>
                <SortTh k="scan" sort={sort} onSort={toggle}>Scan</SortTh>
                <ActionsTh />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {shown.map((s) => (
                <Table.Tr key={s.id}>
                  <Table.Td><Code>{s.cidr}</Code></Table.Td>
                  <Table.Td>{s.name || "—"}</Table.Td>
                  <Table.Td>{s.keaSubnetId ?? "—"}</Table.Td>
                  <Table.Td>
                    <Switch checked={s.scanEnabled} onChange={(e) => void update(s, { scanEnabled: e.currentTarget.checked })} />
                  </Table.Td>
                  <Table.Td>
                    <RowActions>
                      {s.keaSubnetId !== null && (
                        <RowAction label="DHCP settings" icon={SettingsIcon} onClick={() => setSettingsFor(s.keaSubnetId)} />
                      )}
                      <RowAction label="Rename" icon={EditIcon} onClick={() => rename(s)} />
                      <RowAction label="Remove" icon={DeleteIcon} color="red" onClick={() => remove(s)} />
                    </RowActions>
                  </Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      <Paper withBorder p="md" maw={480}>
        <form onSubmit={add}>
          <Stack>
            <Title order={5}>Add a subnet</Title>
            <TextInput label="CIDR" placeholder="192.168.1.0/24" value={cidr} onChange={(e) => setCidr(e.currentTarget.value)} required />
            <TextInput label="Name" value={name} onChange={(e) => setName(e.currentTarget.value)} />
            <Select
              label="Kea subnet"
              description={keaSubnets.isError ? "Kea is unreachable" : "Needed to show and make reservations"}
              data={(keaSubnets.data ?? []).map((k) => ({ value: String(k.id), label: `${k.cidr} (id ${k.id})` }))}
              value={keaId}
              onChange={setKeaId}
              disabled={keaSubnets.isError}
              clearable
            />
            <Switch label="Scan this subnet (up to /22)" checked={scan} onChange={(e) => setScan(e.currentTarget.checked)} />
            {error && <Alert color="red">{error}</Alert>}
            <Button type="submit" loading={busy}>Add subnet</Button>
          </Stack>
        </form>
      </Paper>
      {settingsFor !== null && <SubnetSettingsModal keaSubnetId={settingsFor} onClose={() => setSettingsFor(null)} />}
    </Stack>
  );
}
