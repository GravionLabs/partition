const day = 86_400_000;

/**
 * The period a setting is compared over (docs/web-app-dashboard.md): 90 days that end now, or 45
 * days after the last known change of the setting when that is earlier. The address of the page
 * names it `start` and `end`: `since` and `until` are dropped from pages other than `/items`.
 */
export function settingPeriod(now: number, changedAt?: string): { start: string; end: string } {
  const after = changedAt ? Date.parse(changedAt) + 45 * day : now;
  const until = Math.floor(Math.min(now, after) / 1000) * 1000;
  return {
    start: new Date(until - 90 * day).toISOString(),
    end: new Date(until).toISOString(),
  };
}
