import { withConfirm } from "./confirm";
import { ApiError } from "../api/client";

test("returns the result when there are no warnings", async () => {
  const send = vi.fn(async (_confirm: boolean) => "done");
  await expect(withConfirm(send, () => true)).resolves.toBe("done");
  expect(send).toHaveBeenCalledTimes(1);
  expect(send).toHaveBeenCalledWith(false);
});

test("asks on 422 warnings and resends with confirm=true", async () => {
  const send = vi.fn(async (confirm: boolean) => {
    if (!confirm) throw new ApiError(422, "confirmation required", undefined, undefined, ["in pool"]);
    return "done";
  });
  const ask = vi.fn(() => true);
  await expect(withConfirm(send, ask)).resolves.toBe("done");
  expect(ask).toHaveBeenCalledWith(["in pool"]);
  expect(send).toHaveBeenLastCalledWith(true);
});

test("returns undefined when the user declines", async () => {
  const send = vi.fn(async () => {
    throw new ApiError(422, "confirmation required", undefined, undefined, ["in pool"]);
  });
  await expect(withConfirm(send, () => false)).resolves.toBeUndefined();
  expect(send).toHaveBeenCalledTimes(1);
});

test("other errors are rethrown", async () => {
  const send = vi.fn(async () => {
    throw new ApiError(400, "bad MAC");
  });
  await expect(withConfirm(send, () => true)).rejects.toThrow("bad MAC");
});
