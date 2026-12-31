# UI Redesign Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rebuild the five pages on shared parts so the app looks modern, works fully on a phone, and does each task the same way everywhere.

**Architecture:** A theme and an app shell set the look. Shared components (`PageHeader`, `FilterBar`, `DataList`, `RowActions`, `FormModal`, `ConfirmHost`) hold all layout and workflow decisions, and pages only describe their data and actions. `useScreen()` picks the layout, so a list is rendered once, as a table or as cards.

**Tech Stack:** React 19, Mantine 9.9, TanStack Query 5, react-router 8, Vitest, Testing Library.

**Spec:** `docs/superpowers/specs/2026-12-31-ui-redesign-design.md`

## Global Constraints

- The Go backend and the API do not change. No new runtime dependency.
- No `window.confirm` or `window.prompt` in `web/src` (tests included) at the end.
- Phone: below 48em. Medium: 48em to 75em. Wide: 75em and up.
- Touch targets are at least 44 px and inputs use 16 px text on phones. Table row icons are 32 px.
- Text contrast is at least 4.5:1 in light and dark.
- The verb is always "Delete", never "Remove". Delete is red and always last.
- Icons: Material Symbols outlined, weight 300, in `components/icons.tsx`.
- System fonts. Nothing loads from the internet.
- Free addresses are hidden on the IP Map until the user presses "Show free".
- User-facing text: short plain sentences that say what to do next.
- Commits: Conventional Commits, for example `feat(web): ...`.
- Run commands from `web/`. Full check: `npm test -- --run` and `npm run build`. Baseline: 85 tests pass.
- Work on branch `feat/ui-redesign`.

## Review Focus

1. **Kea is down while editing a subnet:** the Kea link must stay selected and be sent back unchanged. Test in Task 6.
2. **Escape in a confirm dialog above the host panel or a form:** only the dialog closes. Test in Task 9, and in a real browser in Task 11.
3. **An address with several DNS names, only one linked:** the delete dialog names only the linked one, because that is all the server deletes. Test in Task 9.
4. **A filter is active but hidden behind the phone's Filters button:** the button shows the count and the list says "x of y shown". Test in Task 5.
5. **Searching for an address that is free and hidden:** the page must not claim it does not exist. The empty list offers "Show free (1)". Test in Task 9.
6. **Very long host and DNS names on a phone:** they wrap inside the card. Checked in Task 11 with a 63-character label.

## File Structure

| File (`web/src/`) | Responsibility |
|---|---|
| `theme.ts`, `app.css` | Colors, component defaults, touch sizes |
| `lib/screen.ts` | `useScreen()` |
| `lib/confirm.ts` | `confirmAction`, `withConfirm` |
| `lib/freeRuns.ts` | Separates and groups free addresses |
| `lib/deleteReservation.ts` | The one way to delete a reservation |
| `components/ConfirmHost.tsx` | Renders the confirm dialog |
| `components/FormModal.tsx` | Form window, `useFormBusy`, `FormActions` |
| `components/RowAction.tsx` | Icon button and `RowActions` list or menu |
| `components/DataList.tsx` | Table or cards |
| `components/FilterBar.tsx` | Search, filters, phone sheet |
| `components/PageParts.tsx` | `PageHeader`, `ListSkeleton`, `LoadError`, `EmptyState` |
| `components/StatusMenu.tsx` | Replaces `StatusDots.tsx` |
| `components/SubnetForm.tsx`, `components/DnsNameForm.tsx` | New forms |
| `components/TableTools.tsx` | Keeps `useSort`, `SortTh`, `SearchInput` |

---

### Task 1: Theme, icons and screen size

**Files:**
- Create: `web/src/theme.ts`, `web/src/app.css`, `web/src/lib/screen.ts`, `web/src/lib/screen.test.tsx`
- Modify: `web/src/components/icons.tsx`, `web/src/main.tsx`, `web/src/test/render.tsx`, `web/index.html`

**Interfaces:**
- Produces: `theme`, `cssVariables` from `theme.ts`; `type Screen = "phone" | "medium" | "wide"`, `useScreen(): Screen`, `PHONE_QUERY`, `MEDIUM_QUERY` from `lib/screen.ts`; `setScreen(s: Screen)` from `test/render.tsx`; the icons listed in Step 1.

- [ ] **Step 1: Create the branch and add the icons**

```bash
cd /workdir/ipam-go && git switch -c feat/ui-redesign && cd web
node --input-type=module -e '
const icons = { add: "Add", radar: "Scan", download: "Import", link_off: "Unlink", more_vert: "More", search: "Search",
  filter_list: "Filter", account_circle: "Account", logout: "SignOut", grid_view: "Map", lan: "Subnets", hub: "Dhcp",
  history: "History", arrow_upward: "SortAsc", arrow_downward: "SortDesc", unfold_more: "Sort", expand_more: "Expand",
  expand_less: "Collapse", check_circle: "Ok", error: "Problem" };
for (const [name, id] of Object.entries(icons)) {
  const r = await fetch(`https://fonts.gstatic.com/s/i/short-term/release/materialsymbolsoutlined/${name}/wght300/24px.svg`);
  if (!r.ok) throw new Error(`${name}: ${r.status}`);
  const d = (await r.text()).match(/ d="([^"]+)"/)[1];
  console.log(`/** ${name} */\nexport const ${id}Icon = materialIcon("${d}");`);
}' >> src/components/icons.tsx
grep -c "= materialIcon(" src/components/icons.tsx
```

Expected: `29` (9 existing and 20 new). `DnsIcon` already exists and is reused for the DNS page.

- [ ] **Step 2: Write the failing test** in `src/lib/screen.test.tsx`

```tsx
import { screen } from "@testing-library/react";
import { renderWithProviders, setScreen } from "../test/render";
import { useScreen } from "./screen";

function Show() {
  return <p>{useScreen()}</p>;
}

test.each(["phone", "medium", "wide"] as const)("reports the %s layout", (size) => {
  setScreen(size);
  renderWithProviders(<Show />);
  expect(screen.getByText(size)).toBeInTheDocument();
});
```

Run: `npx vitest --run src/lib/screen.test.tsx`. Expected: FAIL, `./screen` cannot be resolved.

- [ ] **Step 3: Implement**

`src/lib/screen.ts`:

```ts
import { useMediaQuery } from "@mantine/hooks";

export type Screen = "phone" | "medium" | "wide";

// Mantine's sm (48em) and lg (75em) breakpoints.
export const PHONE_QUERY = "(max-width: 47.99em)";
export const MEDIUM_QUERY = "(min-width: 48em) and (max-width: 74.99em)";

