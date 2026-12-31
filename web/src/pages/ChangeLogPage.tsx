import { useEffect, useState } from "react";
import { Alert, Badge, Code, Group, Modal, Pagination, Select, Stack, Text } from "@mantine/core";
import { useDebouncedValue } from "@mantine/hooks";
import { PAGE_SIZE, useChanges } from "../api/hooks";
import type { Change } from "../api/types";
import { DataList, type Column } from "../components/DataList";
import { FilterBar } from "../components/FilterBar";
import { EmptyState, ListSkeleton, LoadError, PageHeader } from "../components/PageParts";
import { ReturnFocus } from "../components/ReturnFocus";
import { formatTime } from "../lib/format";
import { clampPage, pageCount, type ChangeFilter, type ChangeSortKey } from "../lib/pages";
import { useScreen } from "../lib/screen";
import { nextSort } from "../lib/table";

const resultBadge = (c: Change) => <Badge color={c.result === "ok" ? "teal" : "red"}>{c.result === "ok" ? "OK" : "Error"}</Badge>;

const columns: Column<Change>[] = [
  { key: "action", label: "Action", priority: "title", render: (c) => <span className="nowrap">{c.action}</span> },
  { key: "time", label: "Time", priority: "always", render: (c) => formatTime(c.time) },
  { key: "target", label: "Target", priority: "always", render: (c) => c.target },
  { key: "result", label: "Result", priority: "always", render: resultBadge },
  { key: "message", label: "Message", priority: "wide", sortable: false, render: (c) => c.message },
];

export function ChangeLogPage() {
  const phone = useScreen() === "phone";
  const [open, setOpen] = useState<Change | null>(null);
  const [page, setPage] = useState(1);
  const [search, setSearch] = useState("");
  const [debounced] = useDebouncedValue(search, 300);
  const [result, setResult] = useState<ChangeFilter["result"]>("");
  const [sort, setSort] = useState<{ key: ChangeSortKey; dir: "asc" | "desc" }>({ key: "time", dir: "desc" });
  const filter: ChangeFilter = { search: debounced.trim(), result, sort: sort.key, dir: sort.dir };
  const changes = useChanges(page, filter);
  const total = changes.data?.total;
  const pages = total === undefined ? undefined : pageCount(total, PAGE_SIZE);
  const filtered = filter.search !== "" || result !== "";

  useEffect(() => {
    if (pages !== undefined && page > pages) setPage(clampPage(page, pages));
  }, [pages, page]);
  // A new search starts again from the first page.
  useEffect(() => setPage(1), [filter.search]);

  const toggle = (key: ChangeSortKey) => {
    setSort((s) => nextSort(s, key));
    setPage(1);
  };

  return (
    <Stack>
      <PageHeader title="Change log" />
      <FilterBar
        search={search} onSearch={setSearch} placeholder="Search action, target, message, details…"
        active={result ? 1 : 0} onClear={() => { setResult(""); setPage(1); }} count={filtered && changes.data ? `${changes.data.total} matching` : null}
        sort={sort} onSort={(s) => { setSort(s); setPage(1); }}
        sortOptions={columns.filter((c) => c.sortable !== false).map((c) => ({ value: c.key as ChangeSortKey, label: c.label }))}
        filters={
          <Select
            w={{ base: "100%", sm: 160 }} aria-label="Result" value={result || "all"} allowDeselect={false}
            data={[{ value: "all", label: "All results" }, { value: "ok", label: "OK" }, { value: "error", label: "Errors" }]}
            onChange={(v) => { setResult(v === "ok" || v === "error" ? v : ""); setPage(1); }}
          />
        }
      />
      {changes.isPending ? <ListSkeleton /> : changes.isError ? <LoadError error={changes.error} onRetry={() => void changes.refetch()} /> : changes.data.changes.length === 0 ? (
        <EmptyState message={filtered ? "No changes match." : "No changes yet."} />
      ) : (
        <DataList label="Changes" rows={changes.data.changes} rowKey={(c) => String(c.id)} rowName={(c) => `${c.action} ${c.target}`} columns={columns} sort={sort} onSort={toggle} onOpen={setOpen} />
      )}
      {(pages ?? 1) > 1 && <Group justify="center"><Pagination total={pages!} value={page} onChange={setPage} siblings={phone ? 0 : 1} getControlProps={(c) => ({ "aria-label": `${c} page` })} /></Group>}
      {open && (
        <>
          <ReturnFocus />
          <Modal opened onClose={() => setOpen(null)} title={<Text fw={650}>{open.action}</Text>} size="lg" fullScreen={phone} closeButtonProps={{ "aria-label": "Close" }}>
            <Stack gap="sm">
              <Text size="sm" className="wrap">{open.target}</Text>
              <Group gap="xs">{resultBadge(open)}<Text size="sm" c="dimmed">{formatTime(open.time)}</Text></Group>
              {open.message && <Alert color={open.result === "ok" ? "gray" : "red"}><span className="wrap">{open.message}</span></Alert>}
              <Code block style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{JSON.stringify(open.details, null, 2)}</Code>
            </Stack>
          </Modal>
        </>
      )}
    </Stack>
  );
}
