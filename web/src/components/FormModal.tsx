import { createContext, useContext, useState, type ReactNode } from "react";
import { Button, Group, Modal, Text } from "@mantine/core";
import { useConfirmRequest } from "../lib/confirm";
import { useScreen } from "../lib/screen";
import { ReturnFocus } from "./ReturnFocus";

type Busy = [boolean, (busy: boolean) => void];
const BusyContext = createContext<Busy | null>(null);

/** Whether the form is saving. Inside a FormModal this also keeps the window open. */
export function useFormBusy(): Busy {
  const own = useState(false);
  return useContext(BusyContext) ?? own;
}

/** The window of every add and edit form. Mount it only while it is open. */
export function FormModal({ title, onClose, size = "md", children }: { title: string; onClose: () => void; size?: string; children: ReactNode }) {
  const busy = useState(false);
  const phone = useScreen() === "phone";
  const asking = useConfirmRequest() !== null;
  return (
    <>
      <ReturnFocus />
      <Modal
        opened
        onClose={() => !busy[0] && onClose()} // closing while saving would hide a failure
        closeOnEscape={!asking}
        closeButtonProps={{ disabled: busy[0], "aria-label": "Close" }}
        title={<Text fw={650}>{title}</Text>}
        size={size}
        fullScreen={phone}
      >
        <BusyContext value={busy}>{children}</BusyContext>
      </Modal>
    </>
  );
}

export function FormActions({ submit, onCancel, busy }: { submit: string; onCancel: () => void; busy: boolean }) {
  return (
    <Group justify="flex-end">
      <Button variant="default" onClick={onCancel} disabled={busy}>Cancel</Button>
      <Button type="submit" loading={busy}>{submit}</Button>
    </Group>
  );
}
