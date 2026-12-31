import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { changelogPath, type ChangeFilter } from "../lib/pages";
import { api } from "./client";
import type { AppStatus, ChangePage, DNSList, IPMap, KeaSubnet, Lease, Me, ReservationList, Subnet, SubnetSettings } from "./types";

export const PAGE_SIZE = 50;

export const qk = {
  me: ["me"] as const,
  status: ["status"] as const,
  subnets: ["subnets"] as const,
  keaSubnets: ["kea-subnets"] as const,
  subnetSettings: (id: number) => ["subnet-settings", id] as const,
  ipmap: (id: number) => ["ipmap", id] as const,
  leases: ["leases"] as const,
  reservations: ["reservations"] as const,
  dns: ["dns"] as const,
  changes: (page: number, f: ChangeFilter) => ["changes", page, f] as const,
};

export const useMe = () => useQuery({ queryKey: qk.me, queryFn: () => api<Me>("GET", "/me"), retry: false });
export const useStatus = () =>
  useQuery({ queryKey: qk.status, queryFn: () => api<AppStatus>("GET", "/status"), refetchInterval: 30_000 });
export const useSubnets = () => useQuery({ queryKey: qk.subnets, queryFn: () => api<Subnet[]>("GET", "/subnets") });
export const useKeaSubnets = () =>
  useQuery({ queryKey: qk.keaSubnets, queryFn: () => api<KeaSubnet[]>("GET", "/kea/subnets") });
// Loaded once per opened form: a background refetch must not replace what the user is editing.
export const useSubnetSettings = (id: number | null) =>
  useQuery({
    queryKey: qk.subnetSettings(id ?? 0),
    enabled: id !== null,
    queryFn: () => api<SubnetSettings>("GET", `/kea/subnets/${id}/settings`),
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
export const useIPMap = (id: number | null) =>
  useQuery({ queryKey: qk.ipmap(id ?? 0), queryFn: () => api<IPMap>("GET", `/subnets/${id}/ipmap`), enabled: id !== null });
export const useLeases = () => useQuery({ queryKey: qk.leases, queryFn: () => api<Lease[]>("GET", "/leases") });
export const useReservations = () =>
  useQuery({ queryKey: qk.reservations, queryFn: () => api<ReservationList>("GET", "/reservations") });
export const useDNS = () => useQuery({ queryKey: qk.dns, queryFn: () => api<DNSList>("GET", "/dns") });
export const useChanges = (page: number, f: ChangeFilter) =>
  useQuery({
    queryKey: qk.changes(page, f),
    queryFn: () => api<ChangePage>("GET", changelogPath(page, PAGE_SIZE, f)),
    placeholderData: keepPreviousData,
  });
