import { Button, Popover, Group, Stack, Text } from "@mantine/core";
import { useStatus } from "../api/hooks";
import { useScreen } from "../lib/screen";
import { OkIcon, ProblemIcon } from "./icons";

export function StatusMenu() {
  const { data, isError } = useStatus();
  const phone = useScreen() === "phone";
  const items = data ? [["Kea", data.kea], ["AdGuard", data.adguard], ["Scanner", data.scanner]] as const : [];
  const bad = items.filter(([, s]) => !s.ok).length;
  const text = isError ? "Status unknown" : !data ? "Checking…" : bad === 0 ? "All systems OK" : bad === 1 ? "1 problem" : `${bad} problems`;
  const color = isError || bad > 0 ? "red" : data ? "teal" : "gray";
  const Icon = isError || bad > 0 ? ProblemIcon : OkIcon;
  return (
    <Popover position="bottom-end" width={300} shadow="md">
      <Popover.Target>
        <Button variant="subtle" color={color} size="sm" px="xs" aria-label={text}>
          <Icon size={20} />
          {!phone && <Text span size="sm" ml={6}>{text}</Text>}
        </Button>
      </Popover.Target>
      <Popover.Dropdown>
        <Stack gap="sm">
          {items.length === 0 && <Text size="sm">{text}</Text>}
          {items.map(([name, s]) => (
            <Group key={name} wrap="nowrap" align="flex-start" gap="xs">
              <Text c={s.ok ? "teal" : "red"} lh={1}>{s.ok ? <OkIcon /> : <ProblemIcon />}</Text>
              <div className="wrap">
                <Text size="sm" fw={600}>{name}</Text>
                <Text size="sm" c="dimmed">{s.detail || (s.ok ? "Working" : "Not working")}</Text>
              </div>
            </Group>
          ))}
        </Stack>
      </Popover.Dropdown>
    </Popover>
  );
}
