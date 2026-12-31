import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { SubnetsPage } from "./SubnetsPage";

const lan = { id: 1, cidr: "10.0.1.0/24", name: "lan", keaSubnetId: 7, scanEnabled: true, createdAt: "2026-01-01T00:00:00Z" };
type Call = { url: string; method: string; body: unknown };

function stub(subnets: unknown[], kea: Response | unknown[] = []) {
  const calls: Call[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    if (init.method !== "GET") calls.push({ url, method: init.method!, body: JSON.parse(init.body as string) });
    if (url.startsWith("/api/kea/subnets")) return kea instanceof Response ? kea.clone() : new Response(JSON.stringify(kea), { status: 200 });
    return new Response(JSON.stringify(init.method === "GET" ? subnets : {}), { status: 200 });
  }));
  return calls;
}
afterEach(() => vi.unstubAllGlobals());

test("the add form opens from the button and closes when saved", async () => {
  const calls = stub([lan]);
  renderWithProviders(<SubnetsPage />);
  await screen.findByText("10.0.1.0/24");
  expect(screen.queryByLabelText(/CIDR/)).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Add subnet" }));
  const dialog = await screen.findByRole("dialog");
  await userEvent.type(within(dialog).getByLabelText(/CIDR/), "10.0.9.0/24");
  await userEvent.click(within(dialog).getByRole("button", { name: "Add" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  expect(calls).toEqual([{ url: "/api/subnets", method: "POST", body: { cidr: "10.0.9.0/24", name: "", keaSubnetId: null, scanEnabled: true } }]);
});

test("editing keeps the Kea link even when Kea is down", async () => {
  const calls = stub([lan], new Response(JSON.stringify({ error: "Kea is unreachable" }), { status: 503 }));
  renderWithProviders(<SubnetsPage />);
  await userEvent.click(await screen.findByRole("button", { name: "Edit" }));
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByLabelText(/CIDR/)).toBeDisabled();
  const name = within(dialog).getByLabelText("Name");
  await userEvent.clear(name);
  await userEvent.type(name, "home");
  await userEvent.click(within(dialog).getByRole("button", { name: "Save" }));
  await waitFor(() => expect(calls).toHaveLength(1));
  expect(calls[0]).toEqual({ url: "/api/subnets/1", method: "PUT", body: { name: "home", keaSubnetId: 7, scanEnabled: true } });
});

test("deleting asks first and says what is kept", async () => {
  const calls = stub([lan]);
  renderWithProviders(<SubnetsPage />);
  await userEvent.click(await screen.findByRole("button", { name: "Delete" }));
  expect(await screen.findByText(/Kea and AdGuard are not changed/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Delete subnet" }));
  await waitFor(() => expect(calls[0]?.method).toBe("DELETE"));
});

test("an empty page offers both ways to start", async () => {
  stub([]);
  renderWithProviders(<SubnetsPage />);
  expect(await screen.findByText(/No subnets yet/)).toBeInTheDocument();
  expect(screen.getAllByRole("button", { name: "Add subnet" }).length).toBeGreaterThan(0);
  expect(screen.getAllByRole("button", { name: "Import from Kea" }).length).toBeGreaterThan(0);
});
