import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { EditIcon } from "./icons";
import { RowAction } from "./RowAction";

test("names the icon button and runs its action", async () => {
  const onClick = vi.fn();
  renderWithProviders(<RowAction label="Edit" icon={EditIcon} onClick={onClick} />);
  await userEvent.click(screen.getByRole("button", { name: "Edit" }));
  expect(onClick).toHaveBeenCalledOnce();
});

test("shows the action name on hover", async () => {
  renderWithProviders(<RowAction label="Edit" icon={EditIcon} onClick={() => {}} />);
  await userEvent.hover(screen.getByRole("button", { name: "Edit" }));
  expect(await screen.findByText("Edit")).toBeInTheDocument();
});

test("explains why a disabled action is unavailable", async () => {
  const onClick = vi.fn();
  renderWithProviders(<RowAction label="Sync client" tooltip="Only IPv4 answers" icon={EditIcon} onClick={onClick} disabled />);
  const button = screen.getByRole("button", { name: "Sync client" });
  expect(button).toBeDisabled();
  await userEvent.hover(button.parentElement as HTMLElement);
  expect(await screen.findByText("Only IPv4 answers")).toBeInTheDocument();
});
