import { useState, type FormEvent } from "react";
import { Alert, Stack, TextInput } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import type { RewriteView } from "../api/types";
import { confirmAction, withConfirm, type Ask } from "../lib/confirm";
import { notifyOk } from "../lib/notify";
import { FormActions, useFormBusy } from "./FormModal";

interface Props {
  old?: RewriteView;
  /** DNS_DOMAIN: a name typed without a dot gets ".<domain>" added. */
  domain?: string;
  defaultName?: string;
  defaultAnswer?: string;
  onDone: () => void;
  onCancel: () => void;
  ask?: Ask;
  confirmLinked?: (message: string) => boolean | Promise<boolean>;
}

const askLinked = async (message: string) =>
  (await confirmAction({ title: "This name belongs to a reservation", message, action: "Change DNS name" })) !== null;

export function RewriteForm({ old, domain = "", defaultName, defaultAnswer, onDone, onCancel, ask, confirmLinked = askLinked }: Props) {
  const qc = useQueryClient();
  const [name, setName] = useState(old?.domain ?? defaultName ?? "");
  const [answer, setAnswer] = useState(old?.answer ?? defaultAnswer ?? "");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useFormBusy();

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (old?.link && !(await confirmLinked(
      `${old.domain} belongs to the reservation for ${old.link.hwAddress} (Kea subnet ${old.link.keaSubnetId}). Change it anyway?`,
    ))) {
      return;
    }
    setError(null);
    setBusy(true);
    const fqdn = fullName(name, domain);
    try {
      const result = await withConfirm(
        (confirm) =>
          old
            ? api("PUT", "/dns", { old: { domain: old.domain, answer: old.answer }, new: { domain: fqdn, answer: answer.trim(), confirm } })
            : api("POST", "/dns", { domain: fqdn, answer: answer.trim(), confirm }),
        ask,
      );
      if (result === undefined) return;
      await qc.invalidateQueries();
      notifyOk(old ? "DNS name updated" : "DNS name added");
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
        <TextInput
          label="Name"
          description={domain ? `A short name gets .${domain} added (nas → nas.${domain}); type a full name for another domain` : undefined}
          placeholder={domain ? "nas" : "nas.lan or *.dev.lan"}
          value={name}
          onChange={(e) => setName(e.currentTarget.value)}
          required
        />
        <TextInput label="Answer" description="An IP address, or a host name for CNAME-style rewrites" value={answer} onChange={(e) => setAnswer(e.currentTarget.value)} required />
        {error && <Alert color="red">{error}</Alert>}
        <FormActions submit={old ? "Save" : "Add"} onCancel={onCancel} busy={busy} />
      </Stack>
    </form>
  );
}

// "nas" → "nas.<domain>"; anything with a dot (or no domain configured) is kept as typed.
export function fullName(name: string, domain: string): string {
  const n = name.trim().replace(/\.+$/, "");
  return domain && n && !n.includes(".") ? `${n}.${domain}` : n;
}