export function useScreen(): Screen {
  // Read the size on the first render, so a phone never flashes the desktop layout.
  const phone = useMediaQuery(PHONE_QUERY, undefined, { getInitialValueInEffect: false });
  const medium = useMediaQuery(MEDIUM_QUERY, undefined, { getInitialValueInEffect: false });
  return phone ? "phone" : medium ? "medium" : "wide";
}
```

Append to `src/test/render.tsx`:

```tsx
/** Sets the layout for the current test. setup.ts puts it back to wide after each test. */
export function setScreen(size: Screen) {
  const active = size === "phone" ? PHONE_QUERY : size === "medium" ? MEDIUM_QUERY : "";
  window.matchMedia = ((query: string) => ({
    matches: query === active, media: query, onchange: null,
    addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as typeof window.matchMedia;
}
```

with `import { MEDIUM_QUERY, PHONE_QUERY, type Screen } from "../lib/screen";` at the top. In `src/test/setup.ts`, save the stub after it is defined and restore it:

```ts
const wide = window.matchMedia;
afterEach(() => {
  window.matchMedia = wide;
});
```

`src/theme.ts`:

```ts
import { createTheme, type CSSVariablesResolver } from "@mantine/core";

// The logo's blue, violet and orange are Mantine's blue.4, violet.4 and orange.4.
// Shade 8 gives white button text a contrast of 5:1.
export const theme = createTheme({
  primaryColor: "blue",
  primaryShade: 8,
  defaultRadius: "md",
  cursorType: "pointer",
  respectReducedMotion: true,
  fontFamily: "ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif",
  fontFamilyMonospace: "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
  headings: { fontWeight: "650" },
  colors: {
    // Navy, from the logo background.
    dark: ["#d7dcea", "#b8c0d6", "#9aa4c0", "#7f8aa8", "#38425f", "#2b3450", "#1f2740", "#141a2c", "#0f1424", "#0a0e1a"],
  },
  components: {
    Badge: { defaultProps: { tt: "none", fw: 600, variant: "light" } },
    Modal: { defaultProps: { centered: true } },
    Tooltip: { defaultProps: { withArrow: true, openDelay: 200 } },
  },
});

export const cssVariables: CSSVariablesResolver = () => ({
  variables: {},
  light: {
    "--app-bg": "#f4f6fb",
    "--app-surface": "#ffffff",
    "--app-border": "#dfe4ee",
    "--mantine-color-dimmed": "#5c677d",
    "--mantine-color-placeholder": "#5c677d",
  },
  dark: {
    "--app-bg": "#141a2c",
    "--app-surface": "#1f2740",
    "--app-border": "#2b3450",
    "--mantine-color-dimmed": "#9aa4c0",
    "--mantine-color-placeholder": "#9aa4c0",
  },
});
```

`src/app.css`:

```css
body { background: var(--app-bg); }

.surface { background: var(--app-surface); border: 1px solid var(--app-border); border-radius: var(--mantine-radius-md); }
.mono { font-family: var(--mantine-font-family-monospace); font-size: 0.92em; }
.wrap { overflow-wrap: anywhere; min-width: 0; }

.openable { cursor: pointer; }
.openable:focus-visible { outline: 2px solid var(--mantine-primary-color-filled); outline-offset: -2px; }

.bottom-nav { display: flex; height: 64px; }
.bottom-nav a {
  flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 2px;
  font-size: 12px; text-decoration: none; color: var(--mantine-color-dimmed);
}
.bottom-nav a.active { color: var(--mantine-primary-color-light-color); font-weight: 600; }
.bottom-nav a.active svg { background: var(--mantine-primary-color-light); border-radius: 12px; padding: 2px 14px; box-sizing: content-box; }

@media (max-width: 47.99em) {
  .mantine-Input-input { font-size: 16px; min-height: 44px; }
  .mantine-Button-root, .mantine-ActionIcon-root, .mantine-CloseButton-root, .mantine-Tabs-tab, .mantine-Chip-label { min-height: 44px; }
  .mantine-ActionIcon-root, .mantine-CloseButton-root { min-width: 44px; }
  /* A bigger area to tap around the small switch. */
  .mantine-Switch-track::before { content: ""; position: absolute; inset: -11px -4px; }
}
```

In `src/main.tsx` add `import "./app.css";` after the Mantine styles and use:

```tsx
<MantineProvider defaultColorScheme="auto" theme={theme} cssVariablesResolver={cssVariables}>
```

with `import { cssVariables, theme } from "./theme";`. Use the same two props on `MantineProvider` in `src/test/render.tsx`. In `web/index.html` use `content="width=device-width, initial-scale=1.0, viewport-fit=cover"`.

- [ ] **Step 4: Verify and commit**

Run: `npm test -- --run && npm run build`. Expected: 88 tests pass, build succeeds.

```bash
git add -A . && git commit -m "feat(web): add the theme, icons and screen sizes"
```

---

### Task 2: App shell and sign-in page

**Files:**
- Create: `web/src/components/StatusMenu.tsx`
- Delete: `web/src/components/StatusDots.tsx`
- Modify: `web/src/components/Layout.tsx`, `web/src/pages/LoginPage.tsx`, `web/src/components/RowAction.tsx` (icon size only)
- Test: `web/src/components/Layout.test.tsx`

**Interfaces:**
- Consumes: `useScreen`, `setScreen`, icons.
- Produces: `Layout` with the same props as today.

- [ ] **Step 1: Write the failing tests.** Append to `Layout.test.tsx`:

```tsx
function stubStatus(kea: { ok: boolean; detail: string }) {
  vi.stubGlobal("fetch", vi.fn(async () =>
    new Response(JSON.stringify({ kea, adguard: { ok: true, detail: "AdGuard fine" }, scanner: { ok: true, detail: "ready" } }), { status: 200 })));
}
const shell = <MemoryRouter initialEntries={["/dns"]}><Layout user="admin">page</Layout></MemoryRouter>;

test.each(["phone", "medium", "wide"] as const)("%s: every page is one press away", (size) => {
  setScreen(size);
  stubStatus({ ok: true, detail: "" });
  renderWithProviders(shell);
  const names = screen.getAllByRole("link").map((l) => l.textContent);
  expect(names).toEqual(["IP Map", "DHCP", "DNS", "Subnets", size === "wide" ? "Change log" : "Log"]);
  expect(screen.getByRole("link", { name: "DNS" })).toHaveAttribute("aria-current", "page");
});

test("the status button says what is wrong and names each service", async () => {
  stubStatus({ ok: false, detail: "connection refused" });
  renderWithProviders(shell);
  await userEvent.click(await screen.findByRole("button", { name: "1 problem" }));
  expect(await screen.findByText("connection refused")).toBeInTheDocument();
  expect(screen.getByText("AdGuard")).toBeInTheDocument();
});

test("Sign out is in the account menu", async () => {
  stubStatus({ ok: true, detail: "" });
  renderWithProviders(shell);
  await userEvent.click(screen.getByRole("button", { name: "Account" }));
  expect(await screen.findByText("admin")).toBeInTheDocument();
  expect(screen.getByRole("menuitem", { name: "Sign out" })).toBeInTheDocument();
});
```

Import `setScreen` from `../test/render`. Run: `npx vitest --run src/components/Layout.test.tsx`. Expected: the new tests FAIL.

- [ ] **Step 2: Implement `StatusMenu.tsx`**

```tsx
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
```

- [ ] **Step 3: Implement `Layout.tsx`**

```tsx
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
```

Add to `app.css`: `.bottom-nav.side { flex-direction: column; height: auto; padding-top: 8px; } .bottom-nav.side a { flex: none; height: 64px; }`.
In `RowAction.tsx` change `size={28}` to `size={32}`. Delete `StatusDots.tsx`.

- [ ] **Step 4: Sign-in page.** In `LoginPage.tsx` replace the returned JSX, keeping the form fields and logic:

```tsx
<Center mih="100dvh" p="md">
  <Paper className="surface" p="xl" w="100%" maw={380}>
    <form onSubmit={submit}>
      <Stack>
        <Stack gap="xs" align="center">
          <img src="/favicon.svg" alt="" width={56} height={56} />
          <Title order={1} size="h3">Homelab IPAM</Title>
          <Text size="sm" c="dimmed">Sign in to continue</Text>
        </Stack>
        <TextInput label="Username" value={username} onChange={(e) => setUsername(e.currentTarget.value)} autoComplete="username" autoCapitalize="none" required />
        <PasswordInput label="Password" value={password} onChange={(e) => setPassword(e.currentTarget.value)} autoComplete="current-password" required />
        {error && <Alert color="red">{error}</Alert>}
        <Button type="submit" loading={busy}>Sign in</Button>
      </Stack>
    </form>
  </Paper>
</Center>
```

Add `Text` to the Mantine import.

- [ ] **Step 5: Verify and commit**

Run: `npm test -- --run && npm run build`. Expected: all pass.

```bash
git add -A . && git commit -m "feat(web): new app shell with a bottom bar on phones"
```

---

### Task 3: Confirm dialog and form window

**Files:**
- Create: `web/src/components/ConfirmHost.tsx`, `web/src/components/ConfirmHost.test.tsx`, `web/src/components/FormModal.tsx`
- Modify: `web/src/lib/confirm.ts`, `web/src/main.tsx`, `web/src/test/render.tsx`, `web/src/components/{ReservationForm,RewriteForm,SubnetSettingsForm,SubnetSettingsModal}.tsx`

**Interfaces:**
- Produces:
  - `confirmAction(o: ConfirmOptions): Promise<{ checked: boolean } | null>`; `null` means the user cancelled
  - `ConfirmOptions { title: string; message?: string; items?: string[]; action: string; danger?: boolean; checkbox?: string }`
  - `useConfirmRequest(): ConfirmRequest | null`
  - `FormModal { title: string; onClose: () => void; size?: string; children }`, mounted only while open
  - `useFormBusy(): [boolean, (busy: boolean) => void]`
  - `FormActions { submit: string; onCancel: () => void; busy: boolean }`
  - `withConfirm(send, ask?)` is unchanged; its default `ask` now opens the dialog

- [ ] **Step 1: Write the failing test** `ConfirmHost.test.tsx`

```tsx
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ApiError } from "../api/client";
import { confirmAction, withConfirm } from "../lib/confirm";
import { renderWithProviders } from "../test/render";

const ask = { title: "Delete nas?", message: "It is gone for good.", action: "Delete reservation", danger: true };

test("accepting reports the checkbox, which starts off", async () => {
  renderWithProviders(<p>page</p>);
  const first = confirmAction({ ...ask, checkbox: "Also delete nas.lan" });
  expect(await screen.findByLabelText("Also delete nas.lan")).not.toBeChecked();
  await userEvent.click(screen.getByRole("button", { name: "Delete reservation" }));
  await expect(first).resolves.toEqual({ checked: false });

  const second = confirmAction({ ...ask, checkbox: "Also delete nas.lan" });
  await userEvent.click(await screen.findByLabelText("Also delete nas.lan"));
  await userEvent.click(screen.getByRole("button", { name: "Delete reservation" }));
  await expect(second).resolves.toEqual({ checked: true });
});

test("focus starts on Cancel, and Cancel and Escape decline", async () => {
  renderWithProviders(<p>page</p>);
  const first = confirmAction(ask);
  await waitFor(() => expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus());
  await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
  await expect(first).resolves.toBeNull();

  const second = confirmAction(ask);
  await screen.findByRole("dialog");
  await userEvent.keyboard("{Escape}");
  await expect(second).resolves.toBeNull();
});

test("server warnings are listed and can be accepted", async () => {
  renderWithProviders(<p>page</p>);
  const send = vi.fn(async (confirm: boolean) => {
    if (!confirm) throw new ApiError(422, "confirmation required", undefined, undefined, ["in pool", "in use"]);
    return "done";
  });
  const result = withConfirm(send);
  expect(await screen.findByText("in pool")).toBeInTheDocument();
  expect(screen.getByText("in use")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Save anyway" }));
  await expect(result).resolves.toBe("done");
});
```

Run: `npx vitest --run src/components/ConfirmHost.test.tsx`. Expected: FAIL, `confirmAction` is not exported.

- [ ] **Step 2: Implement.** In `lib/confirm.ts` replace `askWithWindowConfirm` with:

```ts
import { useSyncExternalStore } from "react";

export interface ConfirmOptions {
  title: string;
  message?: string;
  items?: string[];
  /** Text of the accept button. Name the action, such as "Delete reservation". */
  action: string;
  danger?: boolean;
  checkbox?: string;
}
export type ConfirmResult = { checked: boolean } | null;
export interface ConfirmRequest extends ConfirmOptions { id: number; settle: (r: ConfirmResult) => void }

let current: ConfirmRequest | null = null;
let nextId = 0;
const listeners = new Set<() => void>();
function set(r: ConfirmRequest | null) {
  current = r;
  listeners.forEach((l) => l());
}

/** Asks the user in a dialog. Resolves to null when they cancel. Needs <ConfirmHost /> on the page. */
export function confirmAction(options: ConfirmOptions): Promise<ConfirmResult> {
  current?.settle(null); // only one question at a time
  return new Promise((resolve) => {
    const id = ++nextId;
    set({
      ...options, id,
      settle: (r) => {
        if (current?.id === id) set(null);
        resolve(r);
      },
    });
  });
}

export const useConfirmRequest = () =>
  useSyncExternalStore((l) => { listeners.add(l); return () => listeners.delete(l); }, () => current);

export const askInDialog: Ask = async (warnings) =>
  (await confirmAction({ title: "Check before saving", items: warnings, action: "Save anyway" })) !== null;
```

and use `ask: Ask = askInDialog` in `withConfirm`.

`ConfirmHost.tsx`:

```tsx
import { useState } from "react";
import { Button, Checkbox, Group, List, Modal, Stack, Text } from "@mantine/core";
import { useConfirmRequest, type ConfirmRequest } from "../lib/confirm";

/** Shows the question asked by confirmAction. Mounted once, next to the notifications. */
export function ConfirmHost() {
  const request = useConfirmRequest();
  // Mounted only while asking: its Escape listener must run after those of the windows below it.
  return request && <ConfirmDialog key={request.id} request={request} />;
}

function ConfirmDialog({ request }: { request: ConfirmRequest }) {
  const [checked, setChecked] = useState(false);
  return (
    <Modal opened onClose={() => request.settle(null)} title={<Text fw={650}>{request.title}</Text>} zIndex={400} transitionProps={{ duration: 0 }} withCloseButton={false}>
      <Stack>
        {request.message && <Text size="sm" className="wrap">{request.message}</Text>}
        {request.items && <List size="sm" spacing="xs">{request.items.map((i) => <List.Item key={i} className="wrap">{i}</List.Item>)}</List>}
        {request.checkbox && <Checkbox label={request.checkbox} checked={checked} onChange={(e) => setChecked(e.currentTarget.checked)} />}
        <Group justify="flex-end">
          <Button variant="default" data-autofocus onClick={() => request.settle(null)}>Cancel</Button>
          <Button color={request.danger ? "red" : undefined} onClick={() => request.settle({ checked })}>{request.action}</Button>
        </Group>
      </Stack>
    </Modal>
  );
}
```

Render `<ConfirmHost />` right after `<Notifications … />` in `main.tsx`, and after `{ui}` in `test/render.tsx`.

`FormModal.tsx`:

```tsx
import { createContext, useContext, useState, type ReactNode } from "react";
import { Button, Group, Modal, Text } from "@mantine/core";
import { useConfirmRequest } from "../lib/confirm";
import { useScreen } from "../lib/screen";

type Busy = [boolean, (busy: boolean) => void];
const BusyContext = createContext<Busy | null>(null);

/** Whether the form is saving. Inside a FormModal this also keeps the window open. */
export function useFormBusy(): Busy {
  const own = useState(false);
  return useContext(BusyContext) ?? own;
}

/** The window of every add and edit form. Mount it only while it is open. */
export function FormModal({ title, onClose, size = "md", children }: { title: string; onClose: () => void; size?: string; children: ReactNode }) {
  const busy = useState(false);
  const phone = useScreen() === "phone";
  const asking = useConfirmRequest() !== null;
  return (
    <Modal
      opened
      onClose={() => !busy[0] && onClose()} // closing while saving would hide a failure
      closeOnEscape={!asking}
      closeButtonProps={{ disabled: busy[0], "aria-label": "Close" }}
      title={<Text fw={650}>{title}</Text>}
      size={size}
      fullScreen={phone}
    >
      <BusyContext value={busy}>{children}</BusyContext>
    </Modal>
  );
}

export function FormActions({ submit, onCancel, busy }: { submit: string; onCancel: () => void; busy: boolean }) {
  return (
    <Group justify="flex-end">
      <Button variant="default" onClick={onCancel} disabled={busy}>Cancel</Button>
      <Button type="submit" loading={busy}>{submit}</Button>
    </Group>
  );
}
```

- [ ] **Step 3: Move the forms onto it**

- `ReservationForm` and `RewriteForm`: replace `const [busy, setBusy] = useState(false)` with `const [busy, setBusy] = useFormBusy()`, and the button `Group` with `<FormActions submit={edit ? "Save" : "Reserve"} onCancel={onCancel} busy={busy} />` (`old ? "Save" : "Add"` in `RewriteForm`).
- `RewriteForm`: the prop becomes `confirmLinked?: (message: string) => boolean | Promise<boolean>`, the check becomes `!(await confirmLinked(…))`, and the default is:

```ts
const askLinked = async (message: string) =>
  (await confirmAction({ title: "This name belongs to a reservation", message, action: "Change DNS name" })) !== null;
```

- `SubnetSettingsForm`: drop the `busy` and `onBusy` props, use `useFormBusy()`, call `setBusy` where `onBusy` was. Keep "Close" for read-only settings: `readOnly ? <Group justify="flex-end"><Button variant="default" onClick={onCancel}>Close</Button></Group> : <FormActions submit="Save" onCancel={onCancel} busy={busy} />`. Rename the label `Remove pool ${i + 1}` to `Delete pool ${i + 1}`, also in `SubnetSettingsModal.test.tsx`.
- `SubnetSettingsModal`: drop `phone`, `busy` and `Modal`, and return `<FormModal title="DHCP settings" size="lg" onClose={onClose}>` around the same three children, without `busy` and `onBusy`.

- [ ] **Step 4: Verify and commit**

Run: `npm test -- --run && npm run build`. Expected: all pass.

```bash
git add -A . && git commit -m "feat(web): one confirm dialog and one form window"
```

---

### Task 4: Row actions and data list

**Files:**
- Create: `web/src/components/DataList.tsx`, `web/src/components/DataList.test.tsx`
- Modify: `web/src/components/RowAction.tsx`, `web/src/components/TableTools.tsx`

**Interfaces:**
- Produces:
  - `RowActionItem { label: string; icon: ComponentType; onClick: () => void; hint?: string; blocked?: string | null; danger?: boolean; loading?: boolean }`
  - `RowActionList({ items: RowActionItem[]; name: string })`. The old `RowActions` and `ActionsTh` stay until Task 9.
  - `Column<T> { key: string; label: string; priority: "title" | "always" | "wide"; render: (row: T) => ReactNode; sortable?: boolean }`. `sortable` defaults to true. `render` returns `null` or `""` for "no value".
  - `DataList<T, K>` props: `label, rows, rowKey, rowName, columns, sort, onSort, actions?, readOnly?, onOpen?, group?`
  - `useSort` also returns `setSort`

- [ ] **Step 1: Write the failing tests** `DataList.test.tsx`

```tsx
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders, setScreen } from "../test/render";
import { DataList, type Column } from "./DataList";
import { DeleteIcon, EditIcon, SyncIcon } from "./icons";

interface Row { id: string; host: string; note: string }
const rows: Row[] = [{ id: "10.0.0.1", host: "nas", note: "" }, { id: "10.0.0.2", host: "", note: "spare" }];
const columns: Column<Row>[] = [
  { key: "id", label: "IP", priority: "title", render: (r) => r.id },
  { key: "host", label: "Host", priority: "always", render: (r) => r.host },
  { key: "note", label: "Note", priority: "wide", render: (r) => r.note },
];
const base = { label: "Hosts", rows, columns, rowKey: (r: Row) => r.id, rowName: (r: Row) => r.id, sort: null, onSort: () => {} };

test("wide shows every column, medium drops the wide-only ones", () => {
  const { unmount } = renderWithProviders(<DataList {...base} />);
  expect(screen.getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["IP", "Host", "Note"]);
  unmount();
  setScreen("medium");
  renderWithProviders(<DataList {...base} />);
  expect(screen.getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["IP", "Host"]);
});

test("phone shows cards with every value that is set, and no table", () => {
  setScreen("phone");
  renderWithProviders(<DataList {...base} />);
  expect(screen.queryByRole("table")).not.toBeInTheDocument();
  const [first, second] = screen.getAllByRole("listitem");
  expect(first).toHaveTextContent("10.0.0.1Hostnas");
  expect(first).not.toHaveTextContent("Note");
  expect(second).toHaveTextContent("10.0.0.2Notespare");
});

test("phone actions are a named menu that explains blocked actions", async () => {
  setScreen("phone");
  const onDelete = vi.fn();
  const actions = () => [
    { label: "Sync client", icon: SyncIcon, onClick: () => {}, blocked: "Not an IP address." },
    { label: "Edit", icon: EditIcon, onClick: () => {} },
    { label: "Delete", icon: DeleteIcon, onClick: onDelete, danger: true },
  ];
  renderWithProviders(<DataList {...base} actions={actions} />);
  await userEvent.click(screen.getByRole("button", { name: "Actions for 10.0.0.1" }));
  const items = await screen.findAllByRole("menuitem");
  expect(items.map((i) => i.textContent)).toEqual(["Sync clientNot an IP address.", "Edit", "Delete"]);
  expect(items[0]).toBeDisabled();
  await userEvent.click(items[2]);
  expect(onDelete).toHaveBeenCalledOnce();
});

test.each(["wide", "phone"] as const)("%s: a row opens with a click and with the keyboard", async (size) => {
  setScreen(size);
  const onOpen = vi.fn();
  renderWithProviders(<DataList {...base} onOpen={onOpen} />);
  await userEvent.click(screen.getByText("nas"));
  await userEvent.tab({ shift: false });
  const target = size === "wide" ? screen.getAllByRole("row")[2] : screen.getByRole("button", { name: "Open 10.0.0.2" });
  target.focus();
  await userEvent.keyboard("{Enter}");
  expect(onOpen.mock.calls.map((c) => c[0].id)).toEqual(["10.0.0.1", "10.0.0.2"]);
});

test("read-only rows show a badge instead of actions, and cards give the reason", () => {
  setScreen("phone");
  renderWithProviders(<DataList {...base} actions={() => [{ label: "Edit", icon: EditIcon, onClick: () => {} }]} readOnly={(r) => (r.id === "10.0.0.1" ? "Change it in Kea." : null)} />);
  const first = screen.getAllByRole("listitem")[0];
  expect(within(first).getByText("Read-only")).toBeInTheDocument();
  expect(within(first).getByText("Change it in Kea.")).toBeInTheDocument();
  expect(within(first).queryByRole("button")).not.toBeInTheDocument();
});
```

Run: `npx vitest --run src/components/DataList.test.tsx`. Expected: FAIL, `./DataList` cannot be resolved.

- [ ] **Step 2: Implement.** Add to `RowAction.tsx`:

```tsx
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
```

Import `Menu`, `Text`, `MoreIcon` and `useScreen`.

In `TableTools.tsx`: return `{ sort, setSort, toggle }` from `useSort`; in `SortTh` replace the text arrow with

```tsx
<Text span c={active ? undefined : "dimmed"} lh={0} aria-hidden>
  {active ? (sort.dir === "asc" ? <SortAscIcon size={16} /> : <SortDescIcon size={16} />) : <SortIcon size={16} />}
</Text>
```

and add `leftSection={<SearchIcon />}` to `SearchInput`.

`DataList.tsx`:

```tsx
import type { KeyboardEvent, ReactNode } from "react";
import { Badge, Box, Group, Stack, Table, Text, Tooltip, UnstyledButton } from "@mantine/core";
import { useScreen } from "../lib/screen";
import type { Sort } from "../lib/table";
import { RowActionList, type RowActionItem } from "./RowAction";
import { SortTh } from "./TableTools";

export interface Column<T> {
  key: string;
  label: string;
  /** title: card heading. always: shown at every size. wide: dropped from tables on medium screens. */
  priority: "title" | "always" | "wide";
  /** Return null or "" when there is no value. */
  render: (row: T) => ReactNode;
  sortable?: boolean;
}

interface Props<T, K extends string> {
  label: string;
  rows: T[];
  rowKey: (row: T) => string;
  rowName: (row: T) => string;
  columns: Column<T>[];
  sort: Sort<K> | null;
  onSort: (key: K) => void;
  actions?: (row: T) => RowActionItem[];
  /** Why a row can't be changed, or null. */
  readOnly?: (row: T) => string | null;
  onOpen?: (row: T) => void;
  /** Content that takes the whole row, instead of the columns. */
  group?: (row: T) => ReactNode;
}

const isEmpty = (n: ReactNode) => n === null || n === undefined || n === "" || n === false;

export function DataList<T, K extends string>(props: Props<T, K>) {
  return useScreen() === "phone" ? <Cards {...props} /> : <DataTable {...props} />;
}

function Actions<T, K extends string>({ row, actions, readOnly, rowName }: Props<T, K> & { row: T }) {
  const reason = readOnly?.(row);
  if (reason) return <Group justify="flex-end"><Tooltip label={reason} multiline maw={300}><Badge color="gray">Read-only</Badge></Tooltip></Group>;
  return actions ? <RowActionList items={actions(row)} name={rowName(row)} /> : null;
}

function DataTable<T, K extends string>(props: Props<T, K>) {
  const { label, rows, rowKey, columns, sort, onSort, actions, onOpen, group } = props;
  const medium = useScreen() === "medium";
  const shown = columns.filter((c) => !(medium && c.priority === "wide"));
  const open = (row: T) => onOpen && {
    className: "openable",
    tabIndex: 0,
    onClick: () => onOpen(row),
    onKeyDown: (e: KeyboardEvent) => {
      if (e.target !== e.currentTarget || (e.key !== "Enter" && e.key !== " ")) return;
      e.preventDefault();
      onOpen(row);
    },
  };
  return (
    <Box className="surface" style={{ overflowX: "auto" }} data-list>
      <Table aria-label={label} highlightOnHover={!!onOpen} verticalSpacing="xs" horizontalSpacing="md">
        <Table.Thead>
          <Table.Tr>
            {shown.map((c) => c.sortable === false
              ? <Table.Th key={c.key}>{c.label}</Table.Th>
              : <SortTh key={c.key} k={c.key as K} sort={sort} onSort={onSort}>{c.label}</SortTh>)}
            {actions && <Table.Th w="1%" ta="right">Actions</Table.Th>}
          </Table.Tr>
        </Table.Thead>
        <Table.Tbody>
          {rows.map((row) => {
            const whole = group?.(row);
            if (whole) return <Table.Tr key={rowKey(row)}><Table.Td colSpan={shown.length + (actions ? 1 : 0)} p={0}>{whole}</Table.Td></Table.Tr>;
            return (
              <Table.Tr key={rowKey(row)} {...open(row)}>
                {shown.map((c) => {
                  const value = c.render(row);
                  return <Table.Td key={c.key} className="wrap">{isEmpty(value) ? "—" : value}</Table.Td>;
                })}
                {actions && <Table.Td><Actions {...props} row={row} /></Table.Td>}
              </Table.Tr>
            );
          })}
        </Table.Tbody>
      </Table>
    </Box>
  );
}

function Cards<T, K extends string>(props: Props<T, K>) {
  const { label, rows, rowKey, rowName, columns, readOnly, onOpen, group } = props;
  const title = columns.find((c) => c.priority === "title");
  const rest = columns.filter((c) => c !== title);
  return (
    <Stack component="ul" gap="xs" p={0} m={0} aria-label={label} style={{ listStyle: "none" }} data-list>
      {rows.map((row) => {
        const whole = group?.(row);
        if (whole) return <li key={rowKey(row)} className="surface">{whole}</li>;
        const reason = readOnly?.(row);
        const body = (
          <Stack gap={6} flex={1} className="wrap">
            <Text component="div" fw={600} className="wrap">{title?.render(row)}</Text>
            {rest.map((c) => {
              const value = c.render(row);
              return isEmpty(value) ? null : (
                <Group key={c.key} gap="xs" wrap="nowrap" align="baseline">
                  <Text size="sm" c="dimmed" w={92} style={{ flexShrink: 0 }}>{c.label}</Text>
                  <Text component="div" size="sm" className="wrap">{value}</Text>
                </Group>
              );
            })}
            {reason && <Text size="sm" c="dimmed">{reason}</Text>}
          </Stack>
        );
        return (
          <li key={rowKey(row)} className="surface">
            {onOpen
              ? <UnstyledButton w="100%" p="sm" className="openable" aria-label={`Open ${rowName(row)}`} onClick={() => onOpen(row)}>{body}</UnstyledButton>
              : <Group p="sm" gap="xs" wrap="nowrap" align="flex-start">{body}<Actions {...props} row={row} /></Group>}
          </li>
        );
      })}
    </Stack>
  );
}
```

- [ ] **Step 3: Verify and commit**

Run: `npm test -- --run && npm run build`. Expected: all pass.

```bash
git add -A . && git commit -m "feat(web): data list that is a table or cards"
```

---

### Task 5: Page parts and filter bar

**Files:**
- Create: `web/src/components/PageParts.tsx`, `web/src/components/FilterBar.tsx`, `web/src/components/FilterBar.test.tsx`

**Interfaces:**
- Produces:
  - `PageHeader { title: string; children?: ReactNode }`, `ListSkeleton()`, `LoadError { error: unknown; onRetry: () => void }`, `EmptyState { message: string; children?: ReactNode }`
  - `FilterBar<K>` props: `search, onSearch, placeholder, filters?, active: number, onClear, count: string | null, sort, onSort: (s: Sort<K>) => void, sortOptions: { value: K; label: string }[]`
  - `shownOf(shown: number, total: number): string | null`

- [ ] **Step 1: Write the failing test** `FilterBar.test.tsx`

```tsx
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders, setScreen } from "../test/render";
import { FilterBar, shownOf } from "./FilterBar";

const props = {
  search: "", onSearch: () => {}, placeholder: "Search", filters: <p>the filters</p>, active: 1, onClear: vi.fn(),
  count: shownOf(3, 10), sort: { key: "ip" as "ip" | "host", dir: "asc" as const }, onSort: vi.fn(),
  sortOptions: [{ value: "ip" as const, label: "IP" }, { value: "host" as const, label: "Host" }],
};

test("filters are on the page when there is room", () => {
  renderWithProviders(<FilterBar {...props} />);
  expect(screen.getByText("the filters")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /Filters/ })).not.toBeInTheDocument();
});

