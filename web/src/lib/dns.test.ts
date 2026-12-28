import { suggestDnsName } from "./dns";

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
