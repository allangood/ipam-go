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
