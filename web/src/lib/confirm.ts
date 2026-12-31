import { useSyncExternalStore } from "react";
import { ApiError } from "../api/client";

export type Ask = (warnings: string[]) => boolean | Promise<boolean>;

export interface ConfirmOptions {
  title: string;
  message?: string;
  items?: string[];
  /** Text of the accept button. Name the action, such as "Delete reservation". */
  action: string;
  danger?: boolean;
  checkbox?: string;
}
export type ConfirmResult = { checked: boolean } | null;
export interface ConfirmRequest extends ConfirmOptions { id: number; settle: (r: ConfirmResult) => void }

let current: ConfirmRequest | null = null;
let nextId = 0;
const listeners = new Set<() => void>();
function set(r: ConfirmRequest | null) {
  current = r;
  listeners.forEach((l) => l());
}

/** Asks the user in a dialog. Resolves to null when they cancel. Needs <ConfirmHost /> on the page. */
export function confirmAction(options: ConfirmOptions): Promise<ConfirmResult> {
  current?.settle(null); // only one question at a time
  return new Promise((resolve) => {
    const id = ++nextId;
    set({
      ...options, id,
      settle: (r) => {
        if (current?.id === id) set(null);
        resolve(r);
      },
    });
  });
}

export const useConfirmRequest = () =>
  useSyncExternalStore((l) => { listeners.add(l); return () => listeners.delete(l); }, () => current);

export const askInDialog: Ask = async (warnings) =>
  (await confirmAction({ title: "Check before saving", items: warnings, action: "Save anyway" })) !== null;

// Sends a change. If the server answers 422 with warnings, asks the user and resends with confirm=true.
// Resolves to undefined when the user declines.
export async function withConfirm<T>(send: (confirm: boolean) => Promise<T>, ask: Ask = askInDialog): Promise<T | undefined> {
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
