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
