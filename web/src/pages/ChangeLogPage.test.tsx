import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { ChangeLogPage } from "./ChangeLogPage";

afterEach(() => vi.unstubAllGlobals());

test("search and sort are sent to the server", async () => {
  const urls: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      urls.push(url);
      return new Response(JSON.stringify({
        changes: [{ id: 1, time: "2026-12-29T10:00:00Z", action: "dns.add", target: "nas.lan", details: {}, result: "ok", message: "" }],
        total: 1,
      }), { status: 200 });
    }),
  );
  renderWithProviders(<ChangeLogPage />);
  await screen.findByText("nas.lan");
  expect(urls[0]).toBe("/api/changelog?limit=50&offset=0");
  await userEvent.click(screen.getByRole("button", { name: /Action/ }));
  await waitFor(() => expect(urls.at(-1)).toBe("/api/changelog?limit=50&offset=0&sort=action&order=asc"));
  await userEvent.type(screen.getByRole("textbox", { name: "Search" }), "nas");
  await waitFor(() => expect(urls.at(-1)).toBe("/api/changelog?limit=50&offset=0&q=nas&sort=action&order=asc"));
  expect(screen.getByText("1 matching")).toBeInTheDocument();
});