test("phone: hidden filters are counted, and the sheet sorts and clears", async () => {
  setScreen("phone");
  renderWithProviders(<FilterBar {...props} />);
  expect(screen.queryByText("the filters")).not.toBeInTheDocument();
  expect(screen.getByText("3 of 10 shown")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Filters, 1 active" }));
  expect(await screen.findByText("the filters")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("radio", { name: "Descending" }));
  expect(props.onSort).toHaveBeenCalledWith({ key: "ip", dir: "desc" });
  await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
  expect(props.onClear).toHaveBeenCalledOnce();
});

test("shownOf says nothing when everything is shown", () => {
  expect(shownOf(4, 4)).toBeNull();
});
```

Run: `npx vitest --run src/components/FilterBar.test.tsx`. Expected: FAIL, `./FilterBar` cannot be resolved.

- [ ] **Step 2: Implement `FilterBar.tsx`**

```tsx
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
      <Drawer opened={open} onClose={sheet.close} position="bottom" size="auto" title={<Text fw={650}>Filter and sort</Text>}>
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
```

- [ ] **Step 3: Implement `PageParts.tsx`**

```tsx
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
```

- [ ] **Step 4: Verify and commit**

Run: `npm test -- --run && npm run build`. Expected: all pass.

```bash
git add -A . && git commit -m "feat(web): page header, filter bar and list states"
```

---

### Task 6: Subnets page

**Files:**
- Create: `web/src/components/SubnetForm.tsx`, `web/src/pages/SubnetsPage.test.tsx`
- Modify: `web/src/pages/SubnetsPage.tsx`, `web/src/pages/rowActions.test.tsx`

**Interfaces:**
- Consumes: everything from Tasks 3 to 5.
- Produces: `SubnetForm { subnet?: Subnet; onDone: () => void; onCancel: () => void }`.

- [ ] **Step 1: Write the failing tests** `SubnetsPage.test.tsx`

```tsx
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { SubnetsPage } from "./SubnetsPage";

const lan = { id: 1, cidr: "10.0.1.0/24", name: "lan", keaSubnetId: 7, scanEnabled: true, createdAt: "2026-01-01T00:00:00Z" };
type Call = { url: string; method: string; body: unknown };

function stub(subnets: unknown[], kea: Response | unknown[] = []) {
  const calls: Call[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    if (init.method !== "GET") calls.push({ url, method: init.method!, body: JSON.parse(init.body as string) });
    if (url === "/api/kea/subnets") return kea instanceof Response ? kea.clone() : new Response(JSON.stringify(kea), { status: 200 });
    return new Response(JSON.stringify(init.method === "GET" ? subnets : {}), { status: 200 });
  }));
  return calls;
}
afterEach(() => vi.unstubAllGlobals());

