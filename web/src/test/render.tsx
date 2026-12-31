import type { ReactElement } from "react";
import { render } from "@testing-library/react";
import { MantineProvider } from "@mantine/core";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ConfirmHost } from "../components/ConfirmHost";
import { MEDIUM_QUERY, PHONE_QUERY, type Screen } from "../lib/screen";
import { cssVariables, theme } from "../theme";

export function renderWithProviders(ui: ReactElement) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <MantineProvider env="test" theme={theme} cssVariablesResolver={cssVariables}>
      <QueryClientProvider client={qc}>{ui}</QueryClientProvider>
      <ConfirmHost />
    </MantineProvider>,
  );
}

/** Sets the layout for the current test. setup.ts puts it back to wide after each test. */
export function setScreen(size: Screen) {
  const active = size === "phone" ? PHONE_QUERY : size === "medium" ? MEDIUM_QUERY : "";
  window.matchMedia = ((query: string) => ({
    matches: query === active, media: query, onchange: null,
    addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as typeof window.matchMedia;
}
