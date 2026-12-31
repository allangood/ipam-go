import { Alert, Box, Button, Code, Group, Select, Stack, Switch, Text, TextInput, Title } from "@mantine/core";
import type { OptionSetting, SubnetSettings } from "../api/types";
import { formatSeconds, splitSeconds, type OptionState, type PoolRow, type SettingsForm, type TimeUnit } from "../lib/subnetSettings";
import { DeleteIcon } from "./icons";
import { RowAction } from "./RowAction";

interface OptionFieldProps {
  label: string;
  customLabel: string;
  hint?: string;
  loaded: OptionSetting;
  state: OptionState;
  disabled: boolean;
  onChange: (s: OptionState) => void;
}

function OptionField({ label, customLabel, hint, loaded, state, disabled, onChange }: OptionFieldProps) {
  const inherited = loaded.inherited.join(", ");
  const off = disabled || loaded.locked;
  return (
    <Stack gap={4}>
      <Switch
        label={customLabel}
        checked={state.custom}
        disabled={off}
        onChange={(e) => onChange({ custom: e.currentTarget.checked, text: state.text || inherited })}
      />
      {state.custom ? (
        <TextInput
          label={label}
          description={loaded.locked ? "Set in a way this app cannot edit. Change it in kea-dhcp4.conf." : hint}
          value={state.text}
          disabled={off}
          onChange={(e) => onChange({ custom: true, text: e.currentTarget.value })}
        />
      ) : (
        <Text size="sm" c="dimmed">{label}: {inherited ? `${inherited} (inherited)` : "not set"}</Text>
      )}
    </Stack>
  );
}

/** The DHCP part of the subnet form: what Kea knows about the subnet. */
export function DhcpFields({ settings, form, onChange }: { settings: SubnetSettings; form: SettingsForm; onChange: (f: SettingsForm) => void }) {
  const readOnly = !settings.editable;
  const { min, max, default: serverDefault } = settings.leaseTime;
  const change = (part: Partial<SettingsForm>) => onChange({ ...form, ...part });
  const changePool = (id: number, part: Partial<PoolRow>) => change({ pools: form.pools.map((p) => (p.id === id ? { ...p, ...part } : p)) });
  const addPool = () => change({ pools: [...form.pools, { id: Math.max(-1, ...form.pools.map((p) => p.id)) + 1, key: "", start: "", end: "" }] });
  function applyDefaultLease() {
    const d = splitSeconds(serverDefault);
    change({ leaseAmount: String(d.amount), leaseUnit: d.unit, useDefaultLease: true });
  }

  return (
    <>
      {readOnly && (
        <Alert color="orange" title="DHCP settings are read-only">
          Kea has not loaded the subnet commands. Add this line to hooks-libraries in kea-dhcp4.conf and restart Kea:
          <Code block style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{`{ "library": "${settings.hookPath}" }`}</Code>
        </Alert>
      )}
      <Title order={4} size="h5">Pools</Title>
      {form.pools.length === 0 && <Text size="sm" c="dimmed">No pools. Only devices with a reservation get an address.</Text>}
      {form.pools.map((p, i) => (
        <Group key={p.id} align="flex-end" wrap="nowrap">
          <TextInput flex={1} label={`Pool ${i + 1} start`} value={p.start} disabled={readOnly} onChange={(e) => changePool(p.id, { start: e.currentTarget.value })} />
          <TextInput flex={1} label={`Pool ${i + 1} end`} value={p.end} disabled={readOnly} onChange={(e) => changePool(p.id, { end: e.currentTarget.value })} />
          {!readOnly && (
            <Box pb={4}>
              <RowAction label={`Delete pool ${i + 1}`} icon={DeleteIcon} color="red" onClick={() => change({ pools: form.pools.filter((x) => x.id !== p.id) })} />
            </Box>
          )}
        </Group>
      ))}
      {!readOnly && <Group><Button size="xs" variant="default" onClick={addPool}>Add pool</Button></Group>}
      <Title order={4} size="h5">Options</Title>
      <OptionField label="Gateway" customLabel="Custom gateway" loaded={settings.gateway} state={form.gateway} disabled={readOnly} onChange={(gateway) => change({ gateway })} />
      <OptionField label="DNS servers" customLabel="Custom DNS servers" hint="Separate addresses with commas." loaded={settings.dnsServers} state={form.dnsServers} disabled={readOnly} onChange={(dnsServers) => change({ dnsServers })} />
      <OptionField label="Domain name" customLabel="Custom domain name" loaded={settings.domainName} state={form.domainName} disabled={readOnly} onChange={(domainName) => change({ domainName })} />
      <Title order={4} size="h5">Lease time</Title>
      <Group align="flex-end" wrap="nowrap">
        <TextInput
          flex={1}
          label="Lease time"
          inputMode="numeric"
          value={form.leaseAmount}
          disabled={readOnly}
          onChange={(e) => change({ leaseAmount: e.currentTarget.value, useDefaultLease: false })}
        />
        <Select
          flex={1}
          aria-label="Lease time unit"
          data={["seconds", "minutes", "hours", "days"]}
          value={form.leaseUnit}
          disabled={readOnly}
          allowDeselect={false}
          onChange={(v) => change({ leaseUnit: (v ?? "seconds") as TimeUnit, useDefaultLease: false })}
        />
      </Group>
      <Text size="sm" c="dimmed">
        Server default: {formatSeconds(serverDefault)}.
        {min !== max && ` This subnet allows ${formatSeconds(min)} to ${formatSeconds(max)}.`}
        {" "}Using the default copies it to this subnet. Later changes to the default will not follow.
      </Text>
      {!readOnly && <Group><Button size="xs" variant="default" onClick={applyDefaultLease}>Use server default</Button></Group>}
    </>
  );
}
