import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { renderWithProviders } from "../test/render";
import { Layout } from "./Layout";

afterEach(() => vi.unstubAllGlobals());

test("Refresh re-fetches the data on screen", async () => {
  const urls: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      urls.push(url);
      return new Response(JSON.stringify({ kea: { ok: true }, adguard: { ok: true }, scanner: { ok: true } }), { status: 200 });
    }),
  );
  renderWithProviders(
    <MemoryRouter>
      <Layout user="admin">page</Layout>
    </MemoryRouter>,
  );
  await waitFor(() => expect(urls.filter((u) => u === "/api/status")).toHaveLength(1));
  const refresh = screen.getByRole("button", { name: "Refresh" });
  expect(refresh).toHaveTextContent(""); // an icon, not a text button
  await waitFor(() => expect(refresh).toBeEnabled());
  await userEvent.click(refresh);
  await waitFor(() => expect(urls.filter((u) => u === "/api/status")).toHaveLength(2));
});
