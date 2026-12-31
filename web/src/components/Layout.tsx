import type { ReactNode } from "react";
import { AppShell, Burger, Button, Divider, Group, NavLink, Text, Title } from "@mantine/core";
import { useDisclosure } from "@mantine/hooks";
import { useIsFetching, useQueryClient } from "@tanstack/react-query";
import { NavLink as RouterNavLink, useLocation } from "react-router";
import { api } from "../api/client";
import { qk } from "../api/hooks";
import { RefreshIcon } from "./icons";
import { RowAction } from "./RowAction";
import { StatusDots } from "./StatusDots";

const LINKS: [string, string][] = [
  ["/ipmap", "IP Map"],
  ["/dhcp", "DHCP"],
  ["/dns", "DNS"],
  ["/subnets", "Subnets"],
  ["/changelog", "Change log"],
];

// Below the "sm" breakpoint the navbar becomes a full-screen menu behind the burger,
// and the user name and Sign out move from the header into that menu.
export function Layout({ user, children }: { user: string; children: ReactNode }) {
  const qc = useQueryClient();
  const { pathname } = useLocation();
  const fetching = useIsFetching() > 0;
  const [menuOpen, menu] = useDisclosure(false);
  async function signOut() {
    await api("POST", "/logout").catch(() => {});
    await qc.resetQueries({ queryKey: qk.me });
  }
  return (
    <AppShell header={{ height: 56 }} navbar={{ width: 200, breakpoint: "sm", collapsed: { mobile: !menuOpen } }} padding={{ base: "xs", sm: "md" }}>
      <AppShell.Header>
        <Group h="100%" px={{ base: "xs", sm: "md" }} justify="space-between" wrap="nowrap">
          <Group gap="xs" wrap="nowrap">
            <Burger opened={menuOpen} onClick={menu.toggle} hiddenFrom="sm" size="sm" aria-label="Menu" />
            <img src="/favicon.svg" alt="" width={28} height={28} />
            <Title order={4} visibleFrom="xs">Homelab IPAM</Title>
          </Group>
          <Group gap="sm" wrap="nowrap">
            <StatusDots />
            <RowAction label="Refresh" icon={RefreshIcon} loading={fetching} onClick={() => void qc.invalidateQueries()} />
            <Text size="sm" c="dimmed" visibleFrom="sm">{user}</Text>
            <Button size="xs" variant="default" onClick={signOut} visibleFrom="sm">Sign out</Button>
          </Group>
        </Group>
      </AppShell.Header>
      <AppShell.Navbar p="xs">
        {LINKS.map(([to, label]) => (
          <NavLink key={to} component={RouterNavLink} to={to} label={label} active={pathname.startsWith(to)} onClick={menu.close} />
        ))}
        <Group hiddenFrom="sm" mt="auto" justify="space-between" p="xs">
          <Divider w="100%" mb="xs" />
          <Text size="sm" c="dimmed">{user}</Text>
          <Button size="xs" variant="default" onClick={signOut}>Sign out</Button>
        </Group>
      </AppShell.Navbar>
      <AppShell.Main>{children}</AppShell.Main>
    </AppShell>
  );
}
