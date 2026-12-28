import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Notifications } from "@mantine/notifications";
import { renderWithProviders } from "../test/render";
import { ReservationForm } from "./ReservationForm";
import type { KeaSubnet, Reservation } from "../api/types";

const subnets: KeaSubnet[] = [{ id: 1, cidr: "192.168.1.0/24", pools: [] }];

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

const fromLease = {
  subnetId: 1,
  hwAddress: "aa:bb:cc:00:01:51",
  ipAddress: "192.168.1.151",
  hostname: "Living Room TV",
};

test("convert from a lease: prefilled, hostname cleaned, DNS name suggested, POSTs the reservation", async () => {
  const calls = mockFetch([{ status: 200, body: { reservation: { ipAddress: "192.168.1.151" } } }]);
  const onDone = vi.fn();
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" initial={fromLease} onDone={onDone} onCancel={() => {}} />);
  expect(screen.getByLabelText(/MAC address/)).toHaveValue("aa:bb:cc:00:01:51");
  expect(screen.getByLabelText(/Hostname/)).toHaveValue("living-room-tv");
  expect(screen.getByLabelText(/DNS name/)).toHaveValue("living-room-tv.lan");
  await userEvent.click(screen.getByRole("button", { name: "Reserve" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  expect(calls).toHaveLength(1);
  expect(calls[0]).toEqual({
    url: "/api/reservations",
    method: "POST",
    body: { subnetId: 1, hwAddress: "aa:bb:cc:00:01:51", ipAddress: "192.168.1.151", hostname: "living-room-tv", dnsName: "living-room-tv.lan", confirm: false },
  });
});

test("typing a hostname updates the suggested DNS name until the DNS name is edited", async () => {
  mockFetch([]);
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" initial={{ subnetId: 1 }} onDone={() => {}} onCancel={() => {}} />);
  await userEvent.type(screen.getByLabelText(/Hostname/), "nas");
  expect(screen.getByLabelText(/DNS name/)).toHaveValue("nas.lan");
  await userEvent.clear(screen.getByLabelText(/DNS name/));
  await userEvent.type(screen.getByLabelText(/DNS name/), "files.lan");
  await userEvent.type(screen.getByLabelText(/Hostname/), "2");
  expect(screen.getByLabelText(/DNS name/)).toHaveValue("files.lan");
});

test("warnings are confirmed and the request is resent with confirm=true", async () => {
  const calls = mockFetch([
    { status: 422, body: { error: "confirmation required", warnings: ["192.168.1.151 is inside the dynamic pool"] } },
    { status: 200, body: { reservation: {} } },
  ]);
  const ask = vi.fn(() => true);
  const onDone = vi.fn();
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" initial={fromLease} onDone={onDone} onCancel={() => {}} ask={ask} />);
  await userEvent.click(screen.getByRole("button", { name: "Reserve" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  expect(ask).toHaveBeenCalledWith(["192.168.1.151 is inside the dynamic pool"]);
  expect((calls[1].body as { confirm: boolean }).confirm).toBe(true);
});

test("declining the warnings sends nothing more and keeps the form open", async () => {
  const calls = mockFetch([{ status: 422, body: { error: "confirmation required", warnings: ["in pool"] } }]);
  const onDone = vi.fn();
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" initial={fromLease} onDone={onDone} onCancel={() => {}} ask={() => false} />);
  await userEvent.click(screen.getByRole("button", { name: "Reserve" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "Reserve" })).toBeEnabled());
  expect(calls).toHaveLength(1);
  expect(onDone).not.toHaveBeenCalled();
});

test("server errors are shown in the form", async () => {
  mockFetch([{ status: 502, body: { error: "save Kea config failed", detail: "permission denied", step: "save Kea config" } }]);
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" initial={fromLease} onDone={() => {}} onCancel={() => {}} />);
  await userEvent.click(screen.getByRole("button", { name: "Reserve" }));
  expect(await screen.findByText("save Kea config failed: permission denied")).toBeInTheDocument();
});

test("edit mode: MAC fixed, PUT with expected values, offers to move the DNS name", async () => {
  const calls = mockFetch([{ status: 200, body: { reservation: {} } }]);
  const edit: Reservation = {
    subnetId: 1, hwAddress: "aa:bb:cc:dd:ee:01", ipAddress: "192.168.1.50", hostname: "nas",
    identifierType: "hw-address", identifier: "aa:bb:cc:dd:ee:01", readOnly: false, dnsName: "nas.lan", dnsLinkBroken: false,
  };
  const onDone = vi.fn();
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" edit={edit} onDone={onDone} onCancel={() => {}} />);
  expect(screen.getByLabelText(/MAC address/)).toBeDisabled();
  expect(screen.queryByLabelText(/Also point/)).not.toBeInTheDocument();
  await userEvent.clear(screen.getByLabelText(/IP address/));
  await userEvent.type(screen.getByLabelText(/IP address/), "192.168.1.51");
  expect(screen.getByLabelText(/Also point nas.lan/)).toBeChecked();
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  expect(calls[0].url).toBe("/api/reservations/1/aa%3Abb%3Acc%3Add%3Aee%3A01");
  expect(calls[0].method).toBe("PUT");
  expect(calls[0].body).toEqual({
    expectedIpAddress: "192.168.1.50", expectedHostname: "nas", ipAddress: "192.168.1.51", hostname: "nas", updateDns: true, confirm: false,
  });
});

test("edit mode: hostname-only change sends updateDns false (checkbox hidden)", async () => {
  const calls = mockFetch([{ status: 200, body: { reservation: {} } }]);
  const edit: Reservation = {
    subnetId: 1, hwAddress: "aa:bb:cc:dd:ee:01", ipAddress: "192.168.1.50", hostname: "nas",
    identifierType: "hw-address", identifier: "aa:bb:cc:dd:ee:01", readOnly: false, dnsName: "nas.lan", dnsLinkBroken: false,
  };
  const onDone = vi.fn();
  renderWithProviders(<ReservationForm keaSubnets={subnets} domain="lan" edit={edit} onDone={onDone} onCancel={() => {}} />);
  await userEvent.type(screen.getByLabelText(/Hostname/), "2");
  expect(screen.queryByLabelText(/Also point/)).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  expect((calls[0].body as { updateDns: boolean }).updateDns).toBe(false);
});

test("create with a failed DNS name offers a retry that posts the name the user typed", async () => {
  const calls = mockFetch([
    { status: 200, body: { reservation: { subnetId: 1, hwAddress: "aa:bb:cc:00:01:51", ipAddress: "192.168.1.151" }, dnsError: "adguard down" } },
    { status: 200, body: { reservation: {} } },
  ]);
  const onDone = vi.fn();
  renderWithProviders(
    <>
      <Notifications />
      <ReservationForm keaSubnets={subnets} domain="lan" initial={fromLease} onDone={onDone} onCancel={() => {}} />
    </>,
  );
  await userEvent.clear(screen.getByLabelText(/DNS name/));
  await userEvent.type(screen.getByLabelText(/DNS name/), "tv-custom.lan");
  await userEvent.click(screen.getByRole("button", { name: "Reserve" }));
  await waitFor(() => expect(onDone).toHaveBeenCalled());
  await userEvent.click(await screen.findByRole("button", { name: /Retry DNS name tv-custom.lan/ }));
  await waitFor(() => expect(calls).toHaveLength(2));
  expect(calls[1].url).toBe("/api/reservations/1/aa%3Abb%3Acc%3A00%3A01%3A51/dns");
  expect(calls[1].method).toBe("POST");
  expect(calls[1].body).toEqual({ dnsName: "tv-custom.lan" });
});
