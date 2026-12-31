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
