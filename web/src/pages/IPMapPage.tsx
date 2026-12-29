import { useEffect, useState } from "react";
import { Alert, Anchor, Button, Chip, Group, Loader, Select, Stack, Text } from "@mantine/core";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router";
import { api, describeError } from "../api/client";
import { useIPMap, useSubnets } from "../api/hooks";
import type { ScanRun, Status } from "../api/types";
import { HostPanel } from "../components/HostPanel";
import { IPTable } from "../components/IPTable";
import { FilterCount, SearchInput } from "../components/TableTools";
import { formatTime } from "../lib/format";
import { notifyError, notifyOk } from "../lib/notify";
import { countByStatus, filterEntries, STATUSES, statusLabel } from "../lib/status";

export function IPMapPage({ domain }: { domain: string }) {
  const qc = useQueryClient();
  const subnets = useSubnets();
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const [statuses, setStatuses] = useState<string[]>([]);
  const [search, setSearch] = useState("");
  const [selectedIp, setSelectedIp] = useState<string | null>(null);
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

  if (subnets.isPending) return <Loader />;
  if (subnets.isError) return <Alert color="red">{describeError(subnets.error)}</Alert>;
  if (subnets.data.length === 0) {
    return (
      <Alert>
        No subnets yet. Add one, or import them from Kea, on the{" "}
        <Anchor component={Link} to="/subnets">Subnets</Anchor> page.
      </Alert>
    );
  }

  const m = map.data;
  const entries = m ? filterEntries(m.entries, statuses as Status[], search) : [];
  const counts = m ? countByStatus(m.entries) : null;
  const selected = m?.entries.find((e) => e.ip === selectedIp) ?? null;
  const last = m?.lastScan;

  return (
    <Stack>
      <Group justify="space-between">
        <Group wrap="nowrap" w={{ base: "100%", sm: "auto" }}>
          <Select
            w={{ base: "auto", sm: 300 }}
            flex={{ base: 1, sm: "none" }}
            miw={0}
            data={subnets.data.map((s) => ({ value: String(s.id), label: s.name ? `${s.name} (${s.cidr})` : s.cidr }))}
            value={selectedId !== null ? String(selectedId) : null}
            onChange={(v) => {
              if (v) {
                setSelectedId(Number(v));
                setSelectedIp(null);
              }
            }}
            allowDeselect={false}
          />
          <Button onClick={() => selectedId !== null && scan.mutate(selectedId)} loading={scan.isPending} style={{ flexShrink: 0 }}>
            Scan now
          </Button>
        </Group>
        <Text size="sm" c="dimmed">
          {last
            ? `Last scan ${formatTime(last.finishedAt ?? last.startedAt)}: ${last.error ? `failed (${last.error})` : `${last.aliveCount} answered`}`
            : "Never scanned"}
        </Text>
      </Group>
      {m?.keaError && <Alert color="orange" title="Kea data unavailable">{m.keaError}</Alert>}
      {m?.dnsError && <Alert color="orange" title="AdGuard data unavailable">{m.dnsError}</Alert>}
      {m?.truncated && <Alert color="blue">This subnet is larger than /22, so only addresses the app knows about are listed.</Alert>}
      <Group>
        <Chip.Group multiple value={statuses} onChange={setStatuses}>
          <Group gap="xs">
            {STATUSES.map((s) => (
              <Chip key={s} value={s} size="sm">
                {statusLabel[s]}
                {counts ? ` (${counts[s]})` : ""}
              </Chip>
            ))}
          </Group>
        </Chip.Group>
        <SearchInput placeholder="Search IP, MAC, name, note…" value={search} onChange={setSearch} />
        {m && <FilterCount shown={entries.length} total={m.entries.length} />}
      </Group>
      {map.isError ? (
        <Alert color="red">{describeError(map.error)}</Alert>
      ) : !m ? (
        <Loader />
      ) : (
        <IPTable entries={entries} onSelect={(e) => setSelectedIp(e.ip)} />
      )}
      {m && <HostPanel entry={selected} subnet={m.subnet} domain={domain} keaError={m.keaError} dnsError={m.dnsError} onClose={() => setSelectedIp(null)} />}
    </Stack>
  );
}
