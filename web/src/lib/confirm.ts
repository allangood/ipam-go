import { ApiError } from "../api/client";

export type Ask = (warnings: string[]) => boolean | Promise<boolean>;

export const askWithWindowConfirm: Ask = (warnings) => window.confirm(`${warnings.join("\n\n")}\n\nContinue anyway?`);

// Sends a change. If the server answers 422 with warnings, asks the user and resends with confirm=true.
// Resolves to undefined when the user declines.
export async function withConfirm<T>(send: (confirm: boolean) => Promise<T>, ask: Ask = askWithWindowConfirm): Promise<T | undefined> {
  try {
    return await send(false);
  } catch (e) {
    if (e instanceof ApiError && e.status === 422 && e.warnings?.length) {
      if (await ask(e.warnings)) return await send(true);
      return undefined;
    }
    throw e;
  }
}
