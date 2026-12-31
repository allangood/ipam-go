import type { ReactNode } from "react";
import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import type { Subnet, SubnetSettings } from "../api/types";
import { renderWithProviders } from "../test/render";
import { FormModal } from "./FormModal";
import { SubnetForm } from "./SubnetForm";

const settings: SubnetSettings = {
  id: 1, cidr: "192.168.1.0/24", fingerprint: "fp1", editable: true, hookPath: "/h/libdhcp_subnet_cmds.so",
  pools: [{ key: "192.168.1.100-192.168.1.200", start: "192.168.1.100", end: "192.168.1.200" }],
  gateway: { custom: true, value: ["192.168.1.1"], inherited: [], locked: false },
  dnsServers: { custom: false, value: [], inherited: ["1.1.1.1"], locked: false },
  domainName: { custom: false, value: [], inherited: [], locked: false },
  leaseTime: { value: 3600, min: 3600, max: 3600, default: 7200 },
};

const subnet: Subnet = { id: 3, cidr: "192.168.1.0/24", name: "lan", keaSubnetId: 1, scanEnabled: true, createdAt: "" };

type Call = { url: string; method: string; body: any };
type Reply = { status: number; body: unknown };

/** Answers each route from its own list; the last answer of a list repeats. */
function mockFetch(routes: { settings?: Reply[]; saveSettings?: Reply[]; saveSubnet?: Reply[] } = {}): Call[] {
  const calls: Call[] = [];
  const next = (list: Reply[]) => (list.length > 1 ? list.shift()! : list[0]);
  const { settings: get = [ok(settings)], saveSettings = [ok(settings)], saveSubnet = [ok(subnet)] } = routes;
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    const method = init.method ?? "GET";
    calls.push({ url, method, body: init.body ? JSON.parse(init.body as string) : undefined });
    const r = url === "/api/kea/subnets"
      ? ok([{ id: 1, cidr: "192.168.1.0/24" }, { id: 2, cidr: "192.168.2.0/24" }])
      : url === "/api/kea/subnets/1/settings" ? next(method === "PUT" ? saveSettings : get)
      : url === "/api/subnets/3" ? next(saveSubnet) : { status: 500, body: { error: `unexpected ${method} ${url}` } };
    return new Response(JSON.stringify(r.body), { status: r.status });
  }));
  return calls;
}
const ok = (body: unknown): Reply => ({ status: 200, body });
const puts = (calls: Call[]) => calls.filter((c) => c.method === "PUT");
const DHCP = "/api/kea/subnets/1/settings";
const save = () => userEvent.click(screen.getByRole("button", { name: "Save" }));
async function retype(label: string, text: string) {
  const field = await screen.findByLabelText(label);
  await userEvent.clear(field);
  await userEvent.type(field, text);
}
function open(of: Subnet = subnet, extra?: ReactNode) {
  const onClose = vi.fn();
  renderWithProviders(<>{extra}<FormModal title="Edit subnet" onClose={onClose}><SubnetForm subnet={of} onDone={onClose} onCancel={onClose} /></FormModal></>);
  return onClose;
}

afterEach(() => vi.unstubAllGlobals());

test("one Save sends the DHCP part first and then the rest", async () => {
  const calls = mockFetch();
  const onClose = open();
  await retype("Gateway", "192.168.1.9");
  await retype("Name", "home");
  await save();
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls).map((c) => c.url)).toEqual([DHCP, "/api/subnets/3"]);
  expect(puts(calls)[0].body).toMatchObject({ expectedFingerprint: "fp1", gateway: { custom: true, value: ["192.168.1.9"] } });
  expect(puts(calls)[1].body).toEqual({ name: "home", keaSubnetId: 1, scanEnabled: true });
});

test("renaming never writes to Kea", async () => {
  const calls = mockFetch();
  const onClose = open();
  await screen.findByLabelText("Gateway");
  await retype("Name", "home");
  await save();
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls).map((c) => c.url)).toEqual(["/api/subnets/3"]);
});

test("saving without a change sends nothing", async () => {
  const calls = mockFetch();
  const onClose = open();
  await screen.findByLabelText("Gateway");
  await save();
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls)).toEqual([]);
});

