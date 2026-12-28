import { notifications } from "@mantine/notifications";
import { describeError } from "../api/client";

export const notifyOk = (message: string) => notifications.show({ color: "teal", message });
export const notifyError = (e: unknown, title?: string) =>
  notifications.show({ color: "red", title, message: describeError(e), autoClose: 10_000 });
export const notifyWarn = (title: string, message: string) =>
  notifications.show({ color: "yellow", title, message, autoClose: false });
