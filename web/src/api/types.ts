export type Status = "reserved" | "dhcp" | "fixed" | "offline" | "free";

export interface Me { user: string; dnsDomain: string }
export interface ComponentStatus { ok: boolean; detail: string }
export interface AppStatus { kea: ComponentStatus; adguard: ComponentStatus; scanner: ComponentStatus }

export interface Subnet { id: number; cidr: string; name: string; keaSubnetId: number | null; scanEnabled: boolean; createdAt: string }
export interface KeaPool { start: string; end: string }
export interface KeaSubnet { id: number; cidr: string; pools: KeaPool[] }
export interface PoolSetting { key: string; start: string; end: string }
export interface OptionSetting { custom: boolean; value: string[]; inherited: string[]; locked: boolean }
export interface SubnetSettings {
  id: number; cidr: string; fingerprint: string; editable: boolean; hookPath: string; pools: PoolSetting[];
  gateway: OptionSetting; dnsServers: OptionSetting; domainName: OptionSetting;
  leaseTime: { value: number; min: number; max: number; default: number };
}
export interface ScanRun { id: number; subnetId: number; startedAt: string; finishedAt: string | null; aliveCount: number; trigger: string; error: string }

export interface IPEntry {
  ip: string; status: Status; alive: boolean; rttMs: number | null; mac: string; hostname: string;
  dnsNames: string[] | null; firstSeen: string | null; lastSeen: string | null; leaseExpires: string | null;
  label: string; note: string;
}
export interface IPMap { subnet: Subnet; entries: IPEntry[]; lastScan: ScanRun | null; keaError?: string; dnsError?: string; truncated: boolean }

export interface Lease { ipAddress: string; hwAddress: string; hostname: string; subnetId: number; expires: string; reserved: boolean; suggestedDnsName: string }
export interface Reservation {
  subnetId: number; hwAddress: string; ipAddress: string; hostname: string; identifierType: string; identifier: string;
  readOnly: boolean; dnsName: string; dnsLinkBroken: boolean;
}
export interface ReservationList { reservations: Reservation[]; dnsError?: string }
export interface MutationResult { reservation?: Reservation; dnsError?: string }

export interface Rewrite { domain: string; answer: string; enabled?: boolean }
export interface DNSLink { id: number; keaSubnetId: number; hwAddress: string; ip: string; dnsName: string; createdAt: string }
export interface RewriteView extends Rewrite { link?: DNSLink }
export interface ClientSyncResult { action: "created" | "updated" | "unchanged"; name: string }
export interface DNSList { rewrites: RewriteView[]; brokenLinks: DNSLink[] }

export interface Change { id: number; time: string; action: string; target: string; details: unknown; result: "ok" | "error"; message: string }
export interface ChangePage { changes: Change[]; total: number }