test("resizes a pool and overrides DNS after the warnings are accepted", async () => {
  const warn = { status: 422, body: { error: "confirmation required", warnings: ["1 active lease"] } };
  const calls = mockFetch({ saveSettings: [warn, ok(settings)] });
  const onClose = open();
  await retype("Pool 1 end", "192.168.1.150");
  await userEvent.click(screen.getByLabelText("Custom DNS servers"));
  expect(screen.getByLabelText("DNS servers")).toHaveValue("1.1.1.1");
  await userEvent.type(screen.getByLabelText("DNS servers"), ", 9.9.9.9");
  await save();
  expect(await screen.findByText("1 active lease")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Save anyway" }));
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls).map((c) => c.body.confirm)).toEqual([false, true]);
  expect(puts(calls)[1].body).toMatchObject({
    pools: [{ key: "192.168.1.100-192.168.1.200", start: "192.168.1.100", end: "192.168.1.150" }],
    dnsServers: { custom: true, value: ["1.1.1.1", "9.9.9.9"] },
  });
});

test("declining the warnings saves nothing and keeps the form", async () => {
  const calls = mockFetch({ saveSettings: [{ status: 422, body: { error: "confirmation required", warnings: ["1 active lease"] } }] });
  const onClose = open();
  await retype("Name", "home");
  await retype("Gateway", "192.168.1.9");
  await save();
  await screen.findByText("1 active lease");
  await userEvent.keyboard("{Escape}");
  await waitFor(() => expect(screen.getByRole("button", { name: "Save" })).toBeEnabled());
  expect(puts(calls)).toHaveLength(1);
  expect(onClose).not.toHaveBeenCalled();
  expect(screen.getByLabelText("Name")).toHaveValue("home");
  expect(screen.getByLabelText("Gateway")).toHaveValue("192.168.1.9");
});

test("when only the DHCP part is saved, the form says so and doesn't send it again", async () => {
  const saved = { ...settings, fingerprint: "fp2", gateway: { ...settings.gateway, value: ["192.168.1.9"] } };
  const calls = mockFetch({ saveSettings: [ok(saved)], saveSubnet: [{ status: 500, body: { error: "disk full" } }, ok(subnet)] });
  const onClose = open();
  await retype("Gateway", "192.168.1.9");
  await retype("Name", "home");
  await save();
  expect(await screen.findByText("The DHCP settings were saved, but the rest was not: disk full")).toBeInTheDocument();
  expect(onClose).not.toHaveBeenCalled();
  await save();
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls).map((c) => c.url)).toEqual([DHCP, "/api/subnets/3", "/api/subnets/3"]);
});

test("adds and deletes pools and uses the default lease time", async () => {
  const calls = mockFetch();
  const onClose = open();
  await userEvent.click(await screen.findByRole("button", { name: "Add pool" }));
  await userEvent.click(screen.getByRole("button", { name: "Delete pool 1" }));
  await userEvent.type(screen.getByLabelText("Pool 1 start"), "192.168.1.20");
  await userEvent.type(screen.getByLabelText("Pool 1 end"), "192.168.1.30");
  await userEvent.click(screen.getByRole("button", { name: "Use server default" }));
  await save();
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls)[0].body).toMatchObject({ pools: [{ key: "", start: "192.168.1.20", end: "192.168.1.30" }], useDefaultLeaseTime: true });
});

test("without the hook the DHCP part is read-only, and the rest can be saved", async () => {
  const calls = mockFetch({ settings: [ok({ ...settings, editable: false })] });
  const onClose = open();
  expect(await screen.findByText(/"library": "\/h\/libdhcp_subnet_cmds.so"/)).toBeInTheDocument();
  expect(screen.getByLabelText("Pool 1 end")).toBeDisabled();
  await retype("Name", "home");
  await save();
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls).map((c) => c.url)).toEqual(["/api/subnets/3"]);
});

test("a locked option cannot be edited", async () => {
  mockFetch({ settings: [ok({ ...settings, gateway: { ...settings.gateway, locked: true } })] });
  open();
  expect(await screen.findByLabelText("Gateway")).toBeDisabled();
  expect(screen.getByLabelText("Custom gateway")).toBeDisabled();
});

