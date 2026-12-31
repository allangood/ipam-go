# UI redesign: design

Date: 2026-12-31
Status: awaiting review

## Goal

Make the app look modern, work equally well on a phone and a desktop, and use
the same icons, actions and workflows on every page.

Success means:

- Every action available on desktop is available on a 390 px wide phone, with no
  sideways scrolling.
- Adding, editing, confirming and deleting work the same way on every page.
- No browser dialogs (`window.confirm`, `window.prompt`) are left.

The five pages stay. The Go backend and the API do not change. Mantine stays,
and no new runtime dependency is added.

Out of scope: merging pages into one device view, new backend features, bulk
actions, editing a reservation from the IP Map host panel, and a manual
light/dark switch (the app keeps following the system setting).

## Problems found

Checked with sample data at 390, 820 and 1440 px:

- Tables need 640 to 900 px, so on a phone the edit and delete icons are off
  screen. At 820 px the IP Map and change log are also wider than the space left
  beside the sidebar.
- The IP Map of a /24 is about 9,600 px tall, nearly all of it "Free" rows.
- Filters fill two or three rows on a phone before any data shows.
- Row icons are 28 px. Their meaning, the status details and the change log
  details depend on hover, which touch screens do not have.
- The add-subnet form is always open below the table. Other pages use a button.
- Renaming a subnet and adding DNS to a reservation use a browser prompt.
- Deleting a reservation with a DNS name asks two questions in a row.
- "Delete" and "Remove" are both used for the same kind of action.
- DHCP and DNS rows highlight on hover, but clicking them does nothing.

## Layout by screen size

| | Phone (below 48em) | Medium (48em to 75em) | Wide (75em and up) |
|---|---|---|---|
| Navigation | Bottom bar, icon and label | Narrow sidebar, icon with small label | Sidebar, icon and label |
| Lists | Cards | Table without low-priority columns | Full table |
| Filters | Search, plus a Filters button | All visible | All visible |
| Forms | Full screen | Centered window | Centered window |
| Host panel | Full screen | Side drawer | Side drawer |

One hook, `useScreen()`, returns the size. Only the matching layout is rendered,
so a list is never in the page twice.

## App shell

- **Pages:** IP Map, DHCP, DNS, Subnets, Change log. The bottom bar shortens the
  last one to "Log". It replaces the burger menu and respects the phone's safe
  area (`viewport-fit=cover`).
- **Status:** one header button. It is green when Kea, AdGuard and the scanner
  are all fine, red when any is not, and gray while checking. It also says so in
  text ("All systems OK", "1 problem"); on a phone the text is its accessible
  name. Pressing it lists each service by name with its detail.
- **Refresh:** stays in the header.
- **Account:** a menu with the user name and Sign out.

## Page layout

Every page uses the same order:

1. `PageHeader`: title on the left, actions on the right. The main action is a
   filled button with an icon. Secondary actions are outlined.
2. Alerts, if any.
3. `FilterBar`: search, filters and the "3 of 10 shown" count.
4. The list.

| Page | Main action | Secondary action |
|---|---|---|
| IP Map | Scan now | |
| DHCP, Leases tab | | |
| DHCP, Reservations tab | Add reservation | |
| DNS | Add DNS name | |
| Subnets | **Add subnet** | Import from Kea |
| Change log | | |

On the IP Map, the subnet selector and "Last scan" text sit directly below the
header. The status chips count as filters.

On a phone, the Filters button opens a bottom sheet with the filters and the
sort order. The button shows how many filters are active, and the sheet has a
"Clear filters" button.

## Lists

A shared `DataList` component takes column definitions, row actions and a sort
state, and renders a table or cards. Each column has a priority: `title` (the
card heading), `always`, or `wide` (hidden at medium size). Cards show every
column that has a value, so nothing is lost on a phone. Existing sort and filter
functions in `lib/` are kept.

| List | Title | Always | Wide only |
|---|---|---|---|
| IP Map | IP | Status, hostname, DNS names, MAC | Ping, last seen, label |
| Leases | IP | Hostname, MAC, expires, reserved | Subnet |
| Reservations | IP | Hostname, identifier, DNS name | Subnet |
| DNS | Domain | Answer, linked to | |
| Subnets | CIDR | Name, Kea subnet, scan switch | |
| Change log | Action | Time, target, result | Message |

- Sort headers use Material arrow icons instead of text arrows. The change log
  keeps sorting on the server.
- Rows highlight on hover only when clicking them opens something: the IP Map
  (host panel) and the change log (details). These rows also work with the
  keyboard.
- Change log details move from a hover tooltip to a window that shows the full
  message and the JSON details.

### Free addresses on the IP Map

Free addresses are hidden by default. A "Show free (247)" button directly above
the list shows them, and "Hide free" hides them again. It is on the page itself
at every screen size, not inside the phone's Filters sheet. It replaces the
"Free" status chip, and works together with the other chips.

- A search does not list hidden free addresses, but the number on the button
  counts the ones that match. If nothing else matches, the empty list offers the
  same button.
- The choice is kept while the page is open, also when the subnet changes. Free
  addresses are hidden again the next time the page opens.

