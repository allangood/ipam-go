import { cidrSortValue, ipToNumber, matchesSearch, nextSort, sortRows, timeSortValue } from "./table";

test("ipToNumber orders addresses numerically", () => {
  expect(ipToNumber("10.0.0.2")! < ipToNumber("10.0.0.10")!).toBe(true);
  expect(ipToNumber("192.168.1.255")).toBe(0xc0a801ff);
  expect(ipToNumber("nas.lan")).toBeNull();
  expect(ipToNumber("1.2.3.256")).toBeNull();
  expect(ipToNumber("1.2.3")).toBeNull();
});

test("cidrSortValue orders by network, then prefix", () => {
  const sorted = ["10.0.1.0/24", "10.0.0.0/24", "10.0.0.0/16"].sort((a, b) => cidrSortValue(a)! - cidrSortValue(b)!);
  expect(sorted).toEqual(["10.0.0.0/16", "10.0.0.0/24", "10.0.1.0/24"]);
});

test("timeSortValue ignores missing and broken times", () => {
  expect(timeSortValue(null)).toBeNull();
  expect(timeSortValue("nope")).toBeNull();
  expect(timeSortValue("2026-01-01T00:00:00Z")).toBe(Date.UTC(2026, 0, 1));
});

type Row = { ip: string; name: string };
const rows: Row[] = [
  { ip: "10.0.0.10", name: "beta" },
  { ip: "10.0.0.2", name: "" },
  { ip: "10.0.0.9", name: "Alpha" },
  { ip: "10.0.0.1", name: "host10" },
  { ip: "10.0.0.3", name: "host9" },
];
const by = { ip: (r: Row) => ipToNumber(r.ip), name: (r: Row) => r.name };

test("sortRows sorts numbers and text, keeping empty values last", () => {
  expect(sortRows(rows, { key: "ip", dir: "asc" }, by).map((r) => r.ip)).toEqual([
    "10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.9", "10.0.0.10",
  ]);
  expect(sortRows(rows, { key: "name", dir: "asc" }, by).map((r) => r.name)).toEqual(["Alpha", "beta", "host9", "host10", ""]);
  expect(sortRows(rows, { key: "name", dir: "desc" }, by).map((r) => r.name)).toEqual(["host10", "host9", "beta", "Alpha", ""]);
});

test("sortRows without a sort keeps the order and does not copy", () => {
  expect(sortRows(rows, null, by)).toBe(rows);
});

test("nextSort flips the same column and starts others ascending", () => {
  expect(nextSort(null, "ip")).toEqual({ key: "ip", dir: "asc" });
  expect(nextSort({ key: "ip", dir: "asc" }, "ip")).toEqual({ key: "ip", dir: "desc" });
  expect(nextSort({ key: "ip", dir: "desc" }, "ip")).toEqual({ key: "ip", dir: "asc" });
  expect(nextSort({ key: "ip", dir: "desc" }, "name")).toEqual({ key: "name", dir: "asc" });
});

test("matchesSearch ignores case, blanks and missing values", () => {
  expect(matchesSearch("  ", ["x"])).toBe(true);
  expect(matchesSearch("NAS", [null, "nas.lan"])).toBe(true);
  expect(matchesSearch("12", [undefined, 12])).toBe(true);
  expect(matchesSearch("tv", ["nas.lan"])).toBe(false);
});
