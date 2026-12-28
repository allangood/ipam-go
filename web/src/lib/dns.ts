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
