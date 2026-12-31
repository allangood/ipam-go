import { useState } from "react";
import { Alert, Loader, Modal } from "@mantine/core";
import { useMediaQuery } from "@mantine/hooks";
import { describeError } from "../api/client";
import { useSubnetSettings } from "../api/hooks";
import type { Ask } from "../lib/confirm";
import { SubnetSettingsForm } from "./SubnetSettingsForm";

interface Props {
  keaSubnetId: number;
  onClose: () => void;
  ask?: Ask;
}

export function SubnetSettingsModal({ keaSubnetId, onClose, ask }: Props) {
  const phone = useMediaQuery("(max-width: 48em)");
  const q = useSubnetSettings(keaSubnetId);
  const [version, setVersion] = useState(0); // a new key gives the form fresh state after a reload

  const [busy, setBusy] = useState(false); // closing while saving would hide a failure

  async function reload() {
    const r = await q.refetch();
    if (r.isSuccess) setVersion((v) => v + 1);
  }

  return (
    <Modal opened onClose={() => !busy && onClose()} closeButtonProps={{ disabled: busy }} title="DHCP settings" size="lg" fullScreen={phone}>
      {q.isPending && <Loader />}
      {q.isError && <Alert color="red">{describeError(q.error)}</Alert>}
      {q.data && <SubnetSettingsForm key={version} settings={q.data} onDone={onClose} onCancel={onClose} onReload={() => void reload()} busy={busy} onBusy={setBusy} ask={ask} />}
    </Modal>
  );
}
