import { useState, type ReactNode } from "react";
import { CloseButton, Group, Table, Text, TextInput, UnstyledButton } from "@mantine/core";
import { nextSort, type Sort } from "../lib/table";
import { SearchIcon, SortAscIcon, SortDescIcon, SortIcon } from "./icons";

/** Sort state for one table. Pass null to start in the order the server sent. */
export function useSort<K extends string>(initial: Sort<K> | null) {
  const [sort, setSort] = useState<Sort<K> | null>(initial);
  return { sort, setSort, toggle: (key: K) => setSort((s) => nextSort(s, key)) };
}

/** A column header that sorts the table when clicked. */
export function SortTh<K extends string>({ k, sort, onSort, children }: {
  k: K; sort: Sort<K> | null; onSort: (key: K) => void; children: ReactNode;
}) {
  const active = sort?.key === k;
  return (
    <Table.Th aria-sort={active ? (sort.dir === "asc" ? "ascending" : "descending") : "none"}>
      <UnstyledButton onClick={() => onSort(k)} fw={700} fz="sm">
        <Group gap={4} wrap="nowrap">
          {children}
          <Text span c={active ? undefined : "dimmed"} lh={0} aria-hidden>
            {active ? (sort.dir === "asc" ? <SortAscIcon size={16} /> : <SortDescIcon size={16} />) : <SortIcon size={16} />}
          </Text>
        </Group>
      </UnstyledButton>
    </Table.Th>
  );
}

export function SearchInput({ value, onChange, placeholder }: { value: string; onChange: (v: string) => void; placeholder: string }) {
  return (
    <TextInput
      w={{ base: "100%", sm: 300 }}
      placeholder={placeholder}
      aria-label="Search"
      leftSection={<SearchIcon />}
      value={value}
      onChange={(e) => onChange(e.currentTarget.value)}
      rightSection={value ? <CloseButton size="sm" aria-label="Clear search" onClick={() => onChange("")} /> : null}
    />
  );
}

/** "3 of 10 shown" when a filter hides rows, nothing otherwise. */
export function FilterCount({ shown, total }: { shown: number; total: number }) {
  if (shown === total) return null;
  return <Text size="sm" c="dimmed">{shown} of {total} shown</Text>;
}
