import { createTheme, type CSSVariablesResolver } from "@mantine/core";

// The logo's blue, violet and orange are Mantine's blue.4, violet.4 and orange.4.
// Shade 8 gives white button text a contrast of 5:1.
export const theme = createTheme({
  primaryColor: "blue",
  primaryShade: 8,
  defaultRadius: "md",
  cursorType: "pointer",
  respectReducedMotion: true,
  fontFamily: "ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif",
  fontFamilyMonospace: "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
  headings: { fontWeight: "650" },
  colors: {
    // Navy, from the logo background.
    dark: ["#d7dcea", "#b8c0d6", "#9aa4c0", "#7f8aa8", "#38425f", "#2b3450", "#1f2740", "#141a2c", "#0f1424", "#0a0e1a"],
  },
  components: {
    Badge: { defaultProps: { tt: "none", fw: 600, variant: "light" } },
    Modal: { defaultProps: { centered: true } },
    Tooltip: { defaultProps: { withArrow: true, openDelay: 200 } },
  },
});

export const cssVariables: CSSVariablesResolver = () => ({
  variables: {},
  light: {
    "--app-bg": "#f4f6fb",
    "--app-surface": "#ffffff",
    "--app-border": "#dfe4ee",
    "--mantine-color-teal-light-color": "#066649", // teal.9 is just short of 4.5:1 on its light background
    "--mantine-color-orange-light-color": "#8a3a00", // orange.9 is too light for the titles of warnings
    "--mantine-color-dimmed": "#5c677d",
    "--mantine-color-placeholder": "#5c677d",
  },
  dark: {
    "--app-bg": "#141a2c",
    "--app-surface": "#1f2740",
    "--app-border": "#2b3450",
    "--mantine-color-dimmed": "#9aa4c0",
    "--mantine-color-placeholder": "#9aa4c0",
  },
});
