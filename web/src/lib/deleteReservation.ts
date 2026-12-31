import { useQueryClient } from "@tanstack/react-query";
import { api } from "../api/client";
import type { MutationResult, Reservation } from "../api/types";
import { confirmAction } from "./confirm";
import { notifyError, notifyOk, notifyWarn } from "./notify";

type Target = Pick<Reservation, "subnetId" | "hwAddress" | "ipAddress" | "dnsName" | "dnsLinkBroken">;

/** Asks, then deletes a reservation and optionally its linked DNS name. */
export function useDeleteReservation() {
  const qc = useQueryClient();
  return async (r: Target) => {
    const hasDns = !!r.dnsName && !r.dnsLinkBroken;
    const answer = await confirmAction({
      title: `Delete the reservation ${r.ipAddress}?`,
      message: `${r.hwAddress} keeps this address until its lease runs out.`,
      checkbox: hasDns ? `Also delete the DNS name ${r.dnsName}` : undefined,
      action: "Delete reservation", danger: true,
    });
    if (!answer) return;
    try {
      const res = await api<MutationResult>("DELETE", `/reservations/${r.subnetId}/${encodeURIComponent(r.hwAddress)}`, {
        expectedIpAddress: r.ipAddress,
        deleteDns: hasDns && answer.checked,
      });
      await qc.invalidateQueries();
      if (res.dnsError) notifyWarn("Reservation deleted, but the DNS name was not", res.dnsError);
      else notifyOk("Reservation deleted");
    } catch (e) {
      notifyError(e, "Delete failed");
    }
  };
}
