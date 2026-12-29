import { ColorSwatch, Group, Text, Tooltip } from "@mantine/core";
import { useStatus } from "../api/hooks";
import type { ComponentStatus } from "../api/types";

export function StatusDots() {
  const { data } = useStatus();
  const items: [string, ComponentStatus | undefined][] = [
    ["Kea", data?.kea],
    ["AdGuard", data?.adguard],
    ["Scanner", data?.scanner],
  ];
  return (
    <Group gap="sm" wrap="nowrap">
      {items.map(([name, s]) => (
        <Tooltip key={name} label={s?.detail || "checking…"} multiline maw={360}>
          <Group gap={4} wrap="nowrap" aria-label={name}>
            <ColorSwatch size={10} color={!s ? "gray" : s.ok ? "teal" : "red"} />
            <Text size="sm" visibleFrom="sm">{name}</Text>
          </Group>
        </Tooltip>
      ))}
    </Group>
  );
}