test("when the DHCP settings can't be loaded, they can be retried and the rest still works", async () => {
  mockFetch({ settings: [{ status: 503, body: { error: "Kea is unreachable" } }, ok(settings)] });
  open();
  expect(await screen.findByText("Kea is unreachable")).toBeInTheDocument();
  expect(screen.getByLabelText("Name")).toBeEnabled();
  await userEvent.click(screen.getByRole("button", { name: "Retry" }));
  expect(await screen.findByLabelText("Gateway")).toHaveValue("192.168.1.1");
});

test("another Kea subnet hides the DHCP part, and its changes are not sent", async () => {
  const calls = mockFetch();
  const onClose = open();
  await retype("Gateway", "192.168.1.9");
  await userEvent.click(screen.getByRole("combobox", { name: "Kea subnet" }));
  await userEvent.click(await screen.findByRole("option", { name: "192.168.2.0/24 (id 2)" }));
  expect(screen.queryByLabelText("Gateway")).not.toBeInTheDocument();
  expect(screen.getByText(/Save first to see the DHCP settings of the new subnet/)).toHaveTextContent("Your DHCP changes will not be saved.");
  await save();
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls)).toEqual([{ url: "/api/subnets/3", method: "PUT", body: { name: "lan", keaSubnetId: 2, scanEnabled: true } }]);
});

test("a subnet without a Kea subnet says to link one", async () => {
  const calls = mockFetch();
  open({ ...subnet, keaSubnetId: null });
  expect(await screen.findByText(/Link a Kea subnet/)).toBeInTheDocument();
  expect(calls.some((c) => c.url.endsWith("/settings"))).toBe(false);
});

test("a conflict keeps the input and the old fingerprint until the user reloads", async () => {
  const conflict = { status: 409, body: { error: "the subnet was changed" } };
  const calls = mockFetch({
    settings: [ok(settings), ok({ ...settings, fingerprint: "fp2", gateway: { ...settings.gateway, value: ["192.168.1.2"] } })],
    saveSettings: [conflict, conflict, ok(settings)],
  });
  const onClose = open();
  await retype("Name", "home");
  await retype("Gateway", "192.168.1.9");
  await save();
  expect(await screen.findByText("the subnet was changed")).toBeInTheDocument();
  await save();
  await waitFor(() => expect(puts(calls)).toHaveLength(2));
  expect(puts(calls)[1].body.expectedFingerprint).toBe("fp1");
  await userEvent.click(await screen.findByRole("button", { name: "Reload DHCP settings" }));
  await waitFor(() => expect(screen.getByLabelText("Gateway")).toHaveValue("192.168.1.2"));
  expect(screen.getByLabelText("Name")).toHaveValue("home");
  await retype("Gateway", "192.168.1.9");
  await save();
  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(puts(calls)[2].body.expectedFingerprint).toBe("fp2");
});

test("a background refetch does not replace the fingerprint the form was opened with", async () => {
  const calls = mockFetch({
    settings: [ok(settings), ok({ ...settings, fingerprint: "fp2", gateway: { ...settings.gateway, value: ["192.168.1.2"] } })],
    saveSettings: [{ status: 409, body: { error: "the subnet was changed" } }],
  });
  let qc!: QueryClient;
  function Grab() {
    qc = useQueryClient();
    return null;
  }
  open(subnet, <Grab />);
  await screen.findByLabelText("Gateway");
  await act(() => qc.invalidateQueries()); // what every other change in the app does
  expect(calls.filter((c) => c.url === DHCP)).toHaveLength(2);
  await retype("Gateway", "192.168.1.9");
  await save();
  await waitFor(() => expect(puts(calls)).toHaveLength(1));
  expect(puts(calls)[0].body.expectedFingerprint).toBe("fp1");
});

test("the form cannot be closed while saving, so a failure is always shown", async () => {
  mockFetch();
  const answer = globalThis.fetch;
  let fail!: () => void;
  vi.stubGlobal("fetch", vi.fn((url: string, init: RequestInit) => init.method === "PUT"
    ? new Promise<Response>((resolve) => { fail = () => resolve(new Response(JSON.stringify({ error: "save Kea config failed" }), { status: 502 })); })
    : answer(url, init)));
  const onClose = open();
  await retype("Gateway", "192.168.1.9");
  await save();
  expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
  await userEvent.keyboard("{Escape}");
  expect(onClose).not.toHaveBeenCalled();
  fail();
  expect(await screen.findByText("save Kea config failed")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(onClose).toHaveBeenCalled();
});
