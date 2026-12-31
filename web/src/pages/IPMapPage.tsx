import { useEffect, useState } from "react";
import { Alert, Button, Chip, Group, Select, Stack, Text } from "@mantine/core";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router";
import { api } from "../api/client";
import { useIPMap, useSubnets } from "../api/hooks";
import type { ScanRun, Status } from "../api/types";
import { FilterBar, shownOf } from "../components/FilterBar";
import { HostPanel } from "../components/HostPanel";
import { CollapseIcon, ExpandIcon, ScanIcon } from "../components/icons";
import { ipColumns, IPTable, type IPKey } from "../components/IPTable";
import { EmptyState, ListSkeleton, LoadError, PageHeader } from "../components/PageParts";
import { useSort } from "../components/TableTools";
import { formatTime } from "../lib/format";
import { splitFree } from "../lib/freeRuns";
import { notifyError, notifyOk } from "../lib/notify";
import { countByStatus, STATUSES, statusLabel } from "../lib/status";

export function IPMapPage({ domain }: { domain: string }) {
  const qc = useQueryClient();
  const subnets = useSubnets();
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const [statuses, setStatuses] = useState<string[]>([]);
  const [search, setSearch] = useState("");
  const [selectedIp, setSelectedIp] = useState<string | null>(null);
  const [showFree, setShowFree] = useState(false);
  const { sort, setSort, toggle } = useSort<IPKey>({ key: "ip", dir: "asc" });
  const map = useIPMap(selectedId);

  useEffect(() => {
    if (selectedId === null && subnets.data && subnets.data.length > 0) setSelectedId(subnets.data[0].id);
  }, [subnets.data, selectedId]);

  const scan = useMutation({
    mutationFn: (id: number) => api<ScanRun>("POST", `/subnets/${id}/scan`),
    onSuccess: (run) => {
      void qc.invalidateQueries();
      notifyOk(`Scan finished: ${run.aliveCount} addresses answered`);
    },
    onError: (e) => notifyError(e, "Scan failed"),
  });

  if (subnets.isPending) return <ListSkeleton />;
  if (subnets.isError) return <LoadError error={subnets.error} onRetry={() => void subnets.refetch()} />;
  if (subnets.data.length === 0) {
    return (
      <Stack>
        <PageHeader title="IP Map" />
        <EmptyState message="No subnets yet. Add one, or import them from Kea."><Button component={Link} to="/subnets">Go to Subnets</Button></EmptyState>
      </Stack>
    );
  }

  const m = map.data;
  const { known, free } = splitFree(m?.entries ?? [], statuses as Status[], search);
  const knownTotal = splitFree(m?.entries ?? [], [], "").known.length;
  const entries = showFree ? [...known, ...free] : known; // IPTable sorts them
  const freeButton = (free.length > 0 || showFree) && (
    <Button
      variant="default" leftSection={showFree ? <CollapseIcon /> : <ExpandIcon />}
      onClick={() => setShowFree((v) => !v)}
    >
      {showFree ? "Hide free" : `Show free (${free.length})`}
    </Button>
  );
  const counts = m ? countByStatus(m.entries) : null;
  const selected = m?.entries.find((e) => e.ip === selectedIp) ?? null;
  const last = m?.lastScan;

  return (
    <Stack>
      <PageHeader title="IP Map">
        <Button leftSection={<ScanIcon />} onClick={() => selectedId !== null && scan.mutate(selectedId)} loading={scan.isPending}>Scan now</Button>
      </PageHeader>
      <Group gap="sm">
        <Select
          aria-label="Subnet" w={{ base: "100%", sm: 320 }} allowDeselect={false}
          data={subnets.data.map((s) => ({ value: String(s.id), label: s.name ? `${s.name} (${s.cidr})` : s.cidr }))}
          value={selectedId !== null ? String(selectedId) : null}
          onChange={(v) => { if (v) { setSelectedId(Number(v)); setSelectedIp(null); } }}
        />
        <Text size="sm" c="dimmed">
          {last ? `Last scan ${formatTime(last.finishedAt ?? last.startedAt)}: ${last.error ? `failed (${last.error})` : `${last.aliveCount} answered`}` : "Never scanned"}
        </Text>
      </Group>
      {m?.keaError && <Alert color="orange" title="Kea data unavailable">{m.keaError}</Alert>}
      {m?.dnsError && <Alert color="orange" title="AdGuard data unavailable">{m.dnsError}</Alert>}
      {m?.truncated && <Alert color="blue">This subnet is larger than /22, so only addresses the app knows about are listed.</Alert>}
      <FilterBar
        search={search} onSearch={setSearch} placeholder="Search IP, MAC, name, note…"
        active={statuses.length} onClear={() => setStatuses([])} count={m ? shownOf(known.length, knownTotal) : null}
        sort={sort} onSort={setSort} sortOptions={ipColumns.map((c) => ({ value: c.key as IPKey, label: c.label }))}
        filters={
          <Chip.Group multiple value={statuses} onChange={setStatuses}>
            <Group gap="xs">
              {STATUSES.filter((s) => s !== "free").map((s) => <Chip key={s} value={s} size="sm">{statusLabel[s]}{counts ? ` (${counts[s]})` : ""}</Chip>)}
            </Group>
          </Chip.Group>
        }
      />
      {map.isError ? <LoadError error={map.error} onRetry={() => void map.refetch()} /> : !m ? <ListSkeleton /> : entries.length === 0 && free.length > 0 ? (
        <EmptyState message={statuses.length ? "No addresses in use match these filters." : search.trim() ? "Only free addresses match, and they are hidden." : "No addresses in use yet."}>{freeButton}</EmptyState>
      ) : (
        <>
          {freeButton && <Group>{freeButton}</Group>}
          <IPTable key={m.subnet.id} entries={entries} searching={search.trim() !== ""} sort={sort} onSort={toggle} onSelect={(e) => setSelectedIp(e.ip)} />
        </>
      )}
      {m && <HostPanel entry={selected} subnet={m.subnet} domain={domain} keaError={m.keaError} dnsError={m.dnsError} onClose={() => setSelectedIp(null)} />}
    </Stack>
  );
}
