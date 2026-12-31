import type { ComponentType, ReactNode } from "react";
import { ActionIcon, Group, Table, Tooltip } from "@mantine/core";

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
        <ActionIcon variant="subtle" size={28} color={color} aria-label={label} disabled={disabled} loading={loading} onClick={onClick}>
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
