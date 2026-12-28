import { notifications } from "@mantine/notifications";
import type { ReactNode } from "react";
import { describeError } from "../api/client";

export const notifyOk = (message: string) => notifications.show({ color: "teal", message });
export const notifyError = (e: unknown, title?: string) =>
  notifications.show({ color: "red", title, message: describeError(e), autoClose: 10_000 });
export const notifyWarn = (title: string, message: ReactNode) =>
  notifications.show({ color: "yellow", title, message, autoClose: false });

export const hideNotification = (id: string) => notifications.hide(id);
