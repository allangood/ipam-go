import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test/render";
import { RewriteForm } from "./RewriteForm";
import type { RewriteView } from "../api/types";

type Call = { url: string; method: string; body: unknown };

function mockFetch(responses: { status: number; body: unknown }[]): Call[] {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init: RequestInit) => {
      calls.push({ url, method: init.method ?? "GET", body: init.body ? JSON.parse(init.body as string) : undefined });
      const r = responses.shift() ?? { status: 500, body: { error: "unexpected request" } };
      return new Response(JSON.stringify(r.body), { status: r.status });
    }),
  );
  return calls;
}

afterEach(() => vi.unstubAllGlobals());

test("create: POSTs domain and answer", async () => {
  const calls = mockFetch([{ status: 200, body: { domain: "nas.lan", answer: "192.168.1.50" } }]);
  const onDone = vi.fn();
  renderWithProviders(<RewriteForm defaultAnswer="192.168.1.50" onDone={onDone} onCancel={() => {}} />);
  expect(screen.getByLabelText(/Points to/)).toHaveValue("192.168.1.50");
  await userEvent.type(screen.getByLabelText(/^Name/), "nas.lan");
  await userEvent.click(screen.getByRole("button", { name: "Add" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  expect(calls[0]).toEqual({ url: "/api/dns", method: "POST", body: { domain: "nas.lan", answer: "192.168.1.50", confirm: false } });
});

test("a duplicate is shown as an error", async () => {
  mockFetch([{ status: 400, body: { error: "nas.lan → 192.168.1.50 already exists" } }]);
  renderWithProviders(<RewriteForm defaultAnswer="192.168.1.50" onDone={() => {}} onCancel={() => {}} />);
  await userEvent.type(screen.getByLabelText(/^Name/), "nas.lan");
  await userEvent.click(screen.getByRole("button", { name: "Add" }));
  expect(await screen.findByText("nas.lan → 192.168.1.50 already exists")).toBeInTheDocument();
});

const linked: RewriteView = {
  domain: "nas.lan",
  answer: "192.168.1.50",
  link: { id: 3, keaSubnetId: 1, hwAddress: "aa:bb:cc:dd:ee:01", ip: "192.168.1.50", dnsName: "nas.lan", createdAt: "" },
};

test("editing a linked name asks first, then PUTs old and new", async () => {
  const calls = mockFetch([{ status: 200, body: {} }]);
  const confirmLinked = vi.fn((_m: string) => true);
  const onDone = vi.fn();
  renderWithProviders(<RewriteForm old={linked} onDone={onDone} onCancel={() => {}} confirmLinked={confirmLinked} />);
  await userEvent.clear(screen.getByLabelText(/Points to/));
  await userEvent.type(screen.getByLabelText(/Points to/), "192.168.1.51");
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  expect(confirmLinked.mock.calls[0][0]).toContain("aa:bb:cc:dd:ee:01");
  expect(calls[0]).toEqual({
    url: "/api/dns",
    method: "PUT",
    body: { old: { domain: "nas.lan", answer: "192.168.1.50" }, new: { domain: "nas.lan", answer: "192.168.1.51", confirm: false } },
  });
});

test("declining the linked-name question sends nothing", async () => {
  const calls = mockFetch([]);
  renderWithProviders(<RewriteForm old={linked} onDone={() => {}} onCancel={() => {}} confirmLinked={() => false} />);
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  expect(calls).toHaveLength(0);
});

test("a short name gets the configured domain added", async () => {
  const calls = mockFetch([{ status: 200, body: { domain: "nas.lan", answer: "192.168.1.50" } }]);
  const onDone = vi.fn();
  renderWithProviders(<RewriteForm domain="lan" defaultAnswer="192.168.1.50" onDone={onDone} onCancel={() => {}} />);
  expect(screen.getByText(/A short name gets \.lan added \(nas → nas\.lan\)/)).toBeInTheDocument();
  await userEvent.type(screen.getByLabelText(/^Name/), "nas");
  await userEvent.click(screen.getByRole("button", { name: "Add" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  expect(calls[0].body).toEqual({ domain: "nas.lan", answer: "192.168.1.50", confirm: false });
});

test("a full name is sent as typed", async () => {
  const calls = mockFetch([{ status: 200, body: { domain: "nas.home.arpa", answer: "192.168.1.50" } }]);
  renderWithProviders(<RewriteForm domain="lan" defaultAnswer="192.168.1.50" onDone={() => {}} onCancel={() => {}} />);
  await userEvent.type(screen.getByLabelText(/^Name/), "nas.home.arpa");
  await userEvent.click(screen.getByRole("button", { name: "Add" }));
  await waitFor(() => expect(calls).toHaveLength(1));
  expect(calls[0].body).toEqual({ domain: "nas.home.arpa", answer: "192.168.1.50", confirm: false });
});

test("a suggested name is pre-filled", () => {
  renderWithProviders(<RewriteForm domain="lan" defaultName="nas.lan" defaultAnswer="192.168.1.50" onDone={() => {}} onCancel={() => {}} />);
  expect(screen.getByLabelText(/^Name/)).toHaveValue("nas.lan");
});
