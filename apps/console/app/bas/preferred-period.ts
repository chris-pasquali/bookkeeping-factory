export type PeriodChoice = {
  id: string;
  kind?: string;
  start?: string;
  item_count?: number;
};

// Open on the busiest quarterly BAS period. Monthly rows are ignored for the default.
export function preferredBASPeriodId(periods: PeriodChoice[] | undefined): string {
  if (!periods || periods.length === 0) return "";
  const quarters = periods.filter((period) => (period.kind ?? "quarter") === "quarter" || period.id.includes("-Q"));
  const pool = quarters.length > 0 ? quarters : periods;
  let best = pool[0];
  for (const period of pool) {
    const count = period.item_count ?? 0;
    const bestCount = best.item_count ?? 0;
    const later = (period.start ?? "") > (best.start ?? "");
    if (count > bestCount || (count === bestCount && later)) {
      best = period;
    }
  }
  return best.id;
}
