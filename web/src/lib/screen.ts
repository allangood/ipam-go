import { useMediaQuery } from "@mantine/hooks";

export type Screen = "phone" | "medium" | "wide";

// Mantine's sm (48em) and lg (75em) breakpoints.
export const PHONE_QUERY = "(max-width: 47.99em)";
export const MEDIUM_QUERY = "(min-width: 48em) and (max-width: 74.99em)";

export function useScreen(): Screen {
  // Read the size on the first render, so a phone never flashes the desktop layout.
  const phone = useMediaQuery(PHONE_QUERY, undefined, { getInitialValueInEffect: false });
  const medium = useMediaQuery(MEDIUM_QUERY, undefined, { getInitialValueInEffect: false });
  return phone ? "phone" : medium ? "medium" : "wide";
}
