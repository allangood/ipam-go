import { describe, expect, it } from "vitest";
import { clampPage, pageCount } from "./pages";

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