test("the add form opens from the button and closes when saved", async () => {
  const calls = stub([lan]);
  renderWithProviders(<SubnetsPage />);
  await screen.findByText("10.0.1.0/24");
  expect(screen.queryByLabelText(/CIDR/)).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Add subnet" }));
  const dialog = await screen.findByRole("dialog");
  await userEvent.type(within(dialog).getByLabelText(/CIDR/), "10.0.9.0/24");
  await userEvent.click(within(dialog).getByRole("button", { name: "Add" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls).toEqual([{ url: "/api/subnets", method: "POST", body: { cidr: "10.0.9.0/24", name: "", keaSubnetId: null, scanEnabled: true } }]);
});

test("editing keeps the Kea link even when Kea is down", async () => {
  const calls = stub([lan], new Response(JSON.stringify({ error: "Kea is unreachable" }), { status: 503 }));
  renderWithProviders(<SubnetsPage />);
  await userEvent.click(await screen.findByRole("button", { name: "Edit" }));
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByLabelText(/CIDR/)).toBeDisabled();
  const name = within(dialog).getByLabelText("Name");
  await userEvent.clear(name);
  await userEvent.type(name, "home");
  await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
  await waitFor(() => expect(calls).toHaveLength(1));
  expect(calls[0]).toEqual({ url: "/api/subnets/1", method: "PUT", body: { name: "home", keaSubnetId: 7, scanEnabled: true } });
});

test("deleting asks first and says what is kept", async () => {
  const calls = stub([lan]);
  renderWithProviders(<SubnetsPage />);
  await userEvent.click(await screen.findByRole("button", { name: "Delete" }));
  expect(await screen.findByText(/Kea and AdGuard are not changed/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Delete subnet" }));
  await waitFor(() => expect(calls[0]?.method).toBe("DELETE"));
});

test("an empty page offers both ways to start", async () => {
  stub([]);
  renderWithProviders(<SubnetsPage />);
  expect(await screen.findByText(/No subnets yet/)).toBeInTheDocument();
  expect(screen.getAllByRole("button", { name: "Add subnet" }).length).toBeGreaterThan(0);
  expect(screen.getAllByRole("button", { name: "Import from Kea" }).length).toBeGreaterThan(0);
});
```

In `rowActions.test.tsx` change the subnet expectations to `["DHCP settings", "Edit", "Delete"]` and `["Edit", "Delete"]`.

Run: `npx vitest --run src/pages`. Expected: the new and changed tests FAIL.

- [ ] **Step 2: Implement `SubnetForm.tsx`**

```tsx
import { useState, type FormEvent } from "react";
import { Alert, Select, Stack, Switch, TextInput } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import { useKeaSubnets } from "../api/hooks";
import type { Subnet } from "../api/types";
import { notifyOk } from "../lib/notify";
import { FormActions, useFormBusy } from "./FormModal";

export function SubnetForm({ subnet, onDone, onCancel }: { subnet?: Subnet; onDone: () => void; onCancel: () => void }) {
  const qc = useQueryClient();
  const kea = useKeaSubnets();
  const [cidr, setCidr] = useState(subnet?.cidr ?? "");
  const [name, setName] = useState(subnet?.name ?? "");
  const [keaId, setKeaId] = useState(subnet?.keaSubnetId != null ? String(subnet.keaSubnetId) : null);
  const [scan, setScan] = useState(subnet?.scanEnabled ?? true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useFormBusy();

  const options = (kea.data ?? []).map((k) => ({ value: String(k.id), label: `${k.cidr} (id ${k.id})` }));
  // Keep the current link selectable when Kea can't be reached or no longer has it.
  if (keaId !== null && !options.some((o) => o.value === keaId)) options.push({ value: keaId, label: `Kea subnet ${keaId}` });

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    const values = { name: name.trim(), keaSubnetId: keaId ? Number(keaId) : null, scanEnabled: scan };
    try {
      if (subnet) await api("PUT", `/subnets/${subnet.id}`, values);
      else await api("POST", "/subnets", { cidr: cidr.trim(), ...values });
      await qc.invalidateQueries();
      notifyOk(subnet ? "Subnet updated" : `Subnet ${cidr.trim()} added`);
      onDone();
    } catch (err) {
      setError(describeError(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit}>
      <Stack>
        <TextInput label="CIDR" placeholder="192.168.1.0/24" value={cidr} onChange={(e) => setCidr(e.currentTarget.value)} disabled={!!subnet} required data-autofocus={subnet ? undefined : true} />
        <TextInput label="Name" value={name} onChange={(e) => setName(e.currentTarget.value)} />
        <Select
          label="Kea subnet"
          description={kea.isError ? "Kea can't be reached, so this can't be changed now." : "Needed to show and make reservations"}
          data={options} value={keaId} onChange={setKeaId} disabled={kea.isError} clearable
        />
        <Switch label="Scan this subnet (up to /22)" checked={scan} onChange={(e) => setScan(e.currentTarget.checked)} />
        {error && <Alert color="red">{error}</Alert>}
        <FormActions submit={subnet ? "Save" : "Add"} onCancel={onCancel} busy={busy} />
      </Stack>
    </form>
  );
}
```

- [ ] **Step 3: Rewrite `SubnetsPage.tsx`**

```tsx
import { useState } from "react";
import { Button, Select, Stack, Switch } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api } from "../api/client";
import { useSubnets } from "../api/hooks";
import type { Subnet } from "../api/types";
import { DataList, type Column } from "../components/DataList";
import { FilterBar, shownOf } from "../components/FilterBar";
import { FormModal } from "../components/FormModal";
import { AddIcon, DeleteIcon, EditIcon, ImportIcon, SettingsIcon } from "../components/icons";
import { EmptyState, ListSkeleton, LoadError, PageHeader } from "../components/PageParts";
import { SubnetForm } from "../components/SubnetForm";
import { SubnetSettingsModal } from "../components/SubnetSettingsModal";
import { useSort } from "../components/TableTools";
import { confirmAction } from "../lib/confirm";
import { filterSubnets, subnetSort, type SubnetFilter, type SubnetKey } from "../lib/filters";
import { notifyError, notifyOk } from "../lib/notify";
import { sortRows } from "../lib/table";

export function SubnetsPage() {
  const qc = useQueryClient();
  const subnets = useSubnets();
  const [form, setForm] = useState<Subnet | "new" | null>(null);
  const [settingsFor, setSettingsFor] = useState<number | null>(null);
  const [importing, setImporting] = useState(false);
  const [search, setSearch] = useState("");
  const [kind, setKind] = useState<SubnetFilter>("all");
  const { sort, setSort, toggle } = useSort<SubnetKey>({ key: "cidr", dir: "asc" });

  async function run(action: () => Promise<unknown>, done: string, failed: string) {
    try {
      await action();
      await qc.invalidateQueries();
      notifyOk(done);
    } catch (e) {
      notifyError(e, failed);
    }
  }
  async function importKea() {
    setImporting(true);
    await run(() => api("POST", "/subnets/import-kea"), "Imported subnets from Kea", "Import failed");
    setImporting(false);
  }
  const setScan = (s: Subnet, scanEnabled: boolean) =>
    run(() => api("PUT", `/subnets/${s.id}`, { name: s.name, keaSubnetId: s.keaSubnetId, scanEnabled }), "Subnet updated", "Update failed");
  async function remove(s: Subnet) {
    const ok = await confirmAction({
      title: `Delete ${s.cidr}?`,
      message: "Its scan history and notes are deleted from this app. Kea and AdGuard are not changed.",
      action: "Delete subnet", danger: true,
    });
    if (ok) await run(() => api("DELETE", `/subnets/${s.id}`), "Subnet deleted", "Delete failed");
  }

  const columns: Column<Subnet>[] = [
    { key: "cidr", label: "CIDR", priority: "title", render: (s) => <span className="mono">{s.cidr}</span> },
    { key: "name", label: "Name", priority: "always", render: (s) => s.name },
    { key: "kea", label: "Kea subnet", priority: "always", render: (s) => s.keaSubnetId },
    { key: "scan", label: "Scan", priority: "always", render: (s) => <Switch aria-label={`Scan ${s.cidr}`} checked={s.scanEnabled} onChange={(e) => void setScan(s, e.currentTarget.checked)} /> },
  ];
  const buttons = (
    <>
      <Button variant="default" leftSection={<ImportIcon />} loading={importing} onClick={() => void importKea()}>Import from Kea</Button>
      <Button leftSection={<AddIcon />} onClick={() => setForm("new")}>Add subnet</Button>
    </>
  );
  const all = subnets.data ?? [];
  const shown = sortRows(filterSubnets(all, search, kind), sort, subnetSort);
  return (
    <Stack>
      <PageHeader title="Subnets">{all.length > 0 && buttons}</PageHeader>
      {subnets.isPending ? <ListSkeleton /> : subnets.isError ? <LoadError error={subnets.error} onRetry={() => void subnets.refetch()} /> : all.length === 0 ? (
        <EmptyState message="No subnets yet. Add one, or import them from Kea.">{buttons}</EmptyState>
      ) : (
        <>
          <FilterBar
            search={search} onSearch={setSearch} placeholder="Search CIDR, name, Kea id…"
            active={kind === "all" ? 0 : 1} onClear={() => setKind("all")} count={shownOf(shown.length, all.length)}
            sort={sort} onSort={setSort} sortOptions={columns.map((c) => ({ value: c.key as SubnetKey, label: c.label }))}
            filters={
              <Select
                w={{ base: "100%", sm: 200 }} aria-label="Subnet type" value={kind} allowDeselect={false}
                onChange={(v) => setKind((v as SubnetFilter | null) ?? "all")}
                data={[
                  { value: "all", label: "All subnets" }, { value: "scanned", label: "Scanned" },
                  { value: "notScanned", label: "Not scanned" }, { value: "noKea", label: "No Kea subnet" },
                ]}
              />
            }
          />
          {shown.length === 0 ? <EmptyState message="No subnets match." /> : (
            <DataList
              label="Subnets" rows={shown} rowKey={(s) => String(s.id)} rowName={(s) => s.cidr} columns={columns} sort={sort} onSort={toggle}
              actions={(s) => [
                ...(s.keaSubnetId !== null ? [{ label: "DHCP settings", icon: SettingsIcon, onClick: () => setSettingsFor(s.keaSubnetId) }] : []),
                { label: "Edit", icon: EditIcon, onClick: () => setForm(s) },
                { label: "Delete", icon: DeleteIcon, danger: true, onClick: () => void remove(s) },
              ]}
            />
          )}
        </>
      )}
      {form && (
        <FormModal title={form === "new" ? "Add subnet" : "Edit subnet"} onClose={() => setForm(null)}>
          <SubnetForm subnet={form === "new" ? undefined : form} onDone={() => setForm(null)} onCancel={() => setForm(null)} />
        </FormModal>
      )}
      {settingsFor !== null && <SubnetSettingsModal keaSubnetId={settingsFor} onClose={() => setSettingsFor(null)} />}
    </Stack>
  );
}
```

- [ ] **Step 4: Verify and commit**

Run: `npm test -- --run && npm run build`. Expected: all pass.

```bash
git add -A . && git commit -m "feat(web): add and edit subnets in a form window"
```

---

### Task 7: DNS page and DNS name form

**Files:**
- Create: `web/src/components/DnsNameForm.tsx`
- Modify: `web/src/pages/DnsPage.tsx`, `web/src/pages/DnsPage.test.tsx`

**Interfaces:**
- Produces: `DnsNameForm { target: DnsTarget; domain: string; onDone: () => void; onCancel: () => void }` with `DnsTarget { subnetId: number; hwAddress: string; ipAddress: string; name: string; recreate: boolean }`.

- [ ] **Step 1: Write the failing tests.** Append to `DnsPage.test.tsx`:

```tsx
test("a missing linked name is recreated from a form", async () => {
  const link = { id: 4, keaSubnetId: 1, hwAddress: "aa:bb:cc:00:00:01", ip: "192.168.1.60", dnsName: "tv.lan", createdAt: "" };
  const calls = mockFetch((c) => (c.method === "GET" ? { ...list, brokenLinks: [link] } : {}));
  renderWithProviders(<DnsPage domain="lan" />);
  await userEvent.click(await screen.findByRole("button", { name: "Recreate DNS name" }));
  expect(await screen.findByLabelText(/^Name/)).toHaveValue("tv.lan");
  await userEvent.click(screen.getByRole("button", { name: "Recreate" }));
  await waitFor(() => expect(calls.find((c) => c.method === "POST")).toEqual({
    url: "/api/reservations/1/aa%3Abb%3Acc%3A00%3A00%3A01/dns", method: "POST", body: { dnsName: "tv.lan" },
  }));
});

test("deleting a linked name says which reservation uses it, and Cancel keeps it", async () => {
  const link = { id: 4, keaSubnetId: 1, hwAddress: "aa:bb:cc:00:00:01", ip: "192.168.1.50", dnsName: "nas.lan", createdAt: "" };
  const calls = mockFetch(() => ({ rewrites: [{ domain: "nas.lan", answer: "192.168.1.50", link }], brokenLinks: [] }));
  renderWithProviders(<DnsPage domain="lan" />);
  await userEvent.click(await screen.findByRole("button", { name: "Delete" }));
  expect(await screen.findByText(/belongs to the reservation for aa:bb:cc:00:00:01/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(calls.every((c) => c.method === "GET")).toBe(true);
});
```

Run: `npx vitest --run src/pages/DnsPage.test.tsx`. Expected: the new tests FAIL.

- [ ] **Step 2: Implement `DnsNameForm.tsx`**

```tsx
import { useState, type FormEvent } from "react";
import { Alert, Stack, Text, TextInput } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import { notifyOk } from "../lib/notify";
import { FormActions, useFormBusy } from "./FormModal";
import { fullName } from "./RewriteForm";

export interface DnsTarget { subnetId: number; hwAddress: string; ipAddress: string; name: string; recreate: boolean }

/** Adds or recreates the DNS name linked to a reservation. */
export function DnsNameForm({ target, domain, onDone, onCancel }: { target: DnsTarget; domain: string; onDone: () => void; onCancel: () => void }) {
  const qc = useQueryClient();
  const [name, setName] = useState(target.name);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useFormBusy();

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    const dnsName = fullName(name, domain);
    try {
      await api("POST", `/reservations/${target.subnetId}/${encodeURIComponent(target.hwAddress)}/dns`, { dnsName });
      await qc.invalidateQueries();
      notifyOk(`DNS name ${dnsName} ${target.recreate ? "recreated" : "added"}`);
      onDone();
    } catch (err) {
      setError(describeError(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit}>
      <Stack>
        <Text size="sm">For the reservation <span className="mono">{target.ipAddress}</span> ({target.hwAddress})</Text>
        <TextInput label="Name" description={domain ? `A short name gets .${domain} added` : undefined} value={name} onChange={(e) => setName(e.currentTarget.value)} autoCapitalize="none" required data-autofocus />
        {error && <Alert color="red">{error}</Alert>}
        <FormActions submit={target.recreate ? "Recreate" : "Add"} onCancel={onCancel} busy={busy} />
      </Stack>
    </form>
  );
}
```

- [ ] **Step 3: Rewrite `DnsPage.tsx`**

```tsx
import { useState } from "react";
import { Alert, Badge, Button, Group, Select, Stack, Text } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api } from "../api/client";
import { useDNS } from "../api/hooks";
import type { ClientSyncResult, DNSLink, RewriteView } from "../api/types";
import { DataList, type Column } from "../components/DataList";
import { DnsNameForm, type DnsTarget } from "../components/DnsNameForm";
import { FilterBar, shownOf } from "../components/FilterBar";
import { FormModal } from "../components/FormModal";
import { AddIcon, DeleteIcon, EditIcon, RestoreIcon, SyncIcon, UnlinkIcon } from "../components/icons";
import { EmptyState, ListSkeleton, LoadError, PageHeader } from "../components/PageParts";
import { RewriteForm } from "../components/RewriteForm";
import { useSort } from "../components/TableTools";
import { confirmAction } from "../lib/confirm";
import { clientSyncBlocker } from "../lib/dns";
import { filterRewrites, rewriteSort, type RewriteFilter, type RewriteKey } from "../lib/filters";
import { notifyError, notifyOk } from "../lib/notify";
import { sortRows } from "../lib/table";

const keyOf = (rw: RewriteView) => `${rw.domain}|${rw.answer}`;

const columns: Column<RewriteView>[] = [
  {
    key: "domain", label: "Domain", priority: "title",
    render: (rw) => <Group gap="xs"><span className="wrap">{rw.domain}</span>{rw.enabled === false && <Badge color="gray">Disabled in AdGuard</Badge>}</Group>,
  },
  { key: "answer", label: "Answer", priority: "always", render: (rw) => <span className="mono">{rw.answer}</span> },
  {
    key: "link", label: "Linked to", priority: "always",
    render: (rw) => rw.link && <>Reservation <span className="mono">{rw.link.hwAddress}</span> (subnet {rw.link.keaSubnetId})</>,
  },
];

export function DnsPage({ domain }: { domain: string }) {
  const qc = useQueryClient();
  const dns = useDNS();
  const [form, setForm] = useState<RewriteView | "new" | null>(null);
  const [recreating, setRecreating] = useState<DnsTarget | null>(null);
  const [syncing, setSyncing] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const [kind, setKind] = useState<RewriteFilter>("all");
  const { sort, setSort, toggle } = useSort<RewriteKey>({ key: "domain", dir: "asc" });

  async function run(action: () => Promise<unknown>, done: string, failed: string) {
    try {
      await action();
      await qc.invalidateQueries();
      notifyOk(done);
    } catch (e) {
      notifyError(e, failed);
    }
  }
  async function remove(rw: RewriteView) {
    const ok = await confirmAction({
      title: `Delete ${rw.domain}?`,
      message: rw.link ? `It belongs to the reservation for ${rw.link.hwAddress}. The reservation is kept.` : `It points to ${rw.answer}.`,
      action: "Delete DNS name", danger: true,
    });
    if (ok) await run(() => api("DELETE", "/dns", { domain: rw.domain, answer: rw.answer }), "DNS name deleted", "Delete failed");
  }
  async function syncClient(rw: RewriteView) {
    setSyncing(keyOf(rw));
    try {
      const r = await api<ClientSyncResult>("POST", "/dns/client", { domain: rw.domain, answer: rw.answer });
      notifyOk(
        r.action === "created" ? `AdGuard client ${r.name} created`
        : r.action === "updated" ? `AdGuard client ${r.name} updated`
        : `AdGuard client ${r.name} is already in sync`,
      );
    } catch (e) {
      notifyError(e, "Syncing the AdGuard client failed");
    } finally {
      setSyncing(null);
    }
  }
  const recreate = (l: DNSLink) => setRecreating({ subnetId: l.keaSubnetId, hwAddress: l.hwAddress, ipAddress: l.ip, name: l.dnsName, recreate: true });
  const forget = (l: DNSLink) => run(() => api("DELETE", `/dns/links/${l.id}`), "Link forgotten", "Forgetting failed");

  const add = <Button leftSection={<AddIcon />} onClick={() => setForm("new")}>Add DNS name</Button>;
  const all = dns.data?.rewrites ?? [];
  const broken = dns.data?.brokenLinks ?? [];
  const shown = sortRows(filterRewrites(all, search, kind), sort, rewriteSort);
  return (
    <Stack>
      <PageHeader title="DNS">{dns.isSuccess && add}</PageHeader>
      {broken.length > 0 && (
        <Alert color="orange" title="Linked names missing in AdGuard">
          <Stack gap="sm">
            {broken.map((l) => (
              <Group key={l.id} justify="space-between" gap="xs">
                <Text size="sm" className="wrap">{l.dnsName} → {l.ip} (reservation {l.hwAddress}, subnet {l.keaSubnetId})</Text>
                <Group gap="xs">
                  <Button size="xs" variant="default" leftSection={<UnlinkIcon />} onClick={() => void forget(l)}>Forget link</Button>
                  <Button size="xs" leftSection={<RestoreIcon />} onClick={() => recreate(l)}>Recreate DNS name</Button>
                </Group>
              </Group>
            ))}
          </Stack>
        </Alert>
      )}
      {dns.isPending ? <ListSkeleton /> : dns.isError ? <LoadError error={dns.error} onRetry={() => void dns.refetch()} /> : all.length === 0 ? (
        <EmptyState message="No DNS names yet." />
      ) : (
        <>
          <FilterBar
            search={search} onSearch={setSearch} placeholder="Search name, answer, MAC…"
            active={kind === "all" ? 0 : 1} onClear={() => setKind("all")} count={shownOf(shown.length, all.length)}
            sort={sort} onSort={setSort} sortOptions={columns.map((c) => ({ value: c.key as RewriteKey, label: c.label }))}
            filters={
              <Select
                w={{ base: "100%", sm: 220 }} aria-label="DNS name type" value={kind} allowDeselect={false}
                onChange={(v) => setKind((v as RewriteFilter | null) ?? "all")}
                data={[
                  { value: "all", label: "All names" }, { value: "linked", label: "Linked to a reservation" },
                  { value: "unlinked", label: "Not linked" }, { value: "disabled", label: "Disabled in AdGuard" },
                ]}
              />
            }
          />
          {shown.length === 0 ? <EmptyState message="No DNS names match." /> : (
            <DataList
              label="DNS names" rows={shown} rowKey={keyOf} rowName={(rw) => rw.domain} columns={columns} sort={sort} onSort={toggle}
              actions={(rw) => [
                {
                  label: "Sync client", icon: SyncIcon, blocked: clientSyncBlocker(rw), loading: syncing === keyOf(rw),
                  hint: "Sync client: create or update the AdGuard client with this name and IP", onClick: () => void syncClient(rw),
                },
                { label: "Edit", icon: EditIcon, onClick: () => setForm(rw) },
                { label: "Delete", icon: DeleteIcon, danger: true, onClick: () => void remove(rw) },
              ]}
            />
          )}
        </>
      )}
      {form && (
        <FormModal title={form === "new" ? "Add DNS name" : "Edit DNS name"} onClose={() => setForm(null)}>
          <RewriteForm domain={domain} old={form === "new" ? undefined : form} onDone={() => setForm(null)} onCancel={() => setForm(null)} />
        </FormModal>
      )}
      {recreating && (
        <FormModal title="Recreate DNS name" onClose={() => setRecreating(null)}>
          <DnsNameForm target={recreating} domain={domain} onDone={() => setRecreating(null)} onCancel={() => setRecreating(null)} />
        </FormModal>
      )}
    </Stack>
  );
}
```

- [ ] **Step 4: Verify and commit**

Run: `npm test -- --run && npm run build`. Expected: all pass.

```bash
git add -A . && git commit -m "feat(web): rebuild the DNS page on the shared parts"
```

---

### Task 8: DHCP page and deleting reservations

**Files:**
- Create: `web/src/lib/deleteReservation.ts`, `web/src/pages/DhcpPage.test.tsx`
- Modify: `web/src/pages/DhcpPage.tsx`, `web/src/pages/rowActions.test.tsx`

**Interfaces:**
- Produces: `useDeleteReservation(): (r: Pick<Reservation, "subnetId" | "hwAddress" | "ipAddress" | "dnsName" | "dnsLinkBroken">) => Promise<void>`.

- [ ] **Step 1: Write the failing tests** `DhcpPage.test.tsx`

```tsx
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { DhcpPage } from "./DhcpPage";

const base = { subnetId: 1, hwAddress: "aa:bb:cc:00:00:01", identifierType: "hw-address", identifier: "aa:bb:cc:00:00:01", readOnly: false, dnsLinkBroken: false, ipAddress: "10.0.1.10", hostname: "nas" };

async function open(reservation: object) {
  const calls: { url: string; method: string; body: unknown }[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    if (init.method !== "GET") calls.push({ url, method: init.method!, body: JSON.parse(init.body as string) });
    const data = init.method !== "GET" ? {} : url === "/api/reservations" ? { reservations: [{ ...base, ...reservation }] } : [];
    return new Response(JSON.stringify(data), { status: 200 });
  }));
  renderWithProviders(<DhcpPage domain="lan" />);
  await userEvent.click(screen.getByRole("tab", { name: "Reservations" }));
  await screen.findByText("10.0.1.10");
  return calls;
}
const url = "/api/reservations/1/aa%3Abb%3Acc%3A00%3A00%3A01";
afterEach(() => vi.unstubAllGlobals());

test("one dialog deletes a reservation and, if asked, its DNS name", async () => {
  const calls = await open({ dnsName: "nas.lan" });
  await userEvent.click(screen.getByRole("button", { name: "Delete" }));
  await userEvent.click(await screen.findByLabelText("Also delete the DNS name nas.lan"));
  await userEvent.click(screen.getByRole("button", { name: "Delete reservation" }));
  await waitFor(() => expect(calls).toEqual([{ url, method: "DELETE", body: { expectedIpAddress: "10.0.1.10", deleteDns: true } }]));
});

test("no DNS question when there is no working DNS name", async () => {
  const calls = await open({ dnsName: "nas.lan", dnsLinkBroken: true });
  await userEvent.click(screen.getByRole("button", { name: "Delete" }));
  await screen.findByRole("button", { name: "Delete reservation" });
  expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Delete reservation" }));
  await waitFor(() => expect(calls[0].body).toEqual({ expectedIpAddress: "10.0.1.10", deleteDns: false }));
});

test("a DNS name is added from a form with a suggestion", async () => {
  const calls = await open({ dnsName: "" });
  await userEvent.click(screen.getByRole("button", { name: "Add DNS name" }));
  expect(await screen.findByLabelText(/^Name/)).toHaveValue("nas.lan");
  await userEvent.click(screen.getByRole("button", { name: "Add" }));
  await waitFor(() => expect(calls).toEqual([{ url: `${url}/dns`, method: "POST", body: { dnsName: "nas.lan" } }]));
});
```

In `rowActions.test.tsx` rename the expected labels to "Add DNS name", "Edit DNS name" and "Recreate DNS name".

Run: `npx vitest --run src/pages`. Expected: the new and changed tests FAIL.

- [ ] **Step 2: Implement `lib/deleteReservation.ts`**

```ts
import { useQueryClient } from "@tanstack/react-query";
import { api } from "../api/client";
import type { MutationResult, Reservation } from "../api/types";
import { confirmAction } from "./confirm";
import { notifyError, notifyOk, notifyWarn } from "./notify";

type Target = Pick<Reservation, "subnetId" | "hwAddress" | "ipAddress" | "dnsName" | "dnsLinkBroken">;

/** Asks, then deletes a reservation and optionally its linked DNS name. */
export function useDeleteReservation() {
  const qc = useQueryClient();
  return async (r: Target) => {
    const hasDns = !!r.dnsName && !r.dnsLinkBroken;
    const answer = await confirmAction({
      title: `Delete the reservation ${r.ipAddress}?`,
      message: `${r.hwAddress} keeps this address until its lease runs out.`,
      checkbox: hasDns ? `Also delete the DNS name ${r.dnsName}` : undefined,
      action: "Delete reservation", danger: true,
    });
    if (!answer) return;
    try {
      const res = await api<MutationResult>("DELETE", `/reservations/${r.subnetId}/${encodeURIComponent(r.hwAddress)}`, {
        expectedIpAddress: r.ipAddress,
        deleteDns: hasDns && answer.checked,
      });
      await qc.invalidateQueries();
      if (res.dnsError) notifyWarn("Reservation deleted, but the DNS name was not", res.dnsError);
      else notifyOk("Reservation deleted");
    } catch (e) {
      notifyError(e, "Delete failed");
    }
  };
}
```

- [ ] **Step 3: Rewrite `DhcpPage.tsx`**

```tsx
import { useState } from "react";
import { Alert, Badge, Button, Group, Select, Stack, Tabs } from "@mantine/core";
import { useKeaSubnets, useLeases, useReservations } from "../api/hooks";
import type { Lease, Reservation } from "../api/types";
import { DataList, type Column } from "../components/DataList";
import { DnsNameForm, type DnsTarget } from "../components/DnsNameForm";
import { FilterBar, shownOf } from "../components/FilterBar";
import { FormModal } from "../components/FormModal";
import { AddIcon, AddLinkIcon, BookmarkAddIcon, DeleteIcon, DnsIcon, EditIcon, RestoreIcon } from "../components/icons";
import { EmptyState, ListSkeleton, LoadError, PageHeader } from "../components/PageParts";
import { ReservationForm } from "../components/ReservationForm";
import { RewriteForm } from "../components/RewriteForm";
import { useSort } from "../components/TableTools";
import { useDeleteReservation } from "../lib/deleteReservation";
import { suggestDnsName } from "../lib/dns";
import {
  filterLeases, filterReservations, leaseSort, reservationSort, subnetIds,
  type LeaseFilter, type LeaseKey, type ReservationFilter, type ReservationKey,
} from "../lib/filters";
import { formatTime } from "../lib/format";
import { sortRows } from "../lib/table";

function SubnetSelect({ ids, value, onChange }: { ids: number[]; value: number | null; onChange: (v: number | null) => void }) {
  return (
    <Select
      w={{ base: "100%", sm: 160 }} aria-label="Subnet" placeholder="All subnets" clearable
      data={ids.map((id) => ({ value: String(id), label: `Subnet ${id}` }))}
      value={value === null ? null : String(value)} onChange={(v) => onChange(v === null ? null : Number(v))}
    />
  );
}

export function DhcpPage({ domain }: { domain: string }) {
  const [tab, setTab] = useState<string | null>("leases");
  const [adding, setAdding] = useState(false);
  return (
    <Stack>
      <PageHeader title="DHCP">
        {tab === "reservations" && <Button leftSection={<AddIcon />} onClick={() => setAdding(true)}>Add reservation</Button>}
      </PageHeader>
      <Tabs value={tab} onChange={setTab} keepMounted={false}>
        <Tabs.List>
          <Tabs.Tab value="leases">Leases</Tabs.Tab>
          <Tabs.Tab value="reservations">Reservations</Tabs.Tab>
        </Tabs.List>
        <Tabs.Panel value="leases" pt="md"><LeasesTab domain={domain} /></Tabs.Panel>
        <Tabs.Panel value="reservations" pt="md"><ReservationsTab domain={domain} adding={adding} onAdded={() => setAdding(false)} /></Tabs.Panel>
      </Tabs>
    </Stack>
  );
}

const leaseColumns: Column<Lease>[] = [
  { key: "ip", label: "IP", priority: "title", render: (l) => <span className="mono">{l.ipAddress}</span> },
  { key: "hostname", label: "Hostname", priority: "always", render: (l) => l.hostname },
  { key: "mac", label: "MAC", priority: "always", render: (l) => <span className="mono">{l.hwAddress}</span> },
  { key: "subnet", label: "Subnet", priority: "wide", render: (l) => l.subnetId },
  { key: "expires", label: "Expires", priority: "always", render: (l) => formatTime(l.expires) },
  { key: "reserved", label: "Reserved", priority: "always", sortable: false, render: (l) => l.reserved && <Badge color="violet">Reserved</Badge> },
];

function LeasesTab({ domain }: { domain: string }) {
  const leases = useLeases();
  const keaSubnets = useKeaSubnets();
  const [convert, setConvert] = useState<Lease | null>(null);
  const [search, setSearch] = useState("");
  const [subnetId, setSubnetId] = useState<number | null>(null);
  const [kind, setKind] = useState<LeaseFilter>("all");
  const { sort, setSort, toggle } = useSort<LeaseKey>({ key: "ip", dir: "asc" });

  if (leases.isPending) return <ListSkeleton />;
  if (leases.isError) return <LoadError error={leases.error} onRetry={() => void leases.refetch()} />;
  if (leases.data.length === 0) return <EmptyState message="No active leases." />;
  const shown = sortRows(filterLeases(leases.data, search, subnetId, kind), sort, leaseSort);
  return (
    <Stack>
      <FilterBar
        search={search} onSearch={setSearch} placeholder="Search IP, MAC, hostname…"
        active={(subnetId === null ? 0 : 1) + (kind === "all" ? 0 : 1)} onClear={() => { setSubnetId(null); setKind("all"); }}
        count={shownOf(shown.length, leases.data.length)} sort={sort} onSort={setSort}
        sortOptions={leaseColumns.filter((c) => c.sortable !== false).map((c) => ({ value: c.key as LeaseKey, label: c.label }))}
        filters={
          <>
            <SubnetSelect ids={subnetIds(leases.data)} value={subnetId} onChange={setSubnetId} />
            <Select
              w={{ base: "100%", sm: 180 }} aria-label="Lease type" value={kind} allowDeselect={false}
              onChange={(v) => setKind((v as LeaseFilter | null) ?? "all")}
              data={[{ value: "all", label: "All leases" }, { value: "dynamic", label: "Not reserved" }, { value: "reserved", label: "Reserved" }]}
            />
          </>
        }
      />
      {shown.length === 0 ? <EmptyState message="No leases match." /> : (
        <DataList
          label="Leases" rows={shown} rowKey={(l) => `${l.subnetId}-${l.ipAddress}`} rowName={(l) => l.ipAddress} columns={leaseColumns} sort={sort} onSort={toggle}
          actions={(l) => (l.reserved ? [] : [{ label: "Convert to reserved", icon: BookmarkAddIcon, onClick: () => setConvert(l) }])}
        />
      )}
      {convert && (
        <FormModal title="Convert to reserved" onClose={() => setConvert(null)}>
          <ReservationForm
            keaSubnets={keaSubnets.data ?? []} domain={domain}
            initial={{ subnetId: convert.subnetId, hwAddress: convert.hwAddress, ipAddress: convert.ipAddress, hostname: convert.hostname, dnsName: convert.suggestedDnsName }}
            onDone={() => setConvert(null)} onCancel={() => setConvert(null)}
          />
        </FormModal>
      )}
    </Stack>
  );
}

const reservationColumns: Column<Reservation>[] = [
  { key: "ip", label: "IP", priority: "title", render: (r) => <span className="mono">{r.ipAddress}</span> },
  { key: "hostname", label: "Hostname", priority: "always", render: (r) => r.hostname },
  { key: "identifier", label: "Identifier", priority: "always", render: (r) => <span className="mono">{r.readOnly ? `${r.identifierType} ${r.identifier}` : r.hwAddress}</span> },
  {
    key: "dns", label: "DNS name", priority: "always",
    render: (r) => r.dnsName && <Group gap="xs"><span className="wrap">{r.dnsName}</span>{r.dnsLinkBroken && <Badge color="red">Missing in AdGuard</Badge>}</Group>,
  },
  { key: "subnet", label: "Subnet", priority: "wide", render: (r) => r.subnetId },
];

function ReservationsTab({ domain, adding, onAdded }: { domain: string; adding: boolean; onAdded: () => void }) {
  const list = useReservations();
  const keaSubnets = useKeaSubnets();
  const remove = useDeleteReservation();
  const [editing, setEditing] = useState<Reservation | null>(null);
  const [editingDns, setEditingDns] = useState<Reservation | null>(null);
  const [addingDns, setAddingDns] = useState<DnsTarget | null>(null);
  const [search, setSearch] = useState("");
  const [subnetId, setSubnetId] = useState<number | null>(null);
  const [kind, setKind] = useState<ReservationFilter>("all");
  const { sort, setSort, toggle } = useSort<ReservationKey>({ key: "ip", dir: "asc" });

  const dnsAction = (r: Reservation) => {
    if (r.dnsName && !r.dnsLinkBroken) return { label: "Edit DNS name", icon: DnsIcon, onClick: () => setEditingDns(r) };
    const target = { subnetId: r.subnetId, hwAddress: r.hwAddress, ipAddress: r.ipAddress, name: r.dnsName || suggestDnsName(r.hostname, domain), recreate: r.dnsLinkBroken };
    return { label: r.dnsLinkBroken ? "Recreate DNS name" : "Add DNS name", icon: r.dnsLinkBroken ? RestoreIcon : AddLinkIcon, onClick: () => setAddingDns(target) };
  };

  if (list.isPending) return <ListSkeleton />;
  if (list.isError) return <LoadError error={list.error} onRetry={() => void list.refetch()} />;
  const all = list.data.reservations;
  const shown = sortRows(filterReservations(all, search, subnetId, kind), sort, reservationSort);
  return (
    <Stack>
      {list.data.dnsError && <Alert color="orange" title="AdGuard can't be reached">DNS links can't be checked right now: {list.data.dnsError}</Alert>}
      {all.length === 0 ? <EmptyState message="No reservations yet." /> : (
        <>
          <FilterBar
            search={search} onSearch={setSearch} placeholder="Search MAC, IP, hostname, DNS name…"
            active={(subnetId === null ? 0 : 1) + (kind === "all" ? 0 : 1)} onClear={() => { setSubnetId(null); setKind("all"); }}
            count={shownOf(shown.length, all.length)} sort={sort} onSort={setSort}
            sortOptions={reservationColumns.map((c) => ({ value: c.key as ReservationKey, label: c.label }))}
            filters={
              <>
                <SubnetSelect ids={subnetIds(all)} value={subnetId} onChange={setSubnetId} />
                <Select
                  w={{ base: "100%", sm: 220 }} aria-label="Reservation type" value={kind} allowDeselect={false}
                  onChange={(v) => setKind((v as ReservationFilter | null) ?? "all")}
                  data={[
                    { value: "all", label: "All reservations" }, { value: "withDns", label: "With a DNS name" },
                    { value: "withoutDns", label: "Without a DNS name" }, { value: "broken", label: "DNS missing in AdGuard" },
                    { value: "readOnly", label: "Read-only" },
                  ]}
                />
              </>
            }
          />
          {shown.length === 0 ? <EmptyState message="No reservations match." /> : (
            <DataList
              label="Reservations" rows={shown} rowKey={(r) => `${r.subnetId}-${r.identifierType}-${r.identifier}-${r.ipAddress}`} rowName={(r) => r.ipAddress}
              columns={reservationColumns} sort={sort} onSort={toggle}
              readOnly={(r) => (r.readOnly ? `Identified by ${r.identifierType}, not a MAC address. Change it in Kea directly.` : null)}
              actions={(r) => [
                dnsAction(r),
                { label: "Edit", icon: EditIcon, onClick: () => setEditing(r) },
                { label: "Delete", icon: DeleteIcon, danger: true, onClick: () => void remove(r) },
              ]}
            />
          )}
        </>
      )}
      {adding && (
        <FormModal title="Add reservation" onClose={onAdded}>
          <ReservationForm keaSubnets={keaSubnets.data ?? []} domain={domain} onDone={onAdded} onCancel={onAdded} />
        </FormModal>
      )}
      {editing && (
        <FormModal title="Edit reservation" onClose={() => setEditing(null)}>
          <ReservationForm keaSubnets={keaSubnets.data ?? []} domain={domain} edit={editing} onDone={() => setEditing(null)} onCancel={() => setEditing(null)} />
        </FormModal>
      )}
      {editingDns && (
        <FormModal title="Edit DNS name" onClose={() => setEditingDns(null)}>
          <RewriteForm domain={domain} old={{ domain: editingDns.dnsName, answer: editingDns.ipAddress }} onDone={() => setEditingDns(null)} onCancel={() => setEditingDns(null)} />
        </FormModal>
      )}
      {addingDns && (
        <FormModal title={addingDns.recreate ? "Recreate DNS name" : "Add DNS name"} onClose={() => setAddingDns(null)}>
          <DnsNameForm target={addingDns} domain={domain} onDone={() => setAddingDns(null)} onCancel={() => setAddingDns(null)} />
        </FormModal>
      )}
    </Stack>
  );
}
```

- [ ] **Step 4: Verify and commit**

Run: `npm test -- --run && npm run build`. Expected: all pass.

```bash
git add -A . && git commit -m "feat(web): rebuild the DHCP page on the shared parts"
```

---

### Task 9: IP Map and host panel

**Files:**
- Create: `web/src/lib/freeRuns.ts`, `web/src/lib/freeRuns.test.ts`, `web/src/pages/IPMapPage.test.tsx`
- Modify: `web/src/components/IPTable.tsx`, `web/src/components/IPTable.test.tsx`, `web/src/components/HostPanel.tsx`, `web/src/components/HostPanel.test.tsx`, `web/src/pages/IPMapPage.tsx`, `web/src/components/RowAction.tsx`, `web/src/components/TableTools.tsx`, `web/src/components/StatusBadge.tsx`

**Interfaces:**
- Produces:
  - `type MapRow = { kind: "entry"; entry: IPEntry } | { kind: "run"; key: string; first: string; last: string; count: number; open: boolean }`
  - `splitFree(entries: IPEntry[], statuses: Status[], search: string): { known: IPEntry[]; free: IPEntry[] }`
  - `groupFree(entries: IPEntry[], o: { byIp: boolean; searching: boolean; open: ReadonlySet<string> }): MapRow[]`; `entries` are already sorted
  - `IPTable { entries; searching: boolean; sort; onSort; onSelect }`, `IPKey`, `ipColumns`

- [ ] **Step 1: Write the failing test** `freeRuns.test.ts`

```ts
import type { IPEntry } from "../api/types";
import { groupFree, splitFree, type MapRow } from "./freeRuns";

const entry = (n: number, extra: Partial<IPEntry> = {}): IPEntry => ({
  ip: `10.0.0.${n}`, status: "free", alive: false, rttMs: null, mac: "", hostname: "", dnsNames: null,
  firstSeen: null, lastSeen: null, leaseExpires: null, label: "", note: "", ...extra,
});
const opts = { byIp: true, searching: false, open: new Set<string>() };
const show = (rows: MapRow[]) => rows.map((r) => (r.kind === "run" ? `${r.first}-${r.last} (${r.count})${r.open ? " open" : ""}` : r.entry.ip));

test("plain free addresses are split off; status filters leave them alone, search does not", () => {
  const list = [entry(1), entry(2, { note: "spare" }), entry(3, { status: "reserved" }), entry(4, { status: "dhcp" })];
  const ips = (s: ReturnType<typeof splitFree>) => [s.known.map((e) => e.ip), s.free.map((e) => e.ip)];
  expect(ips(splitFree(list, [], ""))).toEqual([["10.0.0.2", "10.0.0.3", "10.0.0.4"], ["10.0.0.1"]]);
  expect(ips(splitFree(list, ["dhcp"], ""))).toEqual([["10.0.0.4"], ["10.0.0.1"]]);
  expect(ips(splitFree(list, [], "10.0.0.1"))).toEqual([[], ["10.0.0.1"]]);
});

test("three or more free addresses in a row become one row", () => {
  const list = [entry(1), entry(2), entry(3), entry(4, { status: "reserved" }), entry(5), entry(6)];
  expect(show(groupFree(list, opts))).toEqual(["10.0.0.1-10.0.0.3 (3)", "10.0.0.4", "10.0.0.5", "10.0.0.6"]);
});

test("free addresses that carry information always show", () => {
  const list = [entry(1), entry(2), entry(3, { dnsNames: ["router.lan"] }), entry(4, { label: "x" }), entry(5, { note: "x" }), entry(6, { lastSeen: "2026-01-01T00:00:00Z" })];
  expect(show(groupFree(list, opts))).toEqual(list.map((e) => e.ip));
});

test("a gap in the addresses ends a run, and descending order works", () => {
  expect(show(groupFree([entry(1), entry(2), entry(3), entry(7), entry(8)], opts))).toEqual(["10.0.0.1-10.0.0.3 (3)", "10.0.0.7", "10.0.0.8"]);
  expect(show(groupFree([entry(9), entry(3), entry(2), entry(1)], opts))).toEqual(["10.0.0.9", "10.0.0.1-10.0.0.3 (3)"]);
});

test("an open run is followed by its addresses", () => {
  expect(show(groupFree([entry(1), entry(2), entry(3)], { ...opts, open: new Set(["10.0.0.1"]) })))
    .toEqual(["10.0.0.1-10.0.0.3 (3) open", "10.0.0.1", "10.0.0.2", "10.0.0.3"]);
});

test("searching lists every match, and other sort orders put runs last", () => {
  const list = [entry(1), entry(2), entry(3)];
  expect(show(groupFree(list, { ...opts, searching: true }))).toEqual(list.map((e) => e.ip));
  expect(show(groupFree([entry(2), entry(3), entry(1), entry(9, { status: "dhcp" })], { ...opts, byIp: false }))).toEqual(["10.0.0.9", "10.0.0.1-10.0.0.3 (3)"]);
});
```

Run: `npx vitest --run src/lib/freeRuns.test.ts`. Expected: FAIL, `./freeRuns` cannot be resolved.

- [ ] **Step 2: Implement `freeRuns.ts`**

```ts
import type { IPEntry, Status } from "../api/types";
import { filterEntries } from "./status";
import { ipToNumber } from "./table";

export type MapRow =
  | { kind: "entry"; entry: IPEntry }
  | { kind: "run"; key: string; first: string; last: string; count: number; open: boolean };

const MIN_RUN = 3;
const num = (e: IPEntry) => ipToNumber(e.ip) ?? NaN;

/** Free, and nothing else is known about it. */
const isPlainFree = (e: IPEntry) => e.status === "free" && !e.dnsNames?.length && !e.label && !e.note && !e.lastSeen;

/**
 * The matching addresses, with the plain free ones apart: the page hides those until asked.
 * The status filter is only about known addresses.
 */
export function splitFree(entries: IPEntry[], statuses: Status[], search: string) {
  return {
    known: filterEntries(entries.filter((e) => !isPlainFree(e)), statuses, search),
    free: filterEntries(entries.filter(isPlainFree), [], search),
  };
}

/** Collapses runs of plain free addresses. A run is identified by its lowest address. */
export function groupFree(entries: IPEntry[], o: { byIp: boolean; searching: boolean; open: ReadonlySet<string> }): MapRow[] {
  if (o.searching) return entries.map((entry) => ({ kind: "entry", entry }));
  const list = o.byIp
    ? entries
    : [...entries.filter((e) => !isPlainFree(e)), ...entries.filter(isPlainFree).sort((a, b) => num(a) - num(b))];
  const rows: MapRow[] = [];
  let run: IPEntry[] = [];
  const flush = () => {
    if (run.length >= MIN_RUN) {
      const [first, last] = num(run[0]) < num(run[run.length - 1]) ? [run[0].ip, run[run.length - 1].ip] : [run[run.length - 1].ip, run[0].ip];
      const open = o.open.has(first);
      rows.push({ kind: "run", key: first, first, last, count: run.length, open });
      if (!open) run = [];
    }
    rows.push(...run.map((entry) => ({ kind: "entry" as const, entry })));
    run = [];
  };
  for (const e of list) {
    if (!isPlainFree(e)) {
      flush();
      rows.push({ kind: "entry", entry: e });
      continue;
    }
    if (run.length > 0 && Math.abs(num(e) - num(run[run.length - 1])) !== 1) flush();
    run.push(e);
  }
  flush();
  return rows;
}
```

- [ ] **Step 3: Update the component tests, then the components**

In `IPTable.test.tsx` render through a wrapper that owns the sort, and use it in the three tests instead of `IPTable`:

```tsx
function Harness({ entries, onSelect = () => {} }: { entries: IPEntry[]; onSelect?: (e: IPEntry) => void }) {
  const { sort, toggle } = useSort<IPKey>({ key: "ip", dir: "asc" });
  return <IPTable entries={entries} searching={false} sort={sort} onSort={toggle} onSelect={onSelect} />;
}

test("a free range opens in place and closes again", async () => {
  const onSelect = vi.fn();
  renderWithProviders(<Harness entries={[entry("10.0.0.1", "free"), entry("10.0.0.2", "free"), entry("10.0.0.3", "free")]} onSelect={onSelect} />);
  expect(screen.queryByText("10.0.0.2")).not.toBeInTheDocument();
  const range = screen.getByRole("button", { name: /10\.0\.0\.1 – 10\.0\.0\.3.*3 free/ });
  await userEvent.click(range);
  expect(range).toHaveAttribute("aria-expanded", "true");
  await userEvent.click(screen.getByText("10.0.0.2"));
  expect(onSelect).toHaveBeenCalledOnce();
  await userEvent.click(range);
  expect(screen.queryByText("10.0.0.2")).not.toBeInTheDocument();
});
```

`IPTable.tsx`:

```tsx
import { useState } from "react";
import { Badge, Group, Text, UnstyledButton } from "@mantine/core";
import type { IPEntry } from "../api/types";
import { formatTime } from "../lib/format";
import { groupFree, type MapRow } from "../lib/freeRuns";
import { STATUSES } from "../lib/status";
import { ipToNumber, sortRows, timeSortValue, type Sort } from "../lib/table";
import { DataList, type Column } from "./DataList";
import { CollapseIcon, ExpandIcon } from "./icons";
import { EmptyState } from "./PageParts";
import { StatusBadge } from "./StatusBadge";

export type IPKey = "ip" | "status" | "ping" | "mac" | "hostname" | "dns" | "lastSeen" | "label";

const sortBy: Record<IPKey, (e: IPEntry) => string | number | null> = {
  ip: (e) => ipToNumber(e.ip),
  status: (e) => STATUSES.indexOf(e.status),
  ping: (e) => (e.alive ? e.rttMs : null),
  mac: (e) => e.mac,
  hostname: (e) => e.hostname,
  dns: (e) => (e.dnsNames ?? []).join(", "),
  lastSeen: (e) => timeSortValue(e.lastSeen),
  label: (e) => e.label,
};

const col = (key: IPKey, label: string, priority: Column<MapRow>["priority"], show: (e: IPEntry) => React.ReactNode): Column<MapRow> =>
  ({ key, label, priority, render: (r) => (r.kind === "entry" ? show(r.entry) : null) });

export const ipColumns: Column<MapRow>[] = [
  col("ip", "IP", "title", (e) => <span className="mono">{e.ip}</span>),
  col("status", "Status", "always", (e) => <StatusBadge status={e.status} />),
  col("hostname", "Hostname", "always", (e) => e.hostname),
  col("dns", "DNS names", "always", (e) => (e.dnsNames ?? []).join(", ")),
  col("mac", "MAC", "always", (e) => e.mac && <span className="mono">{e.mac}</span>),
  col("ping", "Ping", "wide", (e) => e.alive && e.rttMs !== null && `${e.rttMs.toFixed(1)} ms`),
  col("lastSeen", "Last seen", "wide", (e) => e.lastSeen && formatTime(e.lastSeen)),
  col("label", "Label", "wide", (e) => e.label),
];

interface Props { entries: IPEntry[]; searching: boolean; sort: Sort<IPKey> | null; onSort: (k: IPKey) => void; onSelect: (e: IPEntry) => void }

export function IPTable({ entries, searching, sort, onSort, onSelect }: Props) {
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  if (entries.length === 0) return <EmptyState message="No addresses match." />; // the page offers more
  const toggle = (key: string) => setOpen((s) => {
    const next = new Set(s);
    if (!next.delete(key)) next.add(key);
    return next;
  });
  return (
    <DataList<MapRow, IPKey>
      label="Addresses" columns={ipColumns} sort={sort} onSort={onSort}
      rows={groupFree(sortRows(entries, sort, sortBy), { byIp: sort?.key === "ip", searching, open })}
      rowKey={(r) => (r.kind === "run" ? `run-${r.key}` : r.entry.ip)}
      rowName={(r) => (r.kind === "run" ? r.first : r.entry.ip)}
      onOpen={(r) => r.kind === "entry" && onSelect(r.entry)}
      group={(r) => r.kind === "run" && (
        <UnstyledButton w="100%" mih={44} px="md" py="xs" aria-expanded={r.open} onClick={() => toggle(r.key)}>
          <Group justify="space-between" wrap="nowrap">
            <Group gap="sm"><Text span size="sm" className="mono" c="dimmed">{r.first} – {r.last}</Text><Badge color="gray">{r.count} free</Badge></Group>
            {r.open ? <CollapseIcon size={20} /> : <ExpandIcon size={20} />}
          </Group>
        </UnstyledButton>
      )}
    />
  );
}
```

Add `import type { ReactNode } from "react";` and use `ReactNode` instead of `React.ReactNode`. Drop `variant="light"` from `StatusBadge` (now the theme default).

First the page test, `src/pages/IPMapPage.test.tsx`:

```tsx
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import type { IPEntry } from "../api/types";
import { renderWithProviders, setScreen } from "../test/render";
import { IPMapPage } from "./IPMapPage";

const entry = (n: number, extra: Partial<IPEntry> = {}): IPEntry => ({
  ip: `10.0.0.${n}`, status: "free", alive: false, rttMs: null, mac: "", hostname: "", dnsNames: null,
  firstSeen: null, lastSeen: null, leaseExpires: null, label: "", note: "", ...extra,
});
const subnet = { id: 1, cidr: "10.0.0.0/24", name: "lan", keaSubnetId: 1, scanEnabled: true, createdAt: "" };

function open(entries: IPEntry[]) {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => new Response(JSON.stringify(
    url === "/api/subnets" ? [subnet]
    : url === "/api/subnets/1/ipmap" ? { subnet, entries, lastScan: null, truncated: false }
    : url === "/api/reservations" ? { reservations: [] } : [],
  ), { status: 200 })));
  renderWithProviders(<MemoryRouter><IPMapPage domain="lan" /></MemoryRouter>);
}
afterEach(() => vi.unstubAllGlobals());

test.each(["wide", "phone"] as const)("%s: free addresses are hidden until one press shows them", async (size) => {
  setScreen(size);
  open([entry(1), entry(2, { label: "spare" }), entry(3, { status: "reserved" })]);
  expect(await screen.findByText("10.0.0.3")).toBeInTheDocument();
  expect(screen.getByText("10.0.0.2")).toBeInTheDocument(); // free, but it has a label
  expect(screen.queryByText("10.0.0.1")).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Show free (1)" }));
  expect(screen.getByText("10.0.0.1")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Hide free" }));
  expect(screen.queryByText("10.0.0.1")).not.toBeInTheDocument();
});

test("searching for a hidden free address offers to show it", async () => {
  open([entry(1), entry(3, { status: "reserved" })]);
  await screen.findByText("10.0.0.3");
  await userEvent.type(screen.getByRole("textbox", { name: "Search" }), "10.0.0.1");
  expect(screen.getByText("Only free addresses match, and they are hidden.")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Show free (1)" }));
  expect(screen.getByText("10.0.0.1")).toBeInTheDocument();
});
```

`IPMapPage.tsx`: replace the `entries` constant with:

```tsx
const [showFree, setShowFree] = useState(false); // with the other state, above the early returns
```

```tsx
const { known, free } = splitFree(m?.entries ?? [], statuses as Status[], search);
const knownTotal = splitFree(m?.entries ?? [], [], "").known.length;
const entries = showFree ? [...known, ...free] : known; // IPTable sorts them
const freeButton = (free.length > 0 || showFree) && (
  <Button
    variant="default" leftSection={showFree ? <CollapseIcon /> : <ExpandIcon />} aria-pressed={showFree}
    onClick={() => setShowFree((v) => !v)}
  >
    {showFree ? "Hide free" : `Show free (${free.length})`}
  </Button>
);
```

Keep the queries, `selected`, the scan mutation and the three alerts. Replace the rest of the returned page with:

```tsx
<Stack>
  <PageHeader title="IP Map">
    <Button leftSection={<ScanIcon />} onClick={() => selectedId !== null && scan.mutate(selectedId)} loading={scan.isPending}>Scan now</Button>
  </PageHeader>
  <Group gap="sm">
    <Select
      aria-label="Subnet" w={{ base: "100%", sm: 320 }} allowDeselect={false}
      data={subnets.data.map((s) => ({ value: String(s.id), label: s.name ? `${s.name} (${s.cidr})` : s.cidr }))}
      value={selectedId !== null ? String(selectedId) : null}
      onChange={(v) => { if (v) { setSelectedId(Number(v)); setSelectedIp(null); } }}
    />
    <Text size="sm" c="dimmed">
      {last ? `Last scan ${formatTime(last.finishedAt ?? last.startedAt)}: ${last.error ? `failed (${last.error})` : `${last.aliveCount} answered`}` : "Never scanned"}
    </Text>
  </Group>
  {/* the three existing alerts stay here */}
  <FilterBar
    search={search} onSearch={setSearch} placeholder="Search IP, MAC, name, note…"
    active={statuses.length} onClear={() => setStatuses([])} count={m ? shownOf(known.length, knownTotal) : null}
    sort={sort} onSort={setSort} sortOptions={ipColumns.map((c) => ({ value: c.key as IPKey, label: c.label }))}
    filters={
      <Chip.Group multiple value={statuses} onChange={setStatuses}>
        <Group gap="xs">
          {STATUSES.filter((s) => s !== "free").map((s) => <Chip key={s} value={s} size="sm">{statusLabel[s]}{counts ? ` (${counts[s]})` : ""}</Chip>)}
        </Group>
      </Chip.Group>
    }
  />
  {map.isError ? <LoadError error={map.error} onRetry={() => void map.refetch()} /> : !m ? <ListSkeleton /> : entries.length === 0 && free.length > 0 ? (
    <EmptyState message={search.trim() ? "Only free addresses match, and they are hidden." : "No addresses in use match."}>{freeButton}</EmptyState>
  ) : (
    <>
      {freeButton && <Group>{freeButton}</Group>}
      <IPTable key={m.subnet.id} entries={entries} searching={search.trim() !== ""} sort={sort} onSort={toggle} onSelect={(e) => setSelectedIp(e.ip)} />
    </>
  )}
  {m && <HostPanel entry={selected} subnet={m.subnet} domain={domain} keaError={m.keaError} dnsError={m.dnsError} onClose={() => setSelectedIp(null)} />}
</Stack>
```

with `const { sort, setSort, toggle } = useSort<IPKey>({ key: "ip", dir: "asc" });`. Before it, use `<ListSkeleton />` and `<LoadError …>` for the subnet query, and for no subnets:

```tsx
<Stack>
  <PageHeader title="IP Map" />
  <EmptyState message="No subnets yet. Add one, or import them from Kea."><Button component={Link} to="/subnets">Go to Subnets</Button></EmptyState>
</Stack>
```

- [ ] **Step 4: Host panel tests.** In `HostPanel.test.tsx` replace the last two tests:

```tsx
const reserved: IPEntry = { ...entry, status: "reserved", mac: "aa:bb:cc:00:01:51", dnsNames: ["tv.lan", "other.lan"] };

function stubReserved() {
  const calls: { url: string; method: string; body: unknown }[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    calls.push({ url, method: init.method ?? "GET", body: init.body ? JSON.parse(init.body as string) : undefined });
    const list = { reservations: [{ subnetId: 1, hwAddress: "aa:bb:cc:00:01:51", ipAddress: "192.168.1.9", dnsName: "tv.lan", dnsLinkBroken: false }] };
    return new Response(JSON.stringify(init.method === "DELETE" ? {} : url === "/api/reservations" ? list : []), { status: 200 });
  }));
  return calls;
}

test("deleting a reservation offers only its linked DNS name", async () => {
  const calls = stubReserved();
  renderWithProviders(<HostPanel entry={reserved} subnet={subnet} domain="lan" onClose={() => {}} />);
  const button = await screen.findByRole("button", { name: "Delete reservation" });
  await waitFor(() => expect(button).toBeEnabled());
  await userEvent.click(button);
  await userEvent.click(await screen.findByLabelText("Also delete the DNS name tv.lan"));
  await userEvent.click(screen.getAllByRole("button", { name: "Delete reservation" }).at(-1)!);
  await waitFor(() => expect(calls.find((c) => c.method === "DELETE")).toEqual({
    url: "/api/reservations/1/aa%3Abb%3Acc%3A00%3A01%3A51", method: "DELETE",
    body: { expectedIpAddress: "192.168.1.9", deleteDns: true },
  }));
});

test("Escape closes the question, not the panel below it", async () => {
  const calls = stubReserved();
  const onClose = vi.fn();
  renderWithProviders(<HostPanel entry={reserved} subnet={subnet} domain="lan" onClose={onClose} />);
  const button = await screen.findByRole("button", { name: "Delete reservation" });
  await waitFor(() => expect(button).toBeEnabled());
  await userEvent.click(button);
  await screen.findByLabelText("Also delete the DNS name tv.lan");
  await userEvent.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByLabelText("Also delete the DNS name tv.lan")).not.toBeInTheDocument());
  expect(onClose).not.toHaveBeenCalled();
  expect(calls.some((c) => c.method === "DELETE")).toBe(false);
});
```

- [ ] **Step 5: Update `HostPanel.tsx`**

- Remove `unreserve`. Add:

```tsx
const phone = useScreen() === "phone";
const asking = useConfirmRequest() !== null;
const reservations = useReservations();
const deleteReservation = useDeleteReservation();
const formOpen = reserveOpen || dnsOpen || editingName !== null;
// The server deletes only the linked DNS name, so ask about that one, not every name of the address.
const linked = reservations.data?.reservations?.find((r) => r.subnetId === subnet.keaSubnetId && r.hwAddress === entry?.mac);
```

- Drawer: `size={phone ? "100%" : "md"} closeOnEscape={!asking && !formOpen}`, title `<Text fw={650} className="mono">{entry.ip}</Text>`.
- Delete button:

```tsx
<Button
  color="red" variant="light" leftSection={<DeleteIcon />} disabled={!!keaError || reservations.isPending}
  onClick={() => void deleteReservation({
    subnetId: subnet.keaSubnetId as number, hwAddress: entry.mac, ipAddress: entry.ip,
    dnsName: linked?.dnsName ?? "", dnsLinkBroken: linked?.dnsLinkBroken ?? false,
  })}
>
  Delete reservation
</Button>
```

- Order inside the panel: details, then label and note with Save, then Reserve or Convert, Add DNS name, and Delete last. Icons: `BookmarkAddIcon` for both reserve buttons, `AddLinkIcon` for Add DNS name, `DnsIcon` for `Edit ${n}`.
- Replace each `<Modal opened={x} …>` with `{x && <FormModal title=… onClose=…>…</FormModal>}`, keeping titles and children.

- [ ] **Step 6: Remove what is no longer used**

Delete `RowActions` and `ActionsTh` from `RowAction.tsx` and `FilterCount` from `TableTools.tsx`. Then:

```bash
grep -rnE "window\.(confirm|prompt)|askWithWindowConfirm|RowActions\b|ActionsTh|FilterCount|StatusDots" src
```

Expected: no output.

- [ ] **Step 7: Verify and commit**

Run: `npm test -- --run && npm run build`. Expected: all pass.

```bash
git add -A . && git commit -m "feat(web): hide free addresses by default and rebuild the IP Map"
```

---

### Task 10: Change log

**Files:**
- Modify: `web/src/pages/ChangeLogPage.tsx`, `web/src/pages/ChangeLogPage.test.tsx`

- [ ] **Step 1: Write the failing test.** Append to `ChangeLogPage.test.tsx`:

```tsx
test("a change opens its full message and details", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({
    changes: [{ id: 1, time: "2026-12-29T10:00:00Z", action: "dns.add", target: "nas.lan", details: { answer: "10.0.0.5" }, result: "error", message: "timed out" }],
    total: 1,
  }), { status: 200 })));
  renderWithProviders(<ChangeLogPage />);
  await userEvent.click(await screen.findByText("nas.lan"));
  const dialog = await screen.findByRole("dialog");
  expect(dialog).toHaveTextContent("timed out");
  expect(dialog).toHaveTextContent('"answer": "10.0.0.5"');
});
```

Run: `npx vitest --run src/pages/ChangeLogPage.test.tsx`. Expected: the new test FAILS.

- [ ] **Step 2: Implement.** Keep the state, effects and `toggle`. Add `const [open, setOpen] = useState<Change | null>(null);`, remove the two early returns, and use:

```tsx
const columns: Column<Change>[] = [
  { key: "action", label: "Action", priority: "title", render: (c) => c.action },
  { key: "time", label: "Time", priority: "always", render: (c) => formatTime(c.time) },
  { key: "target", label: "Target", priority: "always", render: (c) => c.target },
  { key: "result", label: "Result", priority: "always", render: (c) => <Badge color={c.result === "ok" ? "teal" : "red"}>{c.result === "ok" ? "OK" : "Error"}</Badge> },
  { key: "message", label: "Message", priority: "wide", sortable: false, render: (c) => c.message },
];
```

(module level), and return:

```tsx
<Stack>
  <PageHeader title="Change log" />
  <FilterBar
    search={search} onSearch={setSearch} placeholder="Search action, target, message, details…"
    active={result ? 1 : 0} onClear={() => { setResult(""); setPage(1); }} count={filtered && changes.data ? `${changes.data.total} matching` : null}
    sort={sort} onSort={(s) => { setSort(s); setPage(1); }}
    sortOptions={columns.filter((c) => c.sortable !== false).map((c) => ({ value: c.key as ChangeSortKey, label: c.label }))}
    filters={
      <Select
        w={{ base: "100%", sm: 160 }} aria-label="Result" value={result || "all"} allowDeselect={false}
        data={[{ value: "all", label: "All results" }, { value: "ok", label: "OK" }, { value: "error", label: "Errors" }]}
        onChange={(v) => { setResult(v === "ok" || v === "error" ? v : ""); setPage(1); }}
      />
    }
  />
  {changes.isPending ? <ListSkeleton /> : changes.isError ? <LoadError error={changes.error} onRetry={() => void changes.refetch()} /> : changes.data.changes.length === 0 ? (
    <EmptyState message={filtered ? "No changes match." : "No changes yet."} />
  ) : (
    <DataList label="Changes" rows={changes.data.changes} rowKey={(c) => String(c.id)} rowName={(c) => `${c.action} ${c.target}`} columns={columns} sort={sort} onSort={toggle} onOpen={setOpen} />
  )}
  {(pages ?? 1) > 1 && <Group justify="center"><Pagination total={pages!} value={page} onChange={setPage} siblings={phone ? 0 : 1} getControlProps={(c) => ({ "aria-label": `${c} page` })} /></Group>}
  {open && (
    <Modal opened onClose={() => setOpen(null)} title={<Text fw={650}>{open.action}</Text>} size="lg" fullScreen={phone} closeButtonProps={{ "aria-label": "Close" }}>
      <Stack gap="sm">
        <Text size="sm" className="wrap">{open.target}</Text>
        <Text size="sm" c="dimmed">{formatTime(open.time)}</Text>
        {open.message && <Alert color={open.result === "ok" ? "gray" : "red"}><span className="wrap">{open.message}</span></Alert>}
        <Code block style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{JSON.stringify(open.details, null, 2)}</Code>
      </Stack>
    </Modal>
  )}
