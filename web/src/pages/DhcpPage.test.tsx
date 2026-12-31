import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { DhcpPage } from "./DhcpPage";

const base = { subnetId: 1, hwAddress: "aa:bb:cc:00:00:01", identifierType: "hw-address", identifier: "aa:bb:cc:00:00:01", readOnly: false, dnsLinkBroken: false, ipAddress: "10.0.1.10", hostname: "nas" };

async function open(reservation: object) {
  const calls: { url: string; method: string; body: unknown }[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    if (init.method !== "GET") calls.push({ url, method: init.method!, body: JSON.parse(init.body as string) });
    const data = init.method !== "GET" ? {} : url === "/api/reservations" ? { reservations: [{ ...base, ...reservation }] } : [];
    return new Response(JSON.stringify(data), { status: 200 });
  }));
  renderWithProviders(<DhcpPage domain="lan" />);
  await userEvent.click(screen.getByRole("tab", { name: "Reservations" }));
  await screen.findByText("10.0.1.10");
  return calls;
}
const url = "/api/reservations/1/aa%3Abb%3Acc%3A00%3A00%3A01";
afterEach(() => vi.unstubAllGlobals());

test("one dialog deletes a reservation and, if asked, its DNS name", async () => {
  const calls = await open({ dnsName: "nas.lan" });
  await userEvent.click(screen.getByRole("button", { name: "Delete" }));
  await userEvent.click(await screen.findByLabelText("Also delete the DNS name nas.lan"));
  await userEvent.click(screen.getByRole("button", { name: "Delete reservation" }));
  await waitFor(() => expect(calls).toEqual([{ url, method: "DELETE", body: { expectedIpAddress: "10.0.1.10", deleteDns: true } }]));
});

test("no DNS question when there is no working DNS name", async () => {
  const calls = await open({ dnsName: "nas.lan", dnsLinkBroken: true });
  await userEvent.click(screen.getByRole("button", { name: "Delete" }));
  await screen.findByRole("button", { name: "Delete reservation" });
  expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Delete reservation" }));
  await waitFor(() => expect(calls[0].body).toEqual({ expectedIpAddress: "10.0.1.10", deleteDns: false }));
});

test("a DNS name is added from a form with a suggestion", async () => {
  const calls = await open({ dnsName: "" });
  await userEvent.click(screen.getByRole("button", { name: "Add DNS name" }));
  expect(await screen.findByLabelText(/^Name/)).toHaveValue("nas.lan");
  await userEvent.click(screen.getByRole("button", { name: "Add" }));
  await waitFor(() => expect(calls).toEqual([{ url: `${url}/dns`, method: "POST", body: { dnsName: "nas.lan" } }]));
});

test("Add reservation is offered only once the list has loaded", async () => {
  let fail = true;
  vi.stubGlobal("fetch", vi.fn(async (u: string) => (u === "/api/reservations" && fail
    ? new Response(JSON.stringify({ error: "Kea is down" }), { status: 503 })
    : new Response(JSON.stringify(u === "/api/reservations" ? { reservations: [] } : []), { status: 200 }))));
  renderWithProviders(<DhcpPage domain="lan" />);
  await userEvent.click(screen.getByRole("tab", { name: "Reservations" }));
  await screen.findByText(/Kea is down/);
  expect(screen.queryByRole("button", { name: "Add reservation" })).not.toBeInTheDocument();
  fail = false;
  await userEvent.click(screen.getByRole("button", { name: /retry/i }));
  await userEvent.click(await screen.findByRole("button", { name: "Add reservation" }));
  expect(await screen.findByRole("dialog", { name: "Add reservation" })).toBeInTheDocument();
});
