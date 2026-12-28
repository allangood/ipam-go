import { useEffect, useState, type FormEvent } from "react";
import { Alert, Button, Checkbox, Group, Select, Stack, Text, TextInput } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { api, describeError } from "../api/client";
import type { KeaSubnet, MutationResult, Reservation } from "../api/types";
import { withConfirm, type Ask } from "../lib/confirm";
import { suggestDnsName } from "../lib/dns";
import { hideNotification, notifyError, notifyOk, notifyWarn } from "../lib/notify";

export interface ReservationInitial {
  subnetId?: number;
  hwAddress?: string;
  ipAddress?: string;
  hostname?: string;
  dnsName?: string;
}

interface Props {
  keaSubnets: KeaSubnet[];
  domain: string;
  initial?: ReservationInitial;
  edit?: Reservation;
  onDone: (r: MutationResult) => void;
  onCancel: () => void;
  ask?: Ask;
}

export function ReservationForm({ keaSubnets, domain, initial, edit, onDone, onCancel, ask }: Props) {
  const qc = useQueryClient();
  const firstSubnet = edit?.subnetId ?? initial?.subnetId ?? keaSubnets[0]?.id;
  const [subnetId, setSubnetId] = useState<string | null>(firstSubnet !== undefined ? String(firstSubnet) : null);
  const [hw, setHw] = useState(edit?.hwAddress ?? initial?.hwAddress ?? "");
  const [ip, setIp] = useState(edit?.ipAddress ?? initial?.ipAddress ?? "");
  const [hostname, setHostname] = useState(edit ? edit.hostname : suggestDnsName(initial?.hostname ?? "", ""));
  const [dnsName, setDnsName] = useState(initial?.dnsName ?? suggestDnsName(initial?.hostname ?? "", domain));
  const [dnsTouched, setDnsTouched] = useState(false);
  const [updateDns, setUpdateDns] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (subnetId === null && keaSubnets.length > 0) setSubnetId(String(keaSubnets[0].id));
  }, [keaSubnets, subnetId]);

  function onHostnameChange(v: string) {
    setHostname(v);
    if (!edit && !dnsTouched) setDnsName(suggestDnsName(v, domain));
  }

  const ipChanged = edit !== undefined && ip.trim() !== edit.ipAddress;

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const result = await withConfirm<MutationResult>(
        (confirm) =>
          edit
            ? api("PUT", `/reservations/${edit.subnetId}/${encodeURIComponent(edit.hwAddress)}`, {
                expectedIpAddress: edit.ipAddress,
                expectedHostname: edit.hostname,
                ipAddress: ip.trim(),
                hostname: hostname.trim(),
                updateDns: ipChanged && !!edit.dnsName && updateDns, // the checkbox is only shown in that case
                confirm,
              })
            : api("POST", "/reservations", {
                subnetId: Number(subnetId),
                hwAddress: hw.trim(),
                ipAddress: ip.trim(),
                hostname: hostname.trim(),
                dnsName: dnsName.trim(),
                confirm,
              }),
        ask,
      );
      if (!result) return; // the user declined the warnings
      await qc.invalidateQueries();
      if (result.dnsError) {
        const retryName = !edit && dnsName.trim() && result.reservation ? dnsName.trim() : "";
        if (retryName) {
          // Retry with the name the user typed, not a fresh suggestion.
          const r = result.reservation!;
          const id = notifyWarn(
            "Reservation saved, but the DNS name failed",
            <Stack gap="xs">
              <Text size="sm">{result.dnsError}</Text>
              <Button
                size="compact-sm"
                variant="light"
                onClick={async () => {
                  try {
                    await api("POST", `/reservations/${r.subnetId}/${encodeURIComponent(r.hwAddress)}/dns`, { dnsName: retryName });
                    hideNotification(id);
                    await qc.invalidateQueries();
                    notifyOk(`DNS name ${retryName} added`);
                  } catch (e) {
                    notifyError(e, "DNS retry failed");
                  }
                }}
              >
                Retry DNS name {retryName}
              </Button>
            </Stack>,
          );
        } else notifyWarn("Reservation saved, but the DNS name failed", result.dnsError);
      }
      else notifyOk(edit ? "Reservation updated" : "Reservation created");
      onDone(result);
    } catch (err) {
      setError(describeError(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit}>
      <Stack>
        <Select
          label="Kea subnet"
          data={keaSubnets.map((s) => ({ value: String(s.id), label: `${s.cidr} (id ${s.id})` }))}
          value={subnetId}
          onChange={setSubnetId}
          disabled={!!edit}
          allowDeselect={false}
          required
        />
        <TextInput label="MAC address" placeholder="aa:bb:cc:dd:ee:ff" value={hw} onChange={(e) => setHw(e.currentTarget.value)} disabled={!!edit} required />
        <TextInput label="IP address" value={ip} onChange={(e) => setIp(e.currentTarget.value)} required />
        <TextInput label="Hostname" value={hostname} onChange={(e) => onHostnameChange(e.currentTarget.value)} />
        {!edit && (
          <TextInput
            label="DNS name"
            description="Created in AdGuard. Leave empty for no DNS name."
            value={dnsName}
            onChange={(e) => {
              setDnsTouched(true);
              setDnsName(e.currentTarget.value);
            }}
          />
        )}
        {edit?.dnsName && ipChanged && (
          <Checkbox
            label={`Also point ${edit.dnsName} to the new address`}
            checked={updateDns}
            onChange={(e) => setUpdateDns(e.currentTarget.checked)}
          />
        )}
        {error && <Alert color="red">{error}</Alert>}
        <Group justify="flex-end">
          <Button variant="default" onClick={onCancel}>Cancel</Button>
          <Button type="submit" loading={busy}>{edit ? "Save" : "Reserve"}</Button>
        </Group>
      </Stack>
    </form>
  );
}
