import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { renderWithProviders, setScreen } from "../test/render";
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

function stubStatus(kea: { ok: boolean; detail: string }) {
  vi.stubGlobal("fetch", vi.fn(async () =>
    new Response(JSON.stringify({ kea, adguard: { ok: true, detail: "AdGuard fine" }, scanner: { ok: true, detail: "ready" } }), { status: 200 })));
}
const shell = <MemoryRouter initialEntries={["/dns"]}><Layout user="admin">page</Layout></MemoryRouter>;

test.each(["phone", "medium", "wide"] as const)("%s: every page is one press away", (size) => {
  setScreen(size);
  stubStatus({ ok: true, detail: "" });
  renderWithProviders(shell);
  const names = screen.getAllByRole("link").map((l) => l.textContent);
  expect(names).toEqual(["IP Map", "DHCP", "DNS", "Subnets", size === "wide" ? "Change log" : "Log"]);
  expect(screen.getByRole("link", { name: "DNS" })).toHaveAttribute("aria-current", "page");
});

test("the status button says what is wrong and names each service", async () => {
  stubStatus({ ok: false, detail: "connection refused" });
  renderWithProviders(shell);
  await userEvent.click(await screen.findByRole("button", { name: "1 problem" }));
  expect(await screen.findByText("connection refused")).toBeInTheDocument();
  expect(screen.getByText("AdGuard")).toBeInTheDocument();
});

test("Sign out is in the account menu", async () => {
  stubStatus({ ok: true, detail: "" });
  renderWithProviders(shell);
  await userEvent.click(screen.getByRole("button", { name: "Account" }));
  expect(await screen.findByText("admin")).toBeInTheDocument();
  expect(await screen.findByRole("menuitem", { name: "Sign out" })).toBeInTheDocument();
});
