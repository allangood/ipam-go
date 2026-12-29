import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { DnsPage } from "./DnsPage";
import { notifyOk } from "../lib/notify";

vi.mock("../lib/notify", () => ({ notifyOk: vi.fn(), notifyError: vi.fn(), notifyWarn: vi.fn() }));

type Call = { url: string; method: string; body: unknown };

function mockFetch(handle: (c: Call) => unknown): Call[] {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init: RequestInit) => {
      const c = { url, method: init?.method ?? "GET", body: init?.body ? JSON.parse(init.body as string) : undefined };
      calls.push(c);
      return new Response(JSON.stringify(handle(c)), { status: 200 });
    }),
  );
  return calls;
}

afterEach(() => vi.unstubAllGlobals());

const list = {
  rewrites: [
    { domain: "nas.lan", answer: "192.168.1.50" },
    { domain: "proxy.lan", answer: "nas.lan" },
  ],
  brokenLinks: [],
};

test("Sync client posts the row's name and IP", async () => {
  const calls = mockFetch((c) => (c.method === "GET" ? list : { action: "created", name: "nas" }));
  renderWithProviders(<DnsPage domain="lan" />);
  const buttons = await screen.findAllByRole("button", { name: "Sync client" });
  expect(buttons[1]).toBeDisabled(); // proxy.lan points to a host name
  await userEvent.click(buttons[0]);
  await waitFor(() => expect(notifyOk).toHaveBeenCalledWith("AdGuard client nas created"));
  expect(calls.find((c) => c.method === "POST")).toEqual({
    url: "/api/dns/client",
    method: "POST",
    body: { domain: "nas.lan", answer: "192.168.1.50" },
  });
});

test("search and sort narrow and order the list", async () => {
  mockFetch(() => list);
  renderWithProviders(<DnsPage domain="lan" />);
  await screen.findByText("proxy.lan");
  await userEvent.type(screen.getByRole("textbox", { name: "Search" }), "proxy");
  expect(screen.queryByText("192.168.1.50")).not.toBeInTheDocument();
  expect(screen.getByText("1 of 2 shown")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Clear search" }));
  await userEvent.click(screen.getByRole("button", { name: /Domain/ }));
  const domains = screen.getAllByRole("row").slice(1).map((r) => r.querySelector("td")!.textContent);
  expect(domains).toEqual(["proxy.lan", "nas.lan"]);
});
