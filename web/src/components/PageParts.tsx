import type { ReactNode } from "react";
import { Alert, Button, Group, Skeleton, Stack, Text, Title } from "@mantine/core";
import { describeError } from "../api/client";
import { RefreshIcon } from "./icons";

/** Title on the left, actions on the right. Put the main action last. */
export function PageHeader({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <Group justify="space-between" mih={36}>
      <Title order={2} size="h3">{title}</Title>
      {children && <Group gap="xs">{children}</Group>}
    </Group>
  );
}

export function ListSkeleton() {
  return (
    <Stack gap="xs" aria-busy="true" aria-label="Loading">
      {Array.from({ length: 6 }, (_, i) => <Skeleton key={i} height={48} />)}
    </Stack>
  );
}

export function LoadError({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  return (
    <Alert color="red" title="This could not be loaded">
      <Stack gap="sm" align="flex-start">
        <Text size="sm" className="wrap">{describeError(error)}</Text>
        <Button size="xs" variant="light" color="red" leftSection={<RefreshIcon />} onClick={onRetry}>Retry</Button>
      </Stack>
    </Alert>
  );
}

export function EmptyState({ message, children }: { message: string; children?: ReactNode }) {
  return (
    <Stack className="surface" align="center" p="xl" gap="md">
      <Text c="dimmed" ta="center">{message}</Text>
      {children && <Group justify="center">{children}</Group>}
    </Stack>
  );
}
