import type { ReactNode } from "react";
import { AppShell, Button, Group, NavLink, Text, Title } from "@mantine/core";
import { useIsFetching, useQueryClient } from "@tanstack/react-query";
import { NavLink as RouterNavLink, useLocation } from "react-router";
import { api } from "../api/client";
import { qk } from "../api/hooks";
import { StatusDots } from "./StatusDots";

const LINKS: [string, string][] = [
  ["/ipmap", "IP Map"],
  ["/dhcp", "DHCP"],
  ["/dns", "DNS"],
  ["/subnets", "Subnets"],
  ["/changelog", "Change log"],
];

export function Layout({ user, children }: { user: string; children: ReactNode }) {
  const qc = useQueryClient();
  const { pathname } = useLocation();
  const fetching = useIsFetching() > 0;
  async function signOut() {
    await api("POST", "/logout").catch(() => {});
    await qc.resetQueries({ queryKey: qk.me });
  }
  return (
    <AppShell header={{ height: 56 }} navbar={{ width: 200, breakpoint: "sm" }} padding="md">
      <AppShell.Header>
        <Group h="100%" px="md" justify="space-between">
          <Group gap="xs" wrap="nowrap">
            <img src="/favicon.svg" alt="" width={28} height={28} />
            <Title order={4}>Homelab IPAM</Title>
          </Group>
          <Group>
            <StatusDots />
            <Button size="xs" variant="default" loading={fetching} onClick={() => void qc.invalidateQueries()}>
              Refresh
            </Button>
            <Text size="sm" c="dimmed">{user}</Text>
            <Button size="xs" variant="default" onClick={signOut}>Sign out</Button>
          </Group>
        </Group>
      </AppShell.Header>
      <AppShell.Navbar p="xs">
        {LINKS.map(([to, label]) => (
          <NavLink key={to} component={RouterNavLink} to={to} label={label} active={pathname.startsWith(to)} />
        ))}
      </AppShell.Navbar>
      <AppShell.Main>{children}</AppShell.Main>
    </AppShell>
  );
}
