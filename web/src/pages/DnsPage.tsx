import { useState } from "react";
import { Alert, Badge, Button, Code, Group, Loader, Modal, Select, Stack, Table, Text, Title, Tooltip } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import { useDNS } from "../api/hooks";
import type { ClientSyncResult, DNSLink, RewriteView } from "../api/types";
import { RewriteForm } from "../components/RewriteForm";
import { FilterCount, SearchInput, SortTh, useSort } from "../components/TableTools";
import { clientSyncBlocker } from "../lib/dns";
import { filterRewrites, rewriteSort, type RewriteFilter, type RewriteKey } from "../lib/filters";
import { notifyError, notifyOk } from "../lib/notify";
import { sortRows } from "../lib/table";

export function DnsPage({ domain }: { domain: string }) {
  const qc = useQueryClient();
  const dns = useDNS();
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<RewriteView | null>(null);
  const [search, setSearch] = useState("");
  const [kind, setKind] = useState<RewriteFilter>("all");
  const { sort, toggle } = useSort<RewriteKey>({ key: "domain", dir: "asc" });

  async function run(action: () => Promise<unknown>, done: string, failed: string) {
    try {
      await action();
      await qc.invalidateQueries();
      notifyOk(done);
    } catch (e) {
      notifyError(e, failed);
    }
  }

  function remove(rw: RewriteView) {
    const msg = rw.link
      ? `${rw.domain} belongs to the reservation for ${rw.link.hwAddress}. Delete it anyway?`
      : `Delete ${rw.domain} → ${rw.answer}?`;
    if (!window.confirm(msg)) return;
    void run(() => api("DELETE", "/dns", { domain: rw.domain, answer: rw.answer }), "DNS name deleted", "Delete failed");
  }

  const recreate = (l: DNSLink) =>
    run(
      () => api("POST", `/reservations/${l.keaSubnetId}/${encodeURIComponent(l.hwAddress)}/dns`, { dnsName: l.dnsName }),
      `${l.dnsName} recreated`,
      "Recreating failed",
    );
  async function syncClient(rw: RewriteView) {
    try {
      const r = await api<ClientSyncResult>("POST", "/dns/client", { domain: rw.domain, answer: rw.answer });
      notifyOk(
        r.action === "created" ? `AdGuard client ${r.name} created`
        : r.action === "updated" ? `AdGuard client ${r.name} updated`
        : `AdGuard client ${r.name} is already in sync`,
      );
    } catch (e) {
      notifyError(e, "Syncing the AdGuard client failed");
    }
  }

  const forget = (l: DNSLink) => run(() => api("DELETE", `/dns/links/${l.id}`), "Link forgotten", "Forgetting failed");

  if (dns.isPending) return <Loader />;
  if (dns.isError) return <Alert color="red">{describeError(dns.error)}</Alert>;
  const all = dns.data.rewrites;
  const shown = sortRows(filterRewrites(all, search, kind), sort, rewriteSort);
  return (
    <Stack>
      <Group justify="space-between">
        <Title order={3}>DNS names (AdGuard rewrites)</Title>
        <Button onClick={() => setAdding(true)}>Add DNS name</Button>
      </Group>
      {dns.data.brokenLinks.length > 0 && (
        <Alert color="orange" title="Linked names missing in AdGuard">
          <Stack gap="xs">
            {dns.data.brokenLinks.map((l) => (
              <Group key={l.id} justify="space-between">
                <Text size="sm">
                  {l.dnsName} → {l.ip} (reservation {l.hwAddress}, subnet {l.keaSubnetId})
                </Text>
                <Group gap="xs">
                  <Button size="xs" onClick={() => recreate(l)}>Recreate</Button>
                  <Button size="xs" variant="default" onClick={() => forget(l)}>Forget</Button>
                </Group>
              </Group>
            ))}
          </Stack>
        </Alert>
      )}
      <Group>
        <SearchInput placeholder="Search name, answer, MAC…" value={search} onChange={setSearch} />
        <Select
          w={{ base: "100%", xs: 200 }}
          aria-label="DNS name type"
          data={[
            { value: "all", label: "All names" },
            { value: "linked", label: "Linked to a reservation" },
            { value: "unlinked", label: "Not linked" },
            { value: "disabled", label: "Disabled in AdGuard" },
          ]}
          value={kind}
          onChange={(v) => setKind((v as RewriteFilter | null) ?? "all")}
          allowDeselect={false}
        />
        <FilterCount shown={shown.length} total={all.length} />
      </Group>
      {shown.length === 0 ? (
        <Text c="dimmed">{all.length === 0 ? "No DNS names yet." : "No DNS names match."}</Text>
      ) : (
        <Table.ScrollContainer minWidth={680} type="native">
          <Table striped highlightOnHover>
            <Table.Thead>
              <Table.Tr>
                <SortTh k="domain" sort={sort} onSort={toggle}>Domain</SortTh>
                <SortTh k="answer" sort={sort} onSort={toggle}>Answer</SortTh>
                <SortTh k="link" sort={sort} onSort={toggle}>Linked to</SortTh>
                <Table.Th />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {shown.map((rw) => (
                <Table.Tr key={`${rw.domain}|${rw.answer}`}>
                  <Table.Td>
                    <Group gap="xs">
                      {rw.domain}
                      {rw.enabled === false && <Badge color="gray" variant="light">disabled in AdGuard</Badge>}
                    </Group>
                  </Table.Td>
                  <Table.Td><Code>{rw.answer}</Code></Table.Td>
                  <Table.Td>
                    {rw.link ? (
                      <Tooltip label={`Kea subnet ${rw.link.keaSubnetId}`}>
                        <Badge variant="light">reservation {rw.link.hwAddress}</Badge>
                      </Tooltip>
                    ) : (
                      "—"
                    )}
                  </Table.Td>
                  <Table.Td>
                    <Group gap="xs" justify="flex-end" wrap="nowrap">
                      <SyncClientButton rw={rw} onSync={syncClient} />
                      <Button size="xs" variant="default" onClick={() => setEditing(rw)}>Edit</Button>
                      <Button size="xs" color="red" variant="light" onClick={() => remove(rw)}>Delete</Button>
                    </Group>
                  </Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      <Modal opened={adding} onClose={() => setAdding(false)} title="Add DNS name">
        <RewriteForm domain={domain} onDone={() => setAdding(false)} onCancel={() => setAdding(false)} />
      </Modal>
      <Modal opened={editing !== null} onClose={() => setEditing(null)} title="Edit DNS name">
        {editing && <RewriteForm domain={domain} old={editing} onDone={() => setEditing(null)} onCancel={() => setEditing(null)} />}
      </Modal>
    </Stack>
  );
}

function SyncClientButton({ rw, onSync }: { rw: RewriteView; onSync: (rw: RewriteView) => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const blocker = clientSyncBlocker(rw);
  const button = (
    <Button
      size="xs"
      variant="default"
      disabled={blocker !== null}
      loading={busy}
      onClick={async () => {
        setBusy(true);
        await onSync(rw);
        setBusy(false);
      }}
    >
      Sync client
    </Button>
  );
  if (blocker) {
    return <Tooltip label={blocker}><span>{button}</span></Tooltip>;
  }
  return <Tooltip label="Create or update the AdGuard client with this name and IP">{button}</Tooltip>;
}
