// Mirrors SuggestDNSName in internal/inventory/normalize.go.
export function suggestDnsName(hostname: string, domain: string): string {
  let h = hostname.trim().toLowerCase();
  const dot = h.indexOf(".");
  if (dot >= 0) h = h.slice(0, dot);
  let label = "";
  for (const ch of h) label += /[a-z0-9-]/.test(ch) ? ch : "-";
  label = label.replace(/^-+|-+$/g, "");
  if (label.length > 63) label = label.slice(0, 63).replace(/-+$/, "");
  if (!label) return "";
  return domain ? `${label}.${domain}` : label;
}

const ipv4 = /^((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)$/;
const ipv6 = /^[0-9a-f:.]+$/i;

/** Why a rewrite can't become an AdGuard client, or null if it can. Mirrors the checks in SyncDNSClient. */
export function clientSyncBlocker(rw: { domain: string; answer: string }): string | null {
  if (rw.domain.startsWith("*")) return "Wildcard names can't become AdGuard clients.";
  const a = rw.answer;
  if (!ipv4.test(a) && !(a.includes(":") && ipv6.test(a))) return "Only names that point to an IP address can become AdGuard clients.";
  return null;
}
