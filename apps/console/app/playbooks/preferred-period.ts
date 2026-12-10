export type PeriodChoice = {
  id: string;
  start?: string;
  item_count?: number;
};

// Pick the BAS quarter the working paper should open on.
// A future-dated fraud bill (one document in 2099) must not hide the quarter
// that holds the rest of the file. Ties keep the later quarter.
export function preferredPeriodId(periods: PeriodChoice[] | undefined): string {
  if (!periods || periods.length === 0) return "";
  let best = periods[0];
  for (const period of periods) {
    const count = period.item_count ?? 0;
    const bestCount = best.item_count ?? 0;
    const later = (period.start ?? "") > (best.start ?? "");
    if (count > bestCount || (count === bestCount && later)) {
      best = period;
    }
  }
  return best.id;
}
