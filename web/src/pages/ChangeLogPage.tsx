import { useEffect, useState } from "react";
import { Alert, Badge, Code, Group, Loader, Pagination, Select, Stack, Table, Text, Title, Tooltip } from "@mantine/core";
import { useDebouncedValue } from "@mantine/hooks";
import { describeError } from "../api/client";
import { PAGE_SIZE, useChanges } from "../api/hooks";
import { SearchInput, SortTh } from "../components/TableTools";
import { formatTime } from "../lib/format";
import { clampPage, pageCount, type ChangeFilter, type ChangeSortKey } from "../lib/pages";
import { nextSort } from "../lib/table";

export function ChangeLogPage() {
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

  if (changes.isPending) return <Loader />;
  if (changes.isError) return <Alert color="red">{describeError(changes.error)}</Alert>;
  return (
    <Stack>
      <Title order={3}>Change log</Title>
      <Group>
        <SearchInput placeholder="Search action, target, message, details…" value={search} onChange={setSearch} />
        <Select
          w={{ base: "100%", xs: 160 }}
          aria-label="Result"
          data={[
            { value: "all", label: "All results" },
            { value: "ok", label: "OK" },
            { value: "error", label: "Errors" },
          ]}
          value={result || "all"}
          onChange={(v) => {
            setResult(v === "ok" || v === "error" ? v : "");
            setPage(1);
          }}
          allowDeselect={false}
        />
        {filtered && <Text size="sm" c="dimmed">{changes.data.total} matching</Text>}
        {changes.isFetching && <Loader size="xs" />}
      </Group>
      {changes.data.changes.length === 0 ? (
        <Text c="dimmed">{filtered ? "No changes match." : "No changes yet."}</Text>
      ) : (
        <Table.ScrollContainer minWidth={720} type="native">
          <Table striped>
            <Table.Thead>
              <Table.Tr>
                <SortTh k="time" sort={sort} onSort={toggle}>Time</SortTh>
                <SortTh k="action" sort={sort} onSort={toggle}>Action</SortTh>
                <SortTh k="target" sort={sort} onSort={toggle}>Target</SortTh>
                <SortTh k="result" sort={sort} onSort={toggle}>Result</SortTh>
                <Table.Th>Message</Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {changes.data.changes.map((c) => (
                <Table.Tr key={c.id}>
                  <Table.Td>{formatTime(c.time)}</Table.Td>
                  <Table.Td>
                    <Tooltip label={<Code block>{JSON.stringify(c.details, null, 2)}</Code>} multiline maw={480}>
                      <Text size="sm" style={{ cursor: "help" }}>{c.action}</Text>
                    </Tooltip>
                  </Table.Td>
                  <Table.Td>{c.target}</Table.Td>
                  <Table.Td>
                    <Badge color={c.result === "ok" ? "teal" : "red"} variant="light">{c.result}</Badge>
                  </Table.Td>
                  <Table.Td>{c.message}</Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      <Group justify="center">
        <Pagination total={pages ?? 1} value={page} onChange={setPage} />
      </Group>
    </Stack>
  );
}
