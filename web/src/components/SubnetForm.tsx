import { useState, type FormEvent } from "react";
import { Alert, Select, Stack, Switch, TextInput } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import { useKeaSubnets } from "../api/hooks";
import type { Subnet } from "../api/types";
import { notifyOk } from "../lib/notify";
import { FormActions, useFormBusy } from "./FormModal";

export function SubnetForm({ subnet, onDone, onCancel }: { subnet?: Subnet; onDone: () => void; onCancel: () => void }) {
  const qc = useQueryClient();
  const kea = useKeaSubnets();
  const [cidr, setCidr] = useState(subnet?.cidr ?? "");
  const [name, setName] = useState(subnet?.name ?? "");
  const [keaId, setKeaId] = useState(subnet?.keaSubnetId != null ? String(subnet.keaSubnetId) : null);
  const [scan, setScan] = useState(subnet?.scanEnabled ?? true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useFormBusy();

  const options = (kea.data ?? []).map((k) => ({ value: String(k.id), label: `${k.cidr} (id ${k.id})` }));
  // Keep the current link selectable when Kea can't be reached or no longer has it.
  if (keaId !== null && !options.some((o) => o.value === keaId)) options.push({ value: keaId, label: `Kea subnet ${keaId}` });

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    const values = { name: name.trim(), keaSubnetId: keaId ? Number(keaId) : null, scanEnabled: scan };
    try {
      if (subnet) await api("PUT", `/subnets/${subnet.id}`, values);
      else await api("POST", "/subnets", { cidr: cidr.trim(), ...values });
      await qc.invalidateQueries();
      notifyOk(subnet ? "Subnet updated" : `Subnet ${cidr.trim()} added`);
      onDone();
    } catch (err) {
      setError(describeError(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit}>
      <Stack>
        <TextInput label="CIDR" placeholder="192.168.1.0/24" value={cidr} onChange={(e) => setCidr(e.currentTarget.value)} disabled={!!subnet} required data-autofocus={subnet ? undefined : true} />
        <TextInput label="Name" value={name} onChange={(e) => setName(e.currentTarget.value)} />
        <Select
          label="Kea subnet"
          description={kea.isError ? "Kea can't be reached, so this can't be changed now." : "Needed to show and make reservations"}
          data={options} value={keaId} onChange={setKeaId} disabled={kea.isError} clearable
        />
        <Switch label="Scan this subnet (up to /22)" checked={scan} onChange={(e) => setScan(e.currentTarget.checked)} />
        {error && <Alert color="red">{error}</Alert>}
        <FormActions submit={subnet ? "Save" : "Add"} onCancel={onCancel} busy={busy} />
      </Stack>
    </form>
  );
}
