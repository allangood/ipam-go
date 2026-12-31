import type { KeyboardEvent, MouseEvent, ReactNode } from "react";
import { Badge, Box, Group, Stack, Table, Text, Tooltip, UnstyledButton } from "@mantine/core";
import { useScreen } from "../lib/screen";
import type { Sort } from "../lib/table";
import { RowActionList, type RowActionItem } from "./RowAction";
import { SortTh } from "./TableTools";

export interface Column<T> {
  key: string;
  label: string;
  /** title: card heading. always: shown at every size. wide: dropped from tables on medium screens. */
  priority: "title" | "always" | "wide";
  /** Return null or "" when there is no value. */
  render: (row: T) => ReactNode;
  sortable?: boolean;
}

interface Props<T, K extends string> {
  label: string;
  rows: T[];
  rowKey: (row: T) => string;
  rowName: (row: T) => string;
  columns: Column<T>[];
  sort: Sort<K> | null;
  onSort: (key: K) => void;
  actions?: (row: T) => RowActionItem[];
  /** Why a row can't be changed, or null. */
  readOnly?: (row: T) => string | null;
  onOpen?: (row: T) => void;
  /** Content that takes the whole row, instead of the columns. */
  group?: (row: T) => ReactNode;
}

const isEmpty = (n: ReactNode) => n === null || n === undefined || n === "" || n === false;

/** False for a click on a button or switch of the row, or in a menu it opened, and after selecting text to copy it. */
function isRowClick(e: MouseEvent) {
  const target = e.target as Element;
  return e.currentTarget.contains(target) && !target.closest("button, a, input, label") && window.getSelection()?.type !== "Range";
}

export function DataList<T, K extends string>(props: Props<T, K>) {
  return useScreen() === "phone" ? <Cards {...props} /> : <DataTable {...props} />;
}

function Actions<T, K extends string>({ row, actions, readOnly, rowName }: Props<T, K> & { row: T }) {
  const reason = readOnly?.(row);
  if (reason) return <Group justify="flex-end"><Tooltip label={reason} multiline maw={300}><Badge color="gray">Read-only</Badge></Tooltip></Group>;
  return actions ? <RowActionList items={actions(row)} name={rowName(row)} /> : null;
}

function DataTable<T, K extends string>(props: Props<T, K>) {
  const { label, rows, rowKey, columns, sort, onSort, actions, onOpen, group } = props;
  const medium = useScreen() === "medium";
  const shown = columns.filter((c) => !(medium && c.priority === "wide"));
  const open = (row: T) => onOpen && {
    className: "openable",
    tabIndex: 0,
    onClick: (e: MouseEvent) => isRowClick(e) && onOpen(row),
    onKeyDown: (e: KeyboardEvent) => {
      if (e.target !== e.currentTarget || (e.key !== "Enter" && e.key !== " ")) return;
      e.preventDefault();
      onOpen(row);
    },
  };
  return (
    <Box className="surface" style={{ overflowX: "auto" }} data-list>
      <Table aria-label={label} highlightOnHover={!!onOpen} verticalSpacing="xs" horizontalSpacing="md">
        <Table.Thead>
          <Table.Tr>
            {shown.map((c) => c.sortable === false
              ? <Table.Th key={c.key}>{c.label}</Table.Th>
              : <SortTh key={c.key} k={c.key as K} sort={sort} onSort={onSort}>{c.label}</SortTh>)}
            {actions && <Table.Th w="1%" ta="right">Actions</Table.Th>}
          </Table.Tr>
        </Table.Thead>
        <Table.Tbody>
          {rows.map((row) => {
            const whole = group?.(row);
            if (whole) return <Table.Tr key={rowKey(row)}><Table.Td colSpan={shown.length + (actions ? 1 : 0)} p={0}>{whole}</Table.Td></Table.Tr>;
            return (
              <Table.Tr key={rowKey(row)} {...open(row)}>
                {shown.map((c) => {
                  const value = c.render(row);
                  return <Table.Td key={c.key} className="wrap">{isEmpty(value) ? "—" : value}</Table.Td>;
                })}
                {actions && <Table.Td><Actions {...props} row={row} /></Table.Td>}
              </Table.Tr>
            );
          })}
        </Table.Tbody>
      </Table>
    </Box>
  );
}

function Cards<T, K extends string>(props: Props<T, K>) {
  const { label, rows, rowKey, rowName, columns, readOnly, onOpen, group } = props;
  const title = columns.find((c) => c.priority === "title");
  const rest = columns.filter((c) => c !== title);
  const openCard = (row: T) => onOpen && ((e: MouseEvent) => {
    if (!isRowClick(e)) return;
    e.currentTarget.querySelector<HTMLElement>("[data-open]")?.focus({ preventScroll: true }); // focus returns here later
    onOpen(row);
  });
  return (
    <Stack component="ul" gap="xs" p={0} m={0} aria-label={label} style={{ listStyle: "none" }} data-list>
      {rows.map((row) => {
        const whole = group?.(row);
        if (whole) return <li key={rowKey(row)} className="surface">{whole}</li>;
        const reason = readOnly?.(row);
        const body = (
          <Stack gap={6} flex={1} className="wrap">
            {onOpen ? (
              // The button is for the keyboard and screen readers. A tap anywhere on the card does the same.
              <UnstyledButton data-open mih={44} my={-10} fw={600} className="wrap" aria-label={`Open ${rowName(row)}`} onClick={() => onOpen(row)}>{title?.render(row)}</UnstyledButton>
            ) : (
              <Text component="div" fw={600} className="wrap">{title?.render(row)}</Text>
            )}
            {rest.map((c) => {
              const value = c.render(row);
              return isEmpty(value) ? null : (
                <Group key={c.key} gap="xs" wrap="nowrap" align="baseline">
                  <Text size="sm" c="dimmed" w={92} style={{ flexShrink: 0 }}>{c.label}</Text>
                  <Text component="div" size="sm" className="wrap">{value}</Text>
                </Group>
              );
            })}
            {reason && <Text size="sm" c="dimmed">{reason}</Text>}
          </Stack>
        );
        return (
          <Group key={rowKey(row)} component="li" className={onOpen ? "surface openable" : "surface"} p="sm" gap="xs" wrap="nowrap" align="flex-start" onClick={openCard(row)}>
            {body}
            <Actions {...props} row={row} />
          </Group>
        );
      })}
    </Stack>
  );
}
