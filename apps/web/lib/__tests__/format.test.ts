import { describe, expect, it } from "vitest";
import { delta, formatDuration, formatNumber, formatPercent, formatRelative, shortId } from "../format";

describe("formatDuration", () => {
  it.each([
    [0, "0 ms"],
    [840, "840 ms"],
    [1200, "1.2 s"],
    [12_400, "12 s"],
    [185_000, "3m 05s"],
    [7_800_000, "2h 10m"],
    [3 * 86_400_000 + 3_600_000, "3d 1h"],
  ])("%d ms -> %s", (ms, want) => expect(formatDuration(ms)).toBe(want));
  it("handles missing and negative values", () => {
    expect(formatDuration(null)).toBe("—");
    expect(formatDuration(undefined)).toBe("—");
    expect(formatDuration(-5)).toBe("0 ms");
  });
});

describe("formatPercent", () => {
  it("renders ratios", () => {
    expect(formatPercent(1)).toBe("100%");
    expect(formatPercent(0)).toBe("0%");
    expect(formatPercent(0.9512)).toBe("95.1%");
  });
  it("never rounds a failure up to 100%", () => expect(formatPercent(0.99995)).toBe("99.9%"));
  it("distinguishes no data from zero", () => expect(formatPercent(null)).toBe("—"));
});

describe("formatNumber", () => {
  it("groups and compacts", () => {
    expect(formatNumber(4999)).toBe("4,999");
    expect(formatNumber(1_250_000)).toBe("1.3M");
    expect(formatNumber(undefined)).toBe("—");
  });
});

describe("formatRelative", () => {
  const now = Date.parse("2026-12-12T12:00:00Z");
  it("uses natural units", () => {
    expect(formatRelative("2026-12-12T11:59:50Z", now)).toBe("just now");
    expect(formatRelative("2026-12-12T11:55:00Z", now)).toBe("5 minutes ago");
    expect(formatRelative("2026-12-12T09:00:00Z", now)).toBe("3 hours ago");
    expect(formatRelative("2026-12-10T12:00:00Z", now)).toBe("2 days ago");
    expect(formatRelative("2026-12-12T12:10:00Z", now)).toBe("in 10 minutes");
    expect(formatRelative(null, now)).toBe("—");
  });
});

describe("delta and ids", () => {
  it("returns null without a baseline", () => {
    expect(delta(10, 0)).toBeNull();
    expect(delta(null, 5)).toBeNull();
    expect(delta(12, 10)).toBeCloseTo(0.2);
  });
  it("shortens long ids", () => expect(shortId("01a26a8e-4807-7d0a-94e2-0338cafaee0e")).toBe("01a26a8e…ee0e"));
});
