import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import type { SubnetSettings } from "../api/types";
import { renderWithProviders } from "../test/render";
import { SubnetSettingsModal } from "./SubnetSettingsModal";

const settings: SubnetSettings = {
  id: 1, cidr: "192.168.1.0/24", fingerprint: "fp1", editable: true, hookPath: "/h/libdhcp_subnet_cmds.so",
  pools: [{ key: "192.168.1.100-192.168.1.200", start: "192.168.1.100", end: "192.168.1.200" }],
  gateway: { custom: true, value: ["192.168.1.1"], inherited: [], locked: false },
  dnsServers: { custom: false, value: [], inherited: ["1.1.1.1"], locked: false },
  domainName: { custom: false, value: [], inherited: [], locked: false },
  leaseTime: { value: 3600, min: 3600, max: 3600, default: 7200 },
};

type Call = { url: string; method: string; body: any };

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
const puts = (calls: Call[]) => calls.filter((c) => c.method === "PUT");

afterEach(() => vi.unstubAllGlobals());

test("resizes a pool, overrides DNS and saves after confirmation", async () => {
  const calls = mockFetch([
    { status: 200, body: settings },
    { status: 422, body: { error: "confirmation required", warnings: ["1 active lease"] } },
    { status: 200, body: settings },
  ]);
  const onClose = vi.fn();
  const ask = vi.fn(() => true);
  renderWithProviders(<SubnetSettingsModal keaSubnetId={1} onClose={onClose} ask={ask} />);
  const end = await screen.findByLabelText("Pool 1 end");
  await userEvent.clear(end);
  await userEvent.type(end, "192.168.1.150");
  await userEvent.click(screen.getByLabelText("Custom DNS servers"));
  expect(screen.getByLabelText("DNS servers")).toHaveValue("1.1.1.1");
  await userEvent.type(screen.getByLabelText("DNS servers"), ", 9.9.9.9");
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(ask).toHaveBeenCalledWith(["1 active lease"]);
  const sent = puts(calls);
  expect(sent.map((c) => c.body.confirm)).toEqual([false, true]);
  expect(sent[0].url).toBe("/api/kea/subnets/1/settings");
  expect(sent[0].body).toMatchObject({
    expectedFingerprint: "fp1",
    pools: [{ key: "192.168.1.100-192.168.1.200", start: "192.168.1.100", end: "192.168.1.150" }],
    dnsServers: { custom: true, value: ["1.1.1.1", "9.9.9.9"] },
  });
});

test("adds and removes pools and uses the default lease time", async () => {
  const calls = mockFetch([{ status: 200, body: settings }, { status: 200, body: settings }]);
  const onClose = vi.fn();
  renderWithProviders(<SubnetSettingsModal keaSubnetId={1} onClose={onClose} />);
  await userEvent.click(await screen.findByRole("button", { name: "Add pool" }));
  await userEvent.click(screen.getByRole("button", { name: "Delete pool 1" }));
  await userEvent.type(screen.getByLabelText("Pool 1 start"), "192.168.1.20");
  await userEvent.type(screen.getByLabelText("Pool 1 end"), "192.168.1.30");
  await userEvent.click(screen.getByRole("button", { name: "Use server default" }));
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls)[0].body).toMatchObject({
    pools: [{ key: "", start: "192.168.1.20", end: "192.168.1.30" }],
    useDefaultLeaseTime: true,
  });
});

test("without the hook the form is read-only and shows the line to add", async () => {
  mockFetch([{ status: 200, body: { ...settings, editable: false } }]);
  renderWithProviders(<SubnetSettingsModal keaSubnetId={1} onClose={() => {}} />);
  expect(await screen.findByText(/"library": "\/h\/libdhcp_subnet_cmds.so"/)).toBeInTheDocument();
  expect(screen.getByLabelText("Pool 1 end")).toBeDisabled();
  expect(screen.queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
});

test("a locked option cannot be edited", async () => {
  mockFetch([{ status: 200, body: { ...settings, gateway: { ...settings.gateway, locked: true } } }]);
  renderWithProviders(<SubnetSettingsModal keaSubnetId={1} onClose={() => {}} />);
  expect(await screen.findByLabelText("Gateway")).toBeDisabled();
  expect(screen.getByLabelText("Custom gateway")).toBeDisabled();
});

test("a conflict keeps the input and the old fingerprint until the user reloads", async () => {
  const conflict = { status: 409, body: { error: "the subnet was changed" } };
  const calls = mockFetch([
    { status: 200, body: settings },
    conflict,
    conflict,
    { status: 200, body: { ...settings, fingerprint: "fp2", gateway: { ...settings.gateway, value: ["192.168.1.2"] } } },
    { status: 200, body: settings },
  ]);
  const onClose = vi.fn();
  renderWithProviders(<SubnetSettingsModal keaSubnetId={1} onClose={onClose} />);
  const gw = await screen.findByLabelText("Gateway");
  await userEvent.clear(gw);
  await userEvent.type(gw, "192.168.1.9");
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  expect(await screen.findByText("the subnet was changed")).toBeInTheDocument();
  window.dispatchEvent(new Event("visibilitychange")); // what makes TanStack Query refetch on focus
  expect(screen.getByLabelText("Gateway")).toHaveValue("192.168.1.9");
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(puts(calls)).toHaveLength(2));
  expect(puts(calls)[1].body.expectedFingerprint).toBe("fp1");
  await userEvent.click(await screen.findByRole("button", { name: "Reload current settings" }));
  await waitFor(() => expect(screen.getByLabelText("Gateway")).toHaveValue("192.168.1.2"));
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls)[2].body.expectedFingerprint).toBe("fp2");
});

test("a background refetch does not replace the fingerprint the form was opened with", async () => {
  const calls = mockFetch([
    { status: 200, body: settings },
    { status: 200, body: { ...settings, fingerprint: "fp2", gateway: { ...settings.gateway, value: ["192.168.1.2"] } } },
    { status: 409, body: { error: "the subnet was changed" } },
  ]);
  let qc!: QueryClient;
  function Grab() {
    qc = useQueryClient();
    return null;
  }
  renderWithProviders(<><Grab /><SubnetSettingsModal keaSubnetId={1} onClose={() => {}} /></>);
  await screen.findByLabelText("Gateway");
  await act(() => qc.invalidateQueries()); // what every other change in the app does
  expect(calls).toHaveLength(2);
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(puts(calls)).toHaveLength(1));
  expect(puts(calls)[0].body.expectedFingerprint).toBe("fp1");
});

test("the form cannot be closed while saving, so a failure is always shown", async () => {
  let fail!: () => void;
  vi.stubGlobal(
    "fetch",
    vi.fn((_url: string, init: RequestInit) =>
      init.method === "PUT"
        ? new Promise<Response>((resolve) => {
            fail = () => resolve(new Response(JSON.stringify({ error: "save Kea config failed" }), { status: 502 }));
          })
        : Promise.resolve(new Response(JSON.stringify(settings), { status: 200 })),
    ),
  );
  const onClose = vi.fn();
  renderWithProviders(<SubnetSettingsModal keaSubnetId={1} onClose={onClose} />);
  await userEvent.click(await screen.findByRole("button", { name: "Save" }));
  expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
  await userEvent.keyboard("{Escape}");
  expect(onClose).not.toHaveBeenCalled();
  fail();
  expect(await screen.findByText("save Kea config failed")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(onClose).toHaveBeenCalled();
});
