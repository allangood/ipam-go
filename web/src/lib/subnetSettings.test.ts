import type { SubnetSettings } from "../api/types";
import { checkForm, formatSeconds, splitSeconds, toForm, toInput } from "./subnetSettings";

const settings: SubnetSettings = {
  id: 1, cidr: "192.168.1.0/24", fingerprint: "fp", editable: true, hookPath: "/h/libdhcp_subnet_cmds.so",
  pools: [{ key: "192.168.1.100-192.168.1.200", start: "192.168.1.100", end: "192.168.1.200" }],
  gateway: { custom: true, value: ["192.168.1.1"], inherited: [], locked: false },
  dnsServers: { custom: false, value: [], inherited: ["1.1.1.1"], locked: false },
  domainName: { custom: false, value: [], inherited: [], locked: false },
  leaseTime: { value: 3600, min: 3600, max: 3600, default: 7200 },
};

test("splitSeconds picks the largest exact unit", () => {
  expect(splitSeconds(86400)).toEqual({ amount: 1, unit: "days" });
  expect(splitSeconds(7200)).toEqual({ amount: 2, unit: "hours" });
  expect(splitSeconds(5400)).toEqual({ amount: 90, unit: "minutes" });
  expect(splitSeconds(4000)).toEqual({ amount: 4000, unit: "seconds" });
  expect(formatSeconds(3600)).toBe("1 hour");
  expect(formatSeconds(7200)).toBe("2 hours");
});

test("an untouched form sends back what was loaded", () => {
  expect(toInput(toForm(settings), settings, false)).toEqual({
    expectedFingerprint: "fp",
    pools: settings.pools,
    gateway: { custom: true, value: ["192.168.1.1"] },
    dnsServers: { custom: false, value: [] },
    domainName: { custom: false, value: [] },
    leaseTime: 3600,
    useDefaultLeaseTime: false,
    confirm: false,
  });
});

test("lists are split and trimmed, and the lease unit is applied", () => {
  const f = toForm(settings);
  const input = toInput(
    { ...f, dnsServers: { custom: true, text: "192.168.1.53, 1.1.1.1," }, domainName: { custom: true, text: " lan " }, leaseAmount: "2", leaseUnit: "days" },
    settings,
    true,
  );
  expect(input.dnsServers).toEqual({ custom: true, value: ["192.168.1.53", "1.1.1.1"] });
  expect(input.domainName).toEqual({ custom: true, value: ["lan"] });
  expect(input.leaseTime).toBe(172800);
  expect(input.confirm).toBe(true);
});

test("a locked option is sent back exactly as loaded", () => {
  const locked = { ...settings, gateway: { custom: true, value: ["C0A80101", "x"], inherited: [], locked: true } };
  expect(toInput(toForm(locked), locked, false).gateway).toEqual({ custom: true, value: ["C0A80101", "x"] });
});

test("checkForm finds incomplete input", () => {
  const f = toForm(settings);
  expect(checkForm(f)).toBeNull();
  expect(checkForm({ ...f, pools: [{ id: 9, key: "", start: "192.168.1.1", end: "" }] })).toMatch(/start and an end/);
  expect(checkForm({ ...f, leaseAmount: "1.5" })).toMatch(/whole number/);
  expect(checkForm({ ...f, leaseAmount: "", useDefaultLease: true })).toBeNull();
  expect(checkForm({ ...f, dnsServers: { custom: true, text: " " } })).toMatch(/DNS servers/);
});
