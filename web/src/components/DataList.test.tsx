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

test.each(["wide", "phone"] as const)("%s: actions and switches in an openable row don't open it", async (size) => {
  setScreen(size);
  const onOpen = vi.fn();
  const onEdit = vi.fn();
  const withSwitch: Column<Row>[] = [...columns, { key: "on", label: "On", priority: "always", render: (r) => <input type="checkbox" aria-label={`Scan ${r.id}`} /> }];
  renderWithProviders(<DataList {...base} columns={withSwitch} onOpen={onOpen} actions={() => [{ label: "Edit", icon: EditIcon, onClick: onEdit }]} />);
  await userEvent.click(screen.getByLabelText("Scan 10.0.0.1"));
  if (size === "phone") {
    await userEvent.click(screen.getByRole("button", { name: "Actions for 10.0.0.1" }));
    await userEvent.click(await screen.findByRole("menuitem", { name: "Edit" }));
  } else {
    await userEvent.click(screen.getAllByRole("button", { name: "Edit" })[0]);
  }
  expect(onEdit).toHaveBeenCalledOnce();
  expect(onOpen).not.toHaveBeenCalled();
  await userEvent.click(screen.getByText("nas"));
  expect(onOpen).toHaveBeenCalledOnce();
});

test("selecting text in a row to copy it doesn't open the row", async () => {
  const onOpen = vi.fn();
  renderWithProviders(<DataList {...base} onOpen={onOpen} />);
  const cell = screen.getByText("nas");
  await userEvent.pointer([{ keys: "[MouseLeft>]", target: cell, offset: 0 }, { target: cell, offset: 3 }, { keys: "[/MouseLeft]" }]);
  expect(window.getSelection()?.toString()).toBe("nas");
  expect(onOpen).not.toHaveBeenCalled();
});
