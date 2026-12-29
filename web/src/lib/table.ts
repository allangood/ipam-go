export type SortDir = "asc" | "desc";
export interface Sort<K extends string> { key: K; dir: SortDir }

/** A value to sort by. null, undefined and "" always sort last, whatever the direction. */
export type SortValue = string | number | null | undefined;

/** Returns the IPv4 address as a number for sorting, or null if it is not one. */
export function ipToNumber(ip: string): number | null {
  const parts = ip.split(".");
  if (parts.length !== 4) return null;
  let n = 0;
  for (const p of parts) {
    if (!/^\d{1,3}$/.test(p) || Number(p) > 255) return null;
    n = n * 256 + Number(p);
  }
  return n;
}

/** Sorts CIDRs by network address, then by prefix length. */
export function cidrSortValue(cidr: string): number | null {
  const [ip, len] = cidr.split("/");
  const n = ipToNumber(ip);
  return n === null ? null : n * 64 + Number(len ?? 32);
}

/** Returns the time as a number for sorting, or null if there is none. */
export function timeSortValue(iso: string | null | undefined): number | null {
  if (!iso) return null;
  const t = Date.parse(iso);
  return Number.isNaN(t) ? null : t;
}

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });
const isEmpty = (v: SortValue) => v === null || v === undefined || v === "" || (typeof v === "number" && Number.isNaN(v));

export function compareValues(a: SortValue, b: SortValue): number {
  if (typeof a === "number" && typeof b === "number") return a - b;
  return collator.compare(String(a), String(b));
}

/** Returns a sorted copy of rows. Empty values go last. Ties keep their original order. */
export function sortRows<T, K extends string>(rows: T[], sort: Sort<K> | null, by: Record<K, (row: T) => SortValue>): T[] {
  if (!sort) return rows;
  const get = by[sort.key];
  const sign = sort.dir === "asc" ? 1 : -1;
  return rows
    .map((row, i) => ({ row, i, v: get(row) }))
    .sort((x, y) => {
      const ex = isEmpty(x.v), ey = isEmpty(y.v);
      if (ex || ey) return ex === ey ? x.i - y.i : ex ? 1 : -1;
      return sign * compareValues(x.v, y.v) || x.i - y.i;
    })
    .map((x) => x.row);
}

/** Clicking the sorted column flips its direction. Clicking another column sorts it ascending. */
export function nextSort<K extends string>(current: Sort<K> | null, key: K): Sort<K> {
  if (current?.key === key) return { key, dir: current.dir === "asc" ? "desc" : "asc" };
  return { key, dir: "asc" };
}

/** True when the query is empty or any value contains it, case ignored. */
export function matchesSearch(query: string, values: (string | number | null | undefined)[]): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  return values.some((v) => v !== null && v !== undefined && String(v).toLowerCase().includes(q));
}
