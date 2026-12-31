import type { OptionSetting, PoolSetting, SubnetSettings } from "../api/types";

export type TimeUnit = "seconds" | "minutes" | "hours" | "days";
export const UNIT_SECONDS: Record<TimeUnit, number> = { seconds: 1, minutes: 60, hours: 3600, days: 86400 };

export interface PoolRow extends PoolSetting { id: number }
export interface OptionState { custom: boolean; text: string }
export interface SettingsForm {
  pools: PoolRow[];
  gateway: OptionState;
  dnsServers: OptionState;
  domainName: OptionState;
  leaseAmount: string;
  leaseUnit: TimeUnit;
  useDefaultLease: boolean;
}
export interface OptionInput { custom: boolean; value: string[] }
export interface SubnetSettingsInput {
  expectedFingerprint: string;
  pools: PoolSetting[];
  gateway: OptionInput;
  dnsServers: OptionInput;
  domainName: OptionInput;
  leaseTime: number;
  useDefaultLeaseTime: boolean;
  confirm: boolean;
}

export function splitSeconds(total: number): { amount: number; unit: TimeUnit } {
  for (const unit of ["days", "hours", "minutes"] as const) {
    if (total > 0 && total % UNIT_SECONDS[unit] === 0) return { amount: total / UNIT_SECONDS[unit], unit };
  }
  return { amount: total, unit: "seconds" };
}

export function formatSeconds(total: number): string {
  const { amount, unit } = splitSeconds(total);
  return `${amount} ${amount === 1 ? unit.slice(0, -1) : unit}`;
}

const optionState = (o: OptionSetting): OptionState => ({ custom: o.custom, text: o.value.join(", ") });

export function toForm(s: SubnetSettings): SettingsForm {
  const lease = splitSeconds(s.leaseTime.value);
  return {
    pools: s.pools.map((p, id) => ({ id, ...p })),
    gateway: optionState(s.gateway),
    dnsServers: optionState(s.dnsServers),
    domainName: optionState(s.domainName),
    leaseAmount: String(lease.amount),
    leaseUnit: lease.unit,
    useDefaultLease: false,
  };
}

const splitList = (text: string) => text.split(",").map((v) => v.trim()).filter(Boolean);

function optionInput(state: OptionState, loaded: OptionSetting, split: (t: string) => string[]): OptionInput {
  if (loaded.locked) return { custom: loaded.custom, value: loaded.value };
  return { custom: state.custom, value: state.custom ? split(state.text) : [] };
}

export function toInput(f: SettingsForm, s: SubnetSettings, confirm: boolean): SubnetSettingsInput {
  return {
    expectedFingerprint: s.fingerprint,
    pools: f.pools.map(({ key, start, end }) => ({ key, start: start.trim(), end: end.trim() })),
    gateway: optionInput(f.gateway, s.gateway, splitList),
    dnsServers: optionInput(f.dnsServers, s.dnsServers, splitList),
    domainName: optionInput(f.domainName, s.domainName, (t) => [t.trim()]),
    leaseTime: f.useDefaultLease ? s.leaseTime.value : Number(f.leaseAmount) * UNIT_SECONDS[f.leaseUnit],
    useDefaultLeaseTime: f.useDefaultLease,
    confirm,
  };
}

/** Whether saving the form would change anything in Kea. */
export const isChanged = (f: SettingsForm, s: SubnetSettings) =>
  JSON.stringify(toInput(f, s, false)) !== JSON.stringify(toInput(toForm(s), s, false));

// Catches incomplete input. The server checks everything else.
export function checkForm(f: SettingsForm): string | null {
  if (f.pools.some((p) => !p.start.trim() || !p.end.trim())) return "Every pool needs a start and an end address.";
  const options: [string, OptionState][] = [["gateway", f.gateway], ["DNS servers", f.dnsServers], ["domain name", f.domainName]];
  for (const [label, o] of options) {
    if (o.custom && !o.text.trim()) return `Enter a value for the ${label}, or use the inherited one.`;
  }
  if (!f.useDefaultLease && !/^[1-9]\d*$/.test(f.leaseAmount.trim())) return "The lease time must be a whole number.";
  return null;
}
