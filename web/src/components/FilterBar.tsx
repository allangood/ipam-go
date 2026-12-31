import type { ReactNode } from "react";
import { Button, Drawer, Group, SegmentedControl, Select, Stack, Text } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { useScreen } from "../lib/screen";
import type { Sort, SortDir } from "../lib/table";
import { FilterIcon } from "./icons";
import { SearchInput } from "./TableTools";

interface Props<K extends string> {
  search: string;
  onSearch: (v: string) => void;
  placeholder: string;
  filters?: ReactNode;
  /** How many filters are set. The search box does not count: it is always visible. */
  active: number;
  onClear: () => void;
  count: string | null;
  sort: Sort<K> | null;
  onSort: (s: Sort<K>) => void;
  sortOptions: { value: K; label: string }[];
}

export const shownOf = (shown: number, total: number) => (shown === total ? null : `${shown} of ${total} shown`);

export function FilterBar<K extends string>({ search, onSearch, placeholder, filters, active, onClear, count, sort, onSort, sortOptions }: Props<K>) {
  const phone = useScreen() === "phone";
  const [open, sheet] = useDisclosure(false);
  const note = count && <Text size="sm" c="dimmed" role="status">{count}</Text>;
  if (!phone) {
    return (
      <Group>
        <SearchInput placeholder={placeholder} value={search} onChange={onSearch} />
        {filters}
        {note}
      </Group>
    );
  }
  const key = sort?.key ?? sortOptions[0].value;
  const dir = sort?.dir ?? "asc";
  return (
    <Stack gap="xs">
      <Group wrap="nowrap" gap="xs">
        <SearchInput placeholder={placeholder} value={search} onChange={onSearch} />
        <Button variant={active ? "light" : "default"} px="sm" style={{ flexShrink: 0 }} leftSection={<FilterIcon />} onClick={sheet.open} aria-label={active ? `Filters, ${active} active` : "Filters"}>
          Filters{active ? ` (${active})` : ""}
        </Button>
      </Group>
      {note}
      <Drawer opened={open} onClose={sheet.close} position="bottom" classNames={{ content: "sheet" }} closeButtonProps={{ "aria-label": "Close" }} title={<Text fw={650}>Filter and sort</Text>}>
        <Stack pb="env(safe-area-inset-bottom)">
          {filters}
          <Select label="Sort by" data={sortOptions} value={key} onChange={(v) => v && onSort({ key: v as K, dir })} allowDeselect={false} />
          <SegmentedControl aria-label="Sort direction" fullWidth value={dir} onChange={(v) => onSort({ key, dir: v as SortDir })} data={[{ value: "asc", label: "Ascending" }, { value: "desc", label: "Descending" }]} />
          <Group grow>
            <Button variant="default" disabled={active === 0} onClick={onClear}>Clear filters</Button>
            <Button onClick={sheet.close}>Show results</Button>
          </Group>
        </Stack>
      </Drawer>
    </Stack>
  );
}