When they are shown, runs of three or more consecutive free addresses become one row, for example
"10.89.0.1 – 10.89.0.9, 9 free". Pressing it expands the run in place, and
pressing it again collapses it. Each address in it opens the host panel as today.

- A free address with a DNS name, label, note or last-seen time is never hidden
  or collapsed, because that information would be easy to miss.
- When sorted by something other than IP, runs come after all other rows.
- While searching, matching addresses are listed one by one.
- Counts on the status chips count addresses. "x of y shown" leaves out the free
  addresses that the button is about.

The grouping is a pure function in `lib/`, with unit tests.

## Actions and icons

| Action | Icon | Where |
|---|---|---|
| Add (any) | `add` | Page header buttons |
| Scan now | `radar` | IP Map |
| Import from Kea | `download` | Subnets |
| Convert to reserved | `bookmark_add` | Leases, host panel |
| Add DNS name | `add_link` | Reservations, host panel |
| Recreate DNS name | `settings_backup_restore` | Reservations, DNS alert |
| Edit DNS name | `dns` | Reservations, host panel |
| Sync client | `sync` | DNS |
| DHCP settings | `settings` | Subnets |
| Edit | `edit` | Reservations, DNS, Subnets |
| Forget link | `link_off` | DNS alert |
| Delete | `delete`, red | Everywhere, always last |

- The verb is always "Delete". "Remove" is no longer used.
- Buttons with text use the same icon as the row action. Navigation, sort,
  filter, search, account and more (`more_vert`) icons come from the same
  Material Symbols set in `icons.tsx`.
- `RowActions` takes a list of actions. On tables it shows 32 px icon buttons
  with tooltips. On cards it shows one 44 px "⋮" button whose menu lists the
  icons with names. A disabled action shows its reason in the menu as text.
- A read-only reservation has a "Read-only" badge instead of actions. Its card
  also shows the reason as text.

## Workflows

### Forms

A shared `FormModal` wraps every add and edit form: same title style, error
position, and Cancel and Save buttons at the bottom right. It is full screen on a
phone and cannot be closed while saving.

- **Add subnet** opens from the button. The form closes on success. The
  always-open form is removed. When there are no subnets yet, the empty state
  offers Add subnet and Import from Kea.
- **Edit subnet** replaces Rename. It uses the same form with the CIDR locked, and
  edits the name, Kea subnet and scanning. `PUT /subnets/{id}` already accepts
  these fields. The scan switch in the list stays as a shortcut.
- **Add DNS name** on a reservation opens a small form with the suggested name
  instead of a prompt. Recreate uses the same form, filled with the old name.

### Confirmation

One `ConfirmDialog` replaces all browser dialogs. `confirmAction(options)`
returns a promise, so `withConfirm` and its injected `ask` keep working. A
`ConfirmHost` next to the notifications renders it, above any open form or
drawer.

- It has a title that names the action, the consequences, an optional checkbox,
  and buttons named after the action ("Delete reservation", not "OK").
- Focus starts on Cancel. Escape and clicking outside mean Cancel.
- Deleting a reservation with a DNS name shows one dialog with the checkbox "Also
  delete the DNS name nas.lan", off by default. The text is the same from the
  DHCP page and the host panel.
- Kea warnings (422) appear as a list with "Save anyway".

### Feedback

Notifications keep their current rules. Loading shows placeholders shaped like
the list. A failed load shows the error with a Retry button.

## Look

- A Mantine theme in `theme.ts` holds all colors, radius, spacing and component
  defaults. Pages do not set their own colors.
- Colors come from the logo: navy `#1b2541`, blue `#4dabf7`, violet `#9775fa`.
  Blue is for main actions, in a shade dark enough for white text. Status colors
  stay: reserved violet, DHCP blue, fixed orange, offline red, free gray.
- Lists sit on a card surface over a slightly tinted background. Table stripes
  are removed. Badges use normal case instead of capitals.
- IP and MAC addresses use the same monospace style everywhere.
- System fonts, so nothing loads from the internet.
- The sign-in page uses the logo and the same theme.

## Accessibility

- Touch targets are at least 44 px on phones.
- Inputs use 16 px text on phones, so iOS does not zoom in.
- Text contrast is at least 4.5:1 in light and dark.
- Every icon button has a name, and color is never the only signal.
- Animations respect the reduced-motion setting.

## Testing

- **Unit:** hiding and grouping free addresses, and counting active filters.
- **Component:** the confirm dialog (accept, cancel, checkbox, Escape),
  `DataList` as table and as cards, the row action menu including disabled
  reasons, Add and Edit subnet, and deleting a reservation with and without its
  DNS name.
- Existing tests change only where the workflow changed, for example the host
  panel test that expects two browser dialogs.
- **Visual:** screenshots of every page and the main windows at 390, 820 and
  1440 px, light and dark, against the dev Kea and AdGuard. The same script
  fails if any page or list is wider than the screen.
- CI commands stay the same and must pass.

## Delivery

One branch and one pull request, with a commit per step:

1. Theme, icons, app shell and sign-in page.
2. Shared parts: page header, filter bar, data list, row actions, form window and
   confirm dialog.
3. Pages, in this order: Subnets, DNS, DHCP, IP Map with host panel, Change log.
4. Update the frontend section of `CLAUDE.md` with the shared parts.

Releasing to production stays a separate step.
