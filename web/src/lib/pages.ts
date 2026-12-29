export function pageCount(total: number, pageSize: number): number {
  return Math.max(1, Math.ceil(total / pageSize));
}

export function clampPage(page: number, pages: number): number {
  return Math.min(Math.max(1, page), pages);
}

export type ChangeSortKey = "time" | "action" | "target" | "result";
export interface ChangeFilter { search: string; result: "" | "ok" | "error"; sort: ChangeSortKey; dir: "asc" | "desc" }

/** The /changelog URL for one page, leaving out parameters that are at their default. */
export function changelogPath(page: number, pageSize: number, f: ChangeFilter): string {
  const p = new URLSearchParams({ limit: String(pageSize), offset: String((page - 1) * pageSize) });
  if (f.search.trim()) p.set("q", f.search.trim());
  if (f.result) p.set("result", f.result);
  if (f.sort !== "time") p.set("sort", f.sort);
  if (f.dir === "asc") p.set("order", "asc");
  return `/changelog?${p}`;
}