</Stack>
```

with `const phone = useScreen() === "phone";`.

- [ ] **Step 3: Verify and commit**

Run: `npm test -- --run && npm run build`. Expected: all pass.

```bash
git add -A . && git commit -m "feat(web): open change log details in a window"
```

---

### Task 11: Browser check and docs

**Files:**
- Create: `dev/ui-check.mjs`
- Modify: `CLAUDE.md`

- [ ] **Step 1: Write `dev/ui-check.mjs`**

```js
// Opens every page at three sizes, light and dark, saves screenshots and fails on layout problems.
// Needs the dev app on BASE, and the packages playwright and axe-core next to this script. See CLAUDE.md.
import { chromium } from "playwright";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";

const BASE = process.env.BASE ?? "http://127.0.0.1:8080";
const axe = readFileSync(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8");
const SIZES = { phone: [390, 844], tablet: [820, 1100], desktop: [1440, 900] };
const problems = [];

async function check(page, name) {
  await page.waitForTimeout(400);
  await page.screenshot({ path: `shots/${name}.png` });
  const found = await page.evaluate((phone) => {
    const out = [];
    if (document.documentElement.scrollWidth > innerWidth) out.push("page is wider than the screen");
    for (const l of document.querySelectorAll("[data-list]")) if (l.scrollWidth > l.clientWidth + 1) out.push("list is wider than its box");
    if (phone) {
      for (const e of document.querySelectorAll("button, a, input:not([type=checkbox]):not([type=radio]):not([type=hidden])")) {
        const r = e.getBoundingClientRect();
        if (r.width && r.height && r.height < 43.5) out.push(`small target ${Math.round(r.width)}x${Math.round(r.height)}: ${e.getAttribute("aria-label") ?? e.textContent}`);
      }
    }
    return out;
  }, name.startsWith("phone"));
  await page.evaluate(axe);
  const { violations } = await page.evaluate(() => axe.run(document, { runOnly: ["color-contrast", "button-name", "label", "link-name"] }));
  for (const v of violations) found.push(`${v.id}: ${v.nodes.map((n) => n.target.join(" ")).slice(0, 3).join(" | ")}`);
  problems.push(...found.map((f) => `${name}: ${f}`));
}

async function run(browser, size, scheme) {
  const [width, height] = SIZES[size];
  const phone = size === "phone";
  const context = await browser.newContext({ viewport: { width, height }, colorScheme: scheme, hasTouch: phone, isMobile: phone, reducedMotion: "reduce" });
  const page = await context.newPage();
  const id = (n) => `${size}-${scheme}-${n}`;
  await page.goto(BASE);
  await page.getByLabel("Username").fill(process.env.IPAM_ADMIN_USER);
  await check(page, id("login"));
  await page.locator("input[type=password]").fill(process.env.IPAM_ADMIN_PASSWORD);
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.waitForURL("**/ipmap");
  const open = async (path) => { await page.goto(`${BASE}/${path}`); await page.locator("[data-list]").first().waitFor(); };

  await open("ipmap");
  await check(page, id("ipmap"));
  await page.getByRole("button", { name: /^Show free/ }).click();
  await check(page, id("ipmap-free"));
  await page.getByText("10.89.0.20", { exact: true }).click();
  await page.getByRole("button", { name: "Delete reservation" }).waitFor();
  await check(page, id("panel"));
  await page.getByRole("button", { name: "Delete reservation" }).click();
  await page.getByRole("button", { name: "Cancel" }).waitFor();
  await check(page, id("confirm"));
  await page.keyboard.press("Escape");
  await page.waitForTimeout(300);
  if (!(await page.getByRole("button", { name: "Delete reservation" }).isVisible())) problems.push(`${id("confirm")}: Escape also closed the panel`);

  await open("dhcp");
  await check(page, id("leases"));
  await page.getByRole("tab", { name: "Reservations" }).click();
  await check(page, id("reservations"));
  await page.getByRole("button", { name: "Add reservation" }).click();
  await check(page, id("reservation-form"));
  await open("dns");
  await check(page, id("dns"));
  if (phone) {
    await page.getByRole("button", { name: /^Actions for/ }).first().click();
    await check(page, id("menu"));
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Filters" }).click();
    await check(page, id("filters"));
  }
  await open("subnets");
  await check(page, id("subnets"));
  await page.getByRole("button", { name: "Add subnet" }).click();
  await check(page, id("subnet-form"));
  await open("changelog");
  await check(page, id("changelog"));
  await context.close();
}

const browser = await chromium.launch();
const jobs = Object.keys(SIZES).flatMap((s) => ["light", "dark"].map((c) => [s, c]));
const results = await Promise.allSettled(jobs.map(([s, c]) => run(browser, s, c)));
results.forEach((r, i) => r.status === "rejected" && problems.push(`${jobs[i].join("-")}: ${r.reason}`));
await browser.close();
console.log(problems.length ? problems.join("\n") : "No problems found.");
process.exit(problems.length ? 1 : 0);
```

- [ ] **Step 2: Start the dev app with sample data**

`make` may be missing. These are the same steps as `make dev-up` and `make run-dev`:

```bash
cd /workdir/ipam-go && export PATH=$HOME/.local/go/bin:$PATH
mkdir -p dev/run/kea dev/run/data && { [ -f dev/run/kea/kea-dhcp4.conf ] || cp dev/kea/* dev/run/kea/; }
docker compose -f docker-compose.dev.yml up -d && ./dev/adguard-init.sh && ./dev/seed.sh
(cd web && npm run build)
W=$(mktemp -d); echo "$W"; mkdir "$W/data" "$W/shots"
( set -a; . ./dev/ipam.env; IPAM_DATA_DIR=$W/data; go run ./cmd/ipam )   # run in the background
```

Then add records, including a 63-character name:

```bash
set -a; . ./dev/ipam.env; set +a
B=http://127.0.0.1:8080/api; J=$W/jar; H='Content-Type: application/json'
p() { curl -s -b "$J" -c "$J" -H "$H" "$B$1" -d "$2"; echo; }
p /login "{\"username\":\"$IPAM_ADMIN_USER\",\"password\":\"$IPAM_ADMIN_PASSWORD\"}"
p /subnets/import-kea '{}'
p /reservations '{"subnetId":1,"hwAddress":"aa:bb:cc:00:00:20","ipAddress":"10.89.0.20","hostname":"nas","dnsName":"nas.lan","confirm":true}'
L=$(printf 'a%.0s' $(seq 63))
p /reservations "{\"subnetId\":1,\"hwAddress\":\"aa:bb:cc:00:00:22\",\"ipAddress\":\"10.89.0.22\",\"hostname\":\"$L\",\"dnsName\":\"$L.lan\",\"confirm\":true}"
p /dns '{"domain":"proxy.lan","answer":"nas.lan"}'
```

A record that already exists from an earlier run answers with an error, which is fine.

- [ ] **Step 3: Run the check**

```bash
cp dev/ui-check.mjs "$W/" && cd "$W" && npm init -y >/dev/null && npm i playwright axe-core
V=$(node -p "require('playwright/package.json').version")
docker run --rm --network host --env-file /workdir/ipam-go/dev/ipam.env -v "$W:/w" -w /w "mcr.microsoft.com/playwright:v$V-noble" node ui-check.mjs
```

Expected: `No problems found.` in under a minute. Fix every problem in the component that owns it and run again.

- [ ] **Step 4: Look at the screenshots.** Open all of `$W/shots`. Check them against the spec: one main action per page, Delete red and last, no cut-off text, nothing covered by the bottom bar, both color schemes readable. Fix what fails and repeat Step 3.

- [ ] **Step 5: Update `CLAUDE.md`.** Add under "Frontend patterns":

```markdown
- Pages are built from shared parts: `PageHeader`, `FilterBar`, `DataList` (table, or cards on a phone), `FormModal` and the list states in `PageParts.tsx`. Pages describe columns and actions; they don't lay out tables themselves.
- `useScreen()` (`lib/screen.ts`) gives `phone`, `medium` or `wide`. Tests use `setScreen(...)`.
- Every add or edit is a form in a `FormModal`, mounted only while open. Forms use `useFormBusy()` and `FormActions`.
- Never use `window.confirm` or `window.prompt`. Ask with `confirmAction(...)` (`lib/confirm.ts`), which resolves to null when the user cancels.
- The verb is "Delete", it is red and always the last action. Row actions are `RowActionItem`s; set `blocked` to say why one is unavailable.
- Colors live in `theme.ts` and `app.css`. Icons are Material Symbols, outlined, weight 300.
- `dev/ui-check.mjs` opens every page in a real browser at three sizes and fails on overflow, small touch targets and low contrast. Copy it to an empty folder, `npm i playwright axe-core` there, and run it in the matching `mcr.microsoft.com/playwright` image against the dev app.
```

Also change "Wrap mutations that can return 422 in `withConfirm(send)`" to end with "It asks in the app's dialog."

- [ ] **Step 6: Final checks, all at once**

```bash
cd /workdir/ipam-go && export PATH=$HOME/.local/go/bin:$PATH
(cd web && npm test -- --run) & (cd web && npm run build) & wait
gofmt -l cmd internal web/embed.go; go vet ./... && go test ./...
```

Expected: all pass, and `gofmt` prints nothing. Stop the dev app and run `docker compose -f docker-compose.dev.yml down`.

- [ ] **Step 7: Commit and open the pull request**

```bash
git add dev/ui-check.mjs CLAUDE.md && git commit -m "docs: describe the shared UI parts and the browser check"
git push -u origin feat/ui-redesign && gh pr create --title "feat(web): redesign the UI for phone and desktop" --body-file "$W/pr.md"
```

Write `$W/pr.md` first: what changed per page, the workflow changes (Rename is now Edit, one delete dialog, DNS name off by default), and the test and browser check results. Do not merge: merging and releasing are the user's decision.
