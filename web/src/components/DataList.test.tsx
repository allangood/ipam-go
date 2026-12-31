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
