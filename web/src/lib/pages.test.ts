import { describe, expect, it } from "vitest";
import { changelogPath, clampPage, pageCount } from "./pages";

describe("pages", () => {
  it("counts at least one page", () => {
    expect(pageCount(0, 50)).toBe(1);
    expect(pageCount(51, 50)).toBe(2);
  });
  it("clamps into range", () => {
    expect(clampPage(5, 2)).toBe(2);
    expect(clampPage(0, 2)).toBe(1);
    expect(clampPage(2, 2)).toBe(2);
  });
});

it("changelogPath sends only what differs from the default", () => {
  const f = { search: "", result: "", sort: "time", dir: "desc" } as const;
  expect(changelogPath(2, 50, f)).toBe("/changelog?limit=50&offset=50");
  expect(changelogPath(1, 50, { search: " nas & co ", result: "error", sort: "action", dir: "asc" })).toBe(
    "/changelog?limit=50&offset=0&q=nas+%26+co&result=error&sort=action&order=asc",
  );
});
