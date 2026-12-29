import { clientSyncBlocker, suggestDnsName } from "./dns";

// Same cases as TestSuggestDNSName in Go, so both sides suggest the same names.
test.each([
  ["laptop", "lan", "laptop.lan"],
  ["Living Room TV", "lan", "living-room-tv.lan"],
  ["host.example.com", "lan", "host.lan"],
  ["", "lan", ""],
  ["--", "lan", ""],
  ["ÄBC", "lan", "bc.lan"],
  ["laptop", "", "laptop"],
  ["a".repeat(70), "lan", "a".repeat(63) + ".lan"],
])("suggestDnsName(%j, %j) = %j", (host, domain, want) => {
  expect(suggestDnsName(host, domain)).toBe(want);
});

test.each([
  ["nas.lan", "192.168.1.50", false],
  ["nas.lan", "fd00::50", false],
  ["*.dev.lan", "192.168.1.70", true],
  ["proxy.lan", "nas.lan", true],
  ["bad.lan", "192.168.1.256", true],
])("clientSyncBlocker(%j, %j) blocks: %j", (domain, answer, blocked) => {
  expect(clientSyncBlocker({ domain, answer }) !== null).toBe(blocked);
});
