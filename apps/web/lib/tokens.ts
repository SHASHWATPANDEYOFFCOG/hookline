// JavaScript view of styles/tokens.css for code that cannot use Tailwind classes (charts).
// Values are CSS variable references so both themes switch from one place.
export const tokens = {
  font: { sans: "var(--font-sans)", mono: "var(--font-mono)" },
  size: { xs: 12, sm: 13, base: 14, md: 16, lg: 20, xl: 24 },
  space: [0, 4, 8, 12, 16, 24, 32, 48],
  radius: { sm: 4, md: 6, lg: 10 },
  motion: { fast: 120, base: 180, slow: 240, easing: "cubic-bezier(0.2, 0, 0, 1)" },
  color: {
    line: "var(--color-line)",
    fgMuted: "var(--color-fg-muted)",
    fgSubtle: "var(--color-fg-subtle)",
    accent: "var(--color-accent)",
    surface: "var(--color-surface)",
  },
  status: {
    success: "var(--color-success)",
    retrying: "var(--color-retrying)",
    failing: "var(--color-failing)",
    disabled: "var(--color-disabled)",
    paused: "var(--color-paused)",
  },
} as const;
