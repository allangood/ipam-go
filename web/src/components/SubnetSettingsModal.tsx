import { useState } from "react";
import { Alert, Loader } from "@mantine/core";
import { describeError } from "../api/client";
import { useSubnetSettings } from "../api/hooks";
import type { Ask } from "../lib/confirm";
import { FormModal } from "./FormModal";
import { SubnetSettingsForm } from "./SubnetSettingsForm";

interface Props {
  keaSubnetId: number;
  onClose: () => void;
  ask?: Ask;
}

export function SubnetSettingsModal({ keaSubnetId, onClose, ask }: Props) {
  const q = useSubnetSettings(keaSubnetId);
  const [version, setVersion] = useState(0); // a new key gives the form fresh state after a reload

  async function reload() {
    const r = await q.refetch();
    if (r.isSuccess) setVersion((v) => v + 1);
  }

  return (
    <FormModal title="DHCP settings" size="lg" onClose={onClose}>
      {q.isPending && <Loader />}
      {q.isError && <Alert color="red">{describeError(q.error)}</Alert>}
      {q.data && <SubnetSettingsForm key={version} settings={q.data} onDone={onClose} onCancel={onClose} onReload={() => void reload()} ask={ask} />}
    </FormModal>
  );
}
