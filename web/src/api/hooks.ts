import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { api } from "./client";
import type { AppStatus, ChangePage, DNSList, IPMap, KeaSubnet, Lease, Me, ReservationList, Subnet } from "./types";

export const PAGE_SIZE = 50;

export const qk = {
  me: ["me"] as const,
  status: ["status"] as const,
  subnets: ["subnets"] as const,
  keaSubnets: ["kea-subnets"] as const,
  ipmap: (id: number) => ["ipmap", id] as const,
  leases: ["leases"] as const,
  reservations: ["reservations"] as const,
  dns: ["dns"] as const,
  changes: (page: number) => ["changes", page] as const,
};

export const useMe = () => useQuery({ queryKey: qk.me, queryFn: () => api<Me>("GET", "/me"), retry: false });
export const useStatus = () =>
  useQuery({ queryKey: qk.status, queryFn: () => api<AppStatus>("GET", "/status"), refetchInterval: 30_000 });
export const useSubnets = () => useQuery({ queryKey: qk.subnets, queryFn: () => api<Subnet[]>("GET", "/subnets") });
export const useKeaSubnets = () =>
  useQuery({ queryKey: qk.keaSubnets, queryFn: () => api<KeaSubnet[]>("GET", "/kea/subnets") });
export const useIPMap = (id: number | null) =>
  useQuery({ queryKey: qk.ipmap(id ?? 0), queryFn: () => api<IPMap>("GET", `/subnets/${id}/ipmap`), enabled: id !== null });
export const useLeases = () => useQuery({ queryKey: qk.leases, queryFn: () => api<Lease[]>("GET", "/leases") });
export const useReservations = () =>
  useQuery({ queryKey: qk.reservations, queryFn: () => api<ReservationList>("GET", "/reservations") });
export const useDNS = () => useQuery({ queryKey: qk.dns, queryFn: () => api<DNSList>("GET", "/dns") });
export const useChanges = (page: number) =>
  useQuery({
    queryKey: qk.changes(page),
    queryFn: () => api<ChangePage>("GET", `/changelog?limit=${PAGE_SIZE}&offset=${(page - 1) * PAGE_SIZE}`),
    placeholderData: keepPreviousData,
  });
