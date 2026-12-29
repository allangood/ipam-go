import { useEffect, useState } from "react";
import { Alert, Badge, Code, Group, Loader, Pagination, Stack, Table, Text, Title, Tooltip } from "@mantine/core";
import { describeError } from "../api/client";
import { PAGE_SIZE, useChanges } from "../api/hooks";
import { formatTime } from "../lib/format";
import { clampPage, pageCount } from "../lib/pages";

export function ChangeLogPage() {
  const [page, setPage] = useState(1);
  const changes = useChanges(page);
  const total = changes.data?.total;
  const pages = total === undefined ? undefined : pageCount(total, PAGE_SIZE);

  useEffect(() => {
    if (pages !== undefined && page > pages) setPage(clampPage(page, pages));
  }, [pages, page]);

  if (changes.isPending) return <Loader />;
  if (changes.isError) return <Alert color="red">{describeError(changes.error)}</Alert>;
  return (
    <Stack>
      <Title order={3}>Change log</Title>
      {changes.data.changes.length === 0 ? (
        <Text c="dimmed">No changes yet.</Text>
      ) : (
        <Table.ScrollContainer minWidth={720} type="native">
          <Table striped>
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Time</Table.Th><Table.Th>Action</Table.Th><Table.Th>Target</Table.Th><Table.Th>Result</Table.Th><Table.Th>Message</Table.Th>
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
