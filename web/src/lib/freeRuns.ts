import type { IPEntry, Status } from "../api/types";
import { filterEntries } from "./status";
import { ipToNumber } from "./table";

export type MapRow =
  | { kind: "entry"; entry: IPEntry }
  | { kind: "run"; key: string; first: string; last: string; count: number; open: boolean };

const MIN_RUN = 3;
const num = (e: IPEntry) => ipToNumber(e.ip) ?? NaN;

/** Free, and nothing else is known about it. */
const isPlainFree = (e: IPEntry) => e.status === "free" && !e.dnsNames?.length && !e.label && !e.note && !e.lastSeen;

/**
 * The matching addresses, with the plain free ones apart: the page hides those until asked.
 * The status filter is only about known addresses.
 */
export function splitFree(entries: IPEntry[], statuses: Status[], search: string) {
  return {
    known: filterEntries(entries.filter((e) => !isPlainFree(e)), statuses, search),
    free: filterEntries(entries.filter(isPlainFree), [], search),
  };
}

/** Collapses runs of plain free addresses. A run is identified by its lowest address. */
export function groupFree(entries: IPEntry[], o: { byIp: boolean; searching: boolean; open: ReadonlySet<string> }): MapRow[] {
  if (o.searching) return entries.map((entry) => ({ kind: "entry", entry }));
  const list = o.byIp
    ? entries
    : [...entries.filter((e) => !isPlainFree(e)), ...entries.filter(isPlainFree).sort((a, b) => num(a) - num(b))];
  const rows: MapRow[] = [];
  let run: IPEntry[] = [];
  const flush = () => {
    if (run.length >= MIN_RUN) {
      const [first, last] = num(run[0]) < num(run[run.length - 1]) ? [run[0].ip, run[run.length - 1].ip] : [run[run.length - 1].ip, run[0].ip];
      const open = o.open.has(first);
      rows.push({ kind: "run", key: first, first, last, count: run.length, open });
      if (!open) run = [];
    }
    rows.push(...run.map((entry) => ({ kind: "entry" as const, entry })));
    run = [];
  };
  for (const e of list) {
    if (!isPlainFree(e)) {
      flush();
      rows.push({ kind: "entry", entry: e });
      continue;
    }
    if (run.length > 0 && Math.abs(num(e) - num(run[run.length - 1])) !== 1) flush();
    run.push(e);
  }
  flush();
  return rows;
}
