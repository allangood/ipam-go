import type { ComponentType, ReactNode } from "react";
import { ActionIcon, Group, Menu, Table, Text, Tooltip } from "@mantine/core";
import { useScreen } from "../lib/screen";
import { MoreIcon } from "./icons";

interface Props {
  label: string;
  icon: ComponentType;
  onClick: () => void;
  /** Longer hint for the tooltip, such as why the action is disabled. Defaults to the label. */
  tooltip?: string;
  color?: string;
  disabled?: boolean;
  loading?: boolean;
}

export function RowAction({ label, icon: Icon, onClick, tooltip = label, color = "gray", disabled, loading }: Props) {
  // The span gets the hover events: a disabled button has none.
  return (
    <Tooltip label={tooltip} multiline maw={300}>
      <span style={{ display: "inline-flex" }}>
        <ActionIcon variant="subtle" size={32} color={color} aria-label={label} disabled={disabled} loading={loading} onClick={onClick}>
          <Icon />
        </ActionIcon>
      </span>
    </Tooltip>
  );
}

/** Header of the action column. The 1% width shrinks the column to its icons. */
export function ActionsTh() {
  return <Table.Th w="1%" ta="right">Actions</Table.Th>;
}

export function RowActions({ children }: { children: ReactNode }) {
  return <Group gap={4} justify="flex-end" wrap="nowrap">{children}</Group>;
}

export interface RowActionItem {
  label: string;
  icon: ComponentType;
  onClick: () => void;
  /** Longer explanation for the tooltip. */
  hint?: string;
  /** Why the action is unavailable. Set, it disables the action. */
  blocked?: string | null;
  danger?: boolean;
  loading?: boolean;
}

/** The actions of one row: icons in a table, a menu with names on a phone. */
export function RowActionList({ items, name }: { items: RowActionItem[]; name: string }) {
  const phone = useScreen() === "phone";
  if (items.length === 0) return null;
  if (!phone) {
    return (
      <Group gap={4} justify="flex-end" wrap="nowrap">
        {items.map((a) => (
          <RowAction key={a.label} label={a.label} tooltip={a.blocked ?? a.hint} icon={a.icon} color={a.danger ? "red" : undefined} disabled={!!a.blocked} loading={a.loading} onClick={a.onClick} />
        ))}
      </Group>
    );
  }
  return (
    <Menu position="bottom-end" shadow="md" width={260}>
      <Menu.Target>
        <ActionIcon variant="subtle" color="gray" size={44} aria-label={`Actions for ${name}`} loading={items.some((a) => a.loading)}><MoreIcon size={22} /></ActionIcon>
      </Menu.Target>
      <Menu.Dropdown>
        {items.map(({ label, icon: Icon, onClick, blocked, danger }) => (
          <Menu.Item key={label} mih={44} leftSection={<Icon />} color={danger ? "red" : undefined} disabled={!!blocked} onClick={onClick}>
            {label}
            {blocked && <Text size="xs">{blocked}</Text>}
          </Menu.Item>
        ))}
      </Menu.Dropdown>
    </Menu>
  );
}
