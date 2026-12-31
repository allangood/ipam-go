import { useState, type FormEvent } from "react";
import { Alert, Stack, Text, TextInput } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import { notifyOk } from "../lib/notify";
import { FormActions, useFormBusy } from "./FormModal";
import { fullName } from "./RewriteForm";

export interface DnsTarget { subnetId: number; hwAddress: string; ipAddress: string; name: string; recreate: boolean }

/** Adds or recreates the DNS name linked to a reservation. */
export function DnsNameForm({ target, domain, onDone, onCancel }: { target: DnsTarget; domain: string; onDone: () => void; onCancel: () => void }) {
  const qc = useQueryClient();
  const [name, setName] = useState(target.name);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useFormBusy();

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    const dnsName = fullName(name, domain);
    try {
      await api("POST", `/reservations/${target.subnetId}/${encodeURIComponent(target.hwAddress)}/dns`, { dnsName });
      await qc.invalidateQueries();
      notifyOk(`DNS name ${dnsName} ${target.recreate ? "recreated" : "added"}`);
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
        <Text size="sm">For the reservation <span className="mono">{target.ipAddress}</span> ({target.hwAddress})</Text>
        <TextInput label="Name" description={domain ? `A short name gets .${domain} added` : undefined} value={name} onChange={(e) => setName(e.currentTarget.value)} autoCapitalize="none" required data-autofocus />
        {error && <Alert color="red">{error}</Alert>}
        <FormActions submit={target.recreate ? "Recreate" : "Add"} onCancel={onCancel} busy={busy} />
      </Stack>
    </form>
  );
}
