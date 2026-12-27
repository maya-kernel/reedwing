const dayMs = 24 * 60 * 60 * 1000;

// Says how long ago a day such as 2026-12-15 was.
export function daysAgo(day) {
  if (!day) return "Never";
  const today = new Date().toISOString().slice(0, 10);
  const days = Math.round((Date.parse(today) - Date.parse(day)) / dayMs);
  if (days <= 0) return "Today";
  if (days === 1) return "Yesterday";
  return `${days} days ago`;
}

export function dateText(day) {
  const parts = { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" };
  return new Date(day).toLocaleDateString("en-GB", parts);
}
