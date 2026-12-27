// The part of the admin page about new versions of the programs Reedwing depends on.
import { dateText, daysAgo } from "./dates.js";

const partNames = {
  "yt-dlp": "yt-dlp",
  "yt-cipher": "yt-cipher",
  "youtube-plugin": "YouTube plugin",
  lavalink: "Lavalink",
  "hifi-api": "hifi-api (Tidal)",
};
const notes = {
  updated: "Updated",
  waiting: "A new version is out. It's installed once it's 2 days old.",
  broken: "The new version didn't work, so the old one is back.",
  failed: "Couldn't update. Try again later.",
  unused: "Sign in to Tidal to update it.",
};
const problems = ["broken", "failed"];

const element = (selector) => document.querySelector(selector);
const button = element("#update");
const weeklySwitch = element("#weekly-updates");

// change sends something and shows how things are afterwards.
export function listenToUpdates(change) {
  button.addEventListener("click", () => change("POST", "/admin/update"));
  weeklySwitch.addEventListener("change", () => {
    change("PUT", "/admin/settings", { hasWeeklyUpdates: weeklySwitch.checked });
  });
}

export function showUpdates({ updates, settings }) {
  // hifi-api only has a container when the host wants one.
  const parts = updates.parts.filter(({ name, version }) => version || name !== "hifi-api");

  element("#updates-checked").textContent = checkedText(updates.checkedAt);
  element("#updates-summary").textContent = summaryOf(updates, parts);
  button.textContent = updates.isRunning ? "Updating…" : "Update";
  button.dataset.busy = updates.isRunning;
  button.disabled = updates.isRunning;
  weeklySwitch.checked = settings.hasWeeklyUpdates;
  element("#parts").replaceChildren(...parts.map(rowFor));
}

export function versionOf(updates, wanted) {
  return updates.parts.find(({ name }) => name === wanted)?.version;
}

function checkedText(checkedAt) {
  return checkedAt ? `Updates · checked ${daysAgo(checkedAt.slice(0, 10)).toLowerCase()}` : "Updates";
}

function summaryOf({ isRunning, checkedAt }, parts) {
  if (isRunning) return partNames[parts.find(({ isUpdating }) => isUpdating)?.name] ?? "Starting";
  if (!checkedAt) return "Not checked yet";
  const count = parts.filter(({ result }) => problems.includes(result)).length;
  if (count === 0) return "Up to date";
  return count === 1 ? "1 problem" : `${count} problems`;
}

function rowFor(part) {
  const row = element("#part-row").content.firstElementChild.cloneNode(true);
  const note = row.querySelector("small");
  row.querySelector(".part-name").textContent = partNames[part.name];
  note.textContent = noteOf(part);
  note.classList.toggle("warning", problems.includes(part.result) && !part.isUpdating);
  row.querySelector(".part-version").textContent = versionText(part);
  return row;
}

function noteOf({ isUpdating, isOnlyByHand, result }) {
  if (isUpdating) return "Updating…";
  return notes[result] ?? (isOnlyByHand ? "Only when you press Update." : "");
}

function versionText({ version }) {
  if (!version) return "Not answering";
  // Some programs have no version numbers, only the time they were built.
  const built = version.match(/^(\d{4})(\d{2})(\d{2})\.\d{6}$/);
  return built ? dateText(built.slice(1).join("-")) : version;
}
