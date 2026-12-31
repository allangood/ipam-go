import { useState, type FormEvent } from "react";
import { Alert, Button, Divider, Group, Loader, Select, Stack, Switch, Text, TextInput } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, ApiError, describeError } from "../api/client";
import { useKeaSubnets, useSubnetSettings } from "../api/hooks";
import type { Subnet, SubnetSettings } from "../api/types";
import { withConfirm } from "../lib/confirm";
import { notifyOk } from "../lib/notify";
import { checkForm, isChanged, toForm, toInput, type SettingsForm } from "../lib/subnetSettings";
import { DhcpFields } from "./DhcpFields";
import { FormActions, useFormBusy } from "./FormModal";
import { LoadError } from "./PageParts";

/** Adds a subnet, or edits one together with its DHCP settings in Kea. */
export function SubnetForm({ subnet, onDone, onCancel }: { subnet?: Subnet; onDone: () => void; onCancel: () => void }) {
  const qc = useQueryClient();
  const kea = useKeaSubnets();
  const linked = subnet?.keaSubnetId ?? null;
  const loaded = useSubnetSettings(linked);
  const [cidr, setCidr] = useState(subnet?.cidr ?? "");
  const [name, setName] = useState(subnet?.name ?? "");
  const [keaId, setKeaId] = useState(linked === null ? null : String(linked));
  const [scan, setScan] = useState(subnet?.scanEnabled ?? true);
  const [dhcp, setDhcp] = useState<{ settings: SubnetSettings; form: SettingsForm } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [conflict, setConflict] = useState(false);
  const [busy, setBusy] = useFormBusy();

  const startDhcp = (settings: SubnetSettings) => setDhcp({ settings, form: toForm(settings) });
  // Keep what the form was opened with: a background refetch must not bring in a newer fingerprint.
  if (loaded.data && !dhcp) startDhcp(loaded.data);

  const options = (kea.data ?? []).map((k) => ({ value: String(k.id), label: `${k.cidr} (id ${k.id})` }));
  // Keep the current link selectable when Kea can't be reached or no longer has it.
  if (keaId !== null && !options.some((o) => o.value === keaId)) options.push({ value: keaId, label: `Kea subnet ${keaId}` });

  const newKeaId = keaId ? Number(keaId) : null;
  const relinked = newKeaId !== linked;
  const dhcpChanged = dhcp !== null && isChanged(dhcp.form, dhcp.settings);

  async function reload() {
    const r = await loaded.refetch();
    if (!r.isSuccess) return setError(describeError(r.error));
    startDhcp(r.data);
    setError(null);
    setConflict(false);
  }

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const sendDhcp = dhcpChanged && !relinked;
    const problem = sendDhcp ? checkForm(dhcp.form) : null;
    setError(problem);
    setConflict(false);
    if (problem) return;
    setBusy(true);
    let dhcpSaved = false;
    try {
      // First, because Kea can refuse the change or need a confirmation.
      if (sendDhcp) {
        const saved = await withConfirm((confirm) =>
          api<SubnetSettings>("PUT", `/kea/subnets/${dhcp.settings.id}/settings`, toInput(dhcp.form, dhcp.settings, confirm)));
        if (!saved) return; // the user declined the warnings
        dhcpSaved = true;
        startDhcp(saved);
      }
      const values = { name: name.trim(), keaSubnetId: newKeaId, scanEnabled: scan };
      const changed = !subnet || values.name !== subnet.name || relinked || scan !== subnet.scanEnabled;
      if (changed) {
        if (subnet) await api("PUT", `/subnets/${subnet.id}`, values);
        else await api("POST", "/subnets", { cidr: cidr.trim(), ...values });
      }
      if (changed || dhcpSaved) notifyOk(subnet ? "Subnet updated" : `Subnet ${cidr.trim()} added`);
      onDone();
    } catch (err) {
      setError(dhcpSaved ? `The DHCP settings were saved, but the rest was not: ${describeError(err)}` : describeError(err));
      setConflict(!dhcpSaved && sendDhcp && err instanceof ApiError && err.status === 409);
    } finally {
      setBusy(false);
      void qc.invalidateQueries();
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
        {subnet && (
          <>
            <Divider label="DHCP" labelPosition="left" />
            {newKeaId === null ? (
              <Text size="sm" c="dimmed">Link a Kea subnet to edit its pools, options and lease time here.{dhcpChanged && " Your DHCP changes will not be saved."}</Text>
            ) : relinked ? (
              <Text size="sm" c="dimmed">Save first to see the DHCP settings of the new subnet.{dhcpChanged && " Your DHCP changes will not be saved."}</Text>
            ) : dhcp ? (
              <DhcpFields settings={dhcp.settings} form={dhcp.form} onChange={(form) => setDhcp({ ...dhcp, form })} />
            ) : loaded.isError ? (
              <LoadError error={loaded.error} onRetry={() => void loaded.refetch()} />
            ) : (
              <Loader size="sm" aria-label="Loading DHCP settings" />
            )}
          </>
        )}
        {error && (
          <Alert color="red" role="alert">
            <Text size="sm" className="wrap">{error}</Text>
            {conflict && <Group mt="xs"><Button size="xs" variant="light" onClick={() => void reload()}>Reload DHCP settings</Button></Group>}
          </Alert>
        )}
        <FormActions submit={subnet ? "Save" : "Add"} onCancel={onCancel} busy={busy} />
      </Stack>
    </form>
  );
}
