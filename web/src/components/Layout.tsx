import type { ComponentType, ReactNode } from "react";
import { ActionIcon, AppShell, Group, Menu, NavLink, Title } from "@mantine/core";
import { useIsFetching, useQueryClient } from "@tanstack/react-query";
import { NavLink as RouterNavLink, useLocation } from "react-router";
import { api } from "../api/client";
import { qk } from "../api/hooks";
import { useScreen } from "../lib/screen";
import { AccountIcon, DhcpIcon, DnsIcon, HistoryIcon, MapIcon, RefreshIcon, SignOutIcon, SubnetsIcon } from "./icons";
import { RowAction } from "./RowAction";
import { StatusMenu } from "./StatusMenu";

interface Page { to: string; label: string; short?: string; icon: ComponentType<{ size?: number }> }
const PAGES: Page[] = [
  { to: "/ipmap", label: "IP Map", icon: MapIcon },
  { to: "/dhcp", label: "DHCP", icon: DhcpIcon },
  { to: "/dns", label: "DNS", icon: DnsIcon },
  { to: "/subnets", label: "Subnets", icon: SubnetsIcon },
  { to: "/changelog", label: "Change log", short: "Log", icon: HistoryIcon },
];

// Phone: bottom bar. Medium: narrow sidebar with small labels. Wide: full sidebar.
export function Layout({ user, children }: { user: string; children: ReactNode }) {
  const qc = useQueryClient();
  const { pathname } = useLocation();
  const screen = useScreen();
  const fetching = useIsFetching() > 0;
  async function signOut() {
    await api("POST", "/logout").catch(() => {});
    await qc.resetQueries({ queryKey: qk.me });
  }
  const compactLinks = PAGES.map(({ to, label, short, icon: Icon }) => (
    <RouterNavLink key={to} to={to}><Icon size={24} />{short ?? label}</RouterNavLink>
  ));
  return (
    <AppShell
      header={{ height: 56 }}
      navbar={screen === "phone" ? undefined : { width: screen === "medium" ? 88 : 220, breakpoint: 0 }}
      footer={screen === "phone" ? { height: "calc(64px + env(safe-area-inset-bottom))" } : undefined}
      padding={screen === "phone" ? "sm" : "lg"}
    >
      <AppShell.Header bg="var(--app-surface)">
        <Group h="100%" px={screen === "phone" ? "sm" : "lg"} justify="space-between" wrap="nowrap">
          <Group gap="xs" wrap="nowrap">
            <img src="/favicon.svg" alt="" width={30} height={30} />
            <Title order={1} size="h4">{screen === "phone" ? "IPAM" : "Homelab IPAM"}</Title>
          </Group>
          <Group gap={4} wrap="nowrap">
            <StatusMenu />
            <RowAction label="Refresh" icon={RefreshIcon} loading={fetching} onClick={() => void qc.invalidateQueries()} />
            <Menu position="bottom-end" shadow="md">
              <Menu.Target>
                <ActionIcon variant="subtle" color="gray" size={32} aria-label="Account"><AccountIcon size={22} /></ActionIcon>
              </Menu.Target>
              <Menu.Dropdown>
                <Menu.Label>{user}</Menu.Label>
                <Menu.Item leftSection={<SignOutIcon />} onClick={signOut}>Sign out</Menu.Item>
              </Menu.Dropdown>
            </Menu>
          </Group>
        </Group>
      </AppShell.Header>
      {screen === "wide" && (
        <AppShell.Navbar p="sm" bg="var(--app-surface)">
          {PAGES.map(({ to, label, icon: Icon }) => (
            <NavLink key={to} component={RouterNavLink} to={to} label={label} leftSection={<Icon size={20} />} active={pathname.startsWith(to)} style={{ borderRadius: 8 }} />
          ))}
        </AppShell.Navbar>
      )}
      {screen === "medium" && (
        <AppShell.Navbar bg="var(--app-surface)">
          <nav className="bottom-nav side" aria-label="Pages">{compactLinks}</nav>
        </AppShell.Navbar>
      )}
      <AppShell.Main>{children}</AppShell.Main>
      {screen === "phone" && (
        <AppShell.Footer bg="var(--app-surface)" pb="env(safe-area-inset-bottom)">
          <nav className="bottom-nav" aria-label="Pages">{compactLinks}</nav>
        </AppShell.Footer>
      )}
    </AppShell>
  );
}
