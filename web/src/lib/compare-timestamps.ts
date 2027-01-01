export function compareTimestamps(left: string, right: string) {
  const millis = Date.parse(left) - Date.parse(right);
  if (millis !== 0) return millis;
  // Go can emit multiple events within a millisecond. Date.parse discards those digits.
  const fraction = (value: string) => Number((/\.(\d+)/.exec(value)?.[1] ?? "").padEnd(9, "0"));
  return fraction(left) - fraction(right);
}
