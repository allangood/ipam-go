import { useState } from "react";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { confirmAction } from "../lib/confirm";
import { renderWithProviders, setScreen } from "../test/render";
import { FormModal } from "./FormModal";
import { EditIcon } from "./icons";
import { RowActionList } from "./RowAction";

const ask = { title: "Sure?", action: "Go" };

function Page() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <RowActionList name="nas" items={[{ label: "Edit", icon: EditIcon, onClick: () => setOpen(true) }]} />
      {open && <FormModal title="Edit nas" onClose={() => setOpen(false)}><input aria-label="Name" /><button onClick={() => void confirmAction(ask)}>Ask</button></FormModal>}
    </>
  );
}

test("closing a form returns focus to the button that opened it", async () => {
  renderWithProviders(<Page />);
  await userEvent.click(screen.getByRole("button", { name: "Edit" }));
  await userEvent.click(await screen.findByLabelText("Name"));
  await userEvent.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  await waitFor(() => expect(screen.getByRole("button", { name: "Edit" })).toHaveFocus());
});

test("on a phone focus returns to the actions button, because the menu item is gone", async () => {
  setScreen("phone");
  renderWithProviders(<Page />);
  await userEvent.click(screen.getByRole("button", { name: "Actions for nas" }));
  await userEvent.click(await screen.findByRole("menuitem", { name: "Edit" }));
  await userEvent.click(await screen.findByLabelText("Name"));
  await userEvent.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  await waitFor(() => expect(screen.getByRole("button", { name: "Actions for nas" })).toHaveFocus());
});

test("cancelling a question returns focus to the form below it", async () => {
  renderWithProviders(<Page />);
  await userEvent.click(screen.getByRole("button", { name: "Edit" }));
  await userEvent.click(await screen.findByRole("button", { name: "Ask" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus());
  await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "Ask" })).toHaveFocus());
});

test("focus stays in the form when the button that asked can't take it back", async () => {
  renderWithProviders(<Page />);
  await userEvent.click(screen.getByRole("button", { name: "Edit" }));
  await screen.findByLabelText("Name");
  await new Promise((r) => setTimeout(r, 50)); // the window has taken focus
  (document.activeElement as HTMLElement).blur(); // a saving button is disabled and loses focus
  const answer = confirmAction(ask);
  await userEvent.click(await screen.findByRole("button", { name: "Cancel" }));
  await answer;
  await waitFor(() => expect(screen.getByRole("dialog")).toContainElement(document.activeElement as HTMLElement));
});
