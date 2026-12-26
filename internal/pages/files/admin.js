import { copyText, send, showBriefly, showLasting } from "/assets/api.js";

const refreshMs = 5000;
const dayMs = 24 * 60 * 60 * 1000;
const bytesPerGigabyte = 1024 ** 3;
const megabytesPerGigabyte = 1024;

const soundNames = { best: "Best", small: "Smaller" };
const placeNames = { music: "YouTube Music", all: "Music and YouTube" };
const updateNotes = {
  updated: "yt-dlp · updated",
  newest: "yt-dlp · already the newest",
  broken: "yt-dlp · the new version didn't work, so nothing changed",
  failed: "yt-dlp · couldn't update, try again later",
};

const element = (selector) => document.querySelector(selector);
const signInForm = element("#sign-in");
const dashboard = element("#dashboard");
const settingsForm = element("#settings");

let state;
let testNotice = "";

start();

function start() {
  signInForm.addEventListener("submit", signIn);
  element("#sign-out").addEventListener("click", signOut);
  element("#test").addEventListener("click", playTestSong);
  element("#update").addEventListener("click", () => change("POST", "/update"));
  element("#invite").addEventListener("click", () => change("POST", "/invites"));
  settingsForm.addEventListener("change", saveSettings);
  settingsForm.addEventListener("submit", (event) => event.preventDefault());

  refresh();
  setInterval(() => {
    if (!document.hidden && !dashboard.hidden) refresh();
  }, refreshMs);
}

async function signIn(event) {
  event.preventDefault();
  const problem = signInForm.querySelector(".problem");
  try {
    await send("POST", "/session", { body: { key: signInForm.elements.key.value.trim() } });
    problem.hidden = true;
    signInForm.reset();
    await refresh();
  } catch (error) {
    problem.textContent = error.message;
    problem.hidden = false;
  }
}

async function signOut() {
  await change("DELETE", "/session");
}

// Asks for something to change, then shows how things are afterwards.
async function change(method, address, body) {
  try {
    await send(method, address, { body });
    testNotice = "";
  } catch (error) {
    testNotice = error.message;
  }
  await refresh();
}

async function refresh() {
  try {
    state = await send("GET", "/state");
  } catch (error) {
    if (error.code === "signed_out") {
      showSignIn();
    } else {
      showOffline(error.message);
    }
    return;
  }
  show();
}

function showSignIn() {
  const wasHidden = signInForm.hidden;
  dashboard.hidden = true;
  signInForm.hidden = false;
  if (wasHidden) signInForm.elements.key.focus();
}

function showOffline(message) {
  dashboard.hidden = false;
  showStatus("Offline", true);
  showNotice(message);
  setAvailable(false);
}

function show() {
  signInForm.hidden = true;
  dashboard.hidden = false;
  setAvailable(true);

  const problem = partsProblem();
  showStatus(problem ? "Slow start" : "Working", Boolean(problem));
  showNotice(testNotice || problem);
  showFigures();
  showLinks();
  showInvites();
  showSettings();
}

function setAvailable(isAvailable) {
  for (const control of dashboard.querySelectorAll("button, input")) {
    control.disabled = !isAvailable || control.dataset.busy === "true";
  }
}

function partsProblem() {
  if (!state.update.version) return "yt-dlp isn't working, so some songs won't play.";
  if (!state.parts.lavalink) return "Lavalink isn't answering, so songs take about 10 seconds to start.";
  if (!state.parts.cipher) return "yt-cipher isn't answering, so songs may take about 10 seconds to start.";
  return "";
}

function showStatus(words, isWarning) {
  element("#status").textContent = words;
  element("#status").classList.toggle("warning", isWarning);
}

function showNotice(message) {
  element("#notice").textContent = message;
  element("#notice").hidden = !message;
}

function showFigures() {
  element("#listening").textContent = state.listening;
  element("#listening-limit").textContent = `of ${state.settings.maxListeners}`;
  element("#storage").textContent = oneDecimal(state.usedBytes / bytesPerGigabyte);
  element("#storage-limit").textContent = `of ${gigabytes(state.settings.cacheMegabytes)} GB`;

  const { version, isRunning, result } = state.update;
  const button = element("#update");
  element("#version").textContent = version || "Not working";
  element("#update-note").textContent = updateNotes[result] ?? "yt-dlp";
  button.textContent = isRunning ? "Updating…" : "Update";
  button.dataset.busy = isRunning;
  button.disabled = isRunning;
}

function showLinks() {
  element("#links").hidden = state.links.length === 0;
  element("#no-links").hidden = state.links.length > 0;
  showRows("#links", "#link-row", state.links, (link) => link.id, addLinkActions, (row, link) => {
    row.querySelector(".name").textContent = link.name;
    row.querySelector(".sound").textContent = soundNames[link.choices.sound];
    row.querySelector(".places").textContent = placeNames[link.choices.places];
    row.querySelector(".last-used").textContent = daysAgo(link.lastUsed);
    row.querySelector(".switch").checked = link.isOn;
    row.querySelector(".switch").setAttribute("aria-label", `${link.name} is on`);
    row.querySelector(".danger").setAttribute("aria-label", `Remove ${link.name}`);
  });
}

function addLinkActions(row, id) {
  const toggle = row.querySelector(".switch");
  toggle.addEventListener("change", () => change("PATCH", `/links/${id}`, { isOn: toggle.checked }));
  row.querySelector(".danger").addEventListener("click", () => askToRemove(id));
}

function askToRemove(id) {
  const dialog = element("#remove");
  const { name } = state.links.find((link) => link.id === id);
  dialog.querySelector("h2").textContent = `Remove ${name}?`;
  // The dialog closes by itself. Its close event would come late in a tab that has
  // just been left.
  dialog.querySelector(".danger").onclick = () => change("DELETE", `/links/${id}`);
  dialog.showModal();
}

function showInvites() {
  element("#invites").hidden = state.invites.length === 0;
  element("#no-invites").hidden = state.invites.length > 0;
  showRows("#invites", "#invite-row", state.invites, (invite) => invite.code, addInviteActions, (row, invite) => {
    row.querySelector(".code").textContent = invite.code;
    row.querySelector(".ends").textContent = endsIn(invite.expiresAt);
    row.querySelector(".danger").setAttribute("aria-label", `Remove ${invite.code}`);
  });
}

function addInviteActions(row, code) {
  row.querySelector(".copy").addEventListener("click", async () => {
    const label = row.querySelector(".copy span");
    try {
      await copyText(`${state.settings.publicAddress}/#${code}`);
      showBriefly(label, "Copied", "Copy link");
    } catch {
      showBriefly(label, "Couldn't copy", "Copy link");
    }
  });
  row.querySelector(".danger").addEventListener("click", () => change("DELETE", `/invites/${code}`));
}

// Keeps rows that are still there, so the one being used never loses the keyboard focus.
function showRows(table, template, items, idOf, addActions, fill) {
  const body = element(`${table} tbody`);
  const oldRows = new Map([...body.rows].map((row) => [row.dataset.id, row]));

  items.forEach((item, position) => {
    const id = idOf(item);
    let row = oldRows.get(id);
    if (!row) {
      row = element(template).content.firstElementChild.cloneNode(true);
      row.dataset.id = id;
      addActions(row, id);
    }
    oldRows.delete(id);
    fill(row, item);
    if (body.rows[position] !== row) body.insertBefore(row, body.rows[position] ?? null);
  });
  for (const row of oldRows.values()) row.remove();
}

function showSettings() {
  if (settingsForm.contains(document.activeElement)) return;
  settingsForm.elements.publicAddress.value = state.settings.publicAddress;
  settingsForm.elements.maxListeners.value = state.settings.maxListeners;
  settingsForm.elements.cacheGigabytes.value = gigabytes(state.settings.cacheMegabytes);
}

async function saveSettings() {
  const { publicAddress, maxListeners, cacheGigabytes } = settingsForm.elements;
  const note = element("#settings-note");
  try {
    state.settings = await send("PUT", "/settings", {
      body: {
        publicAddress: publicAddress.value,
        maxListeners: Math.trunc(Number(maxListeners.value)),
        cacheMegabytes: Math.round(Number(cacheGigabytes.value) * megabytesPerGigabyte),
      },
    });
    note.className = "";
    showBriefly(note, "Saved", "");
    showFigures();
  } catch (error) {
    note.className = "problem";
    showLasting(note, error.message);
  }
}

async function playTestSong() {
  const button = element("#test");
  const label = button.querySelector("span");
  button.dataset.busy = true;
  button.disabled = true;
  label.textContent = "Trying a song…";
  try {
    testNotice = testResult(await send("POST", "/test-song"));
  } catch (error) {
    testNotice = error.message;
  }

  button.dataset.busy = false;
  label.textContent = "Play a test song";
  await refresh();
}

function testResult({ quick, prepared }) {
  if (quick && prepared) return "The test song plays.";
  if (prepared) return "The test song plays, but songs take about 10 seconds to start right now.";
  if (quick) return "The test song plays, but yt-dlp doesn't work. Try an update.";
  return "The test song doesn't play. Try an update.";
}

function daysAgo(day) {
  if (!day) return "Never";
  const today = new Date().toISOString().slice(0, 10);
  const days = Math.round((Date.parse(today) - Date.parse(day)) / dayMs);
  if (days <= 0) return "Today";
  if (days === 1) return "Yesterday";
  return `${days} days ago`;
}

function endsIn(time) {
  const days = Math.ceil((Date.parse(time) - Date.now()) / dayMs);
  return days <= 1 ? "Within a day" : `In ${days} days`;
}

const oneDecimal = (value) => String(Math.round(value * 10) / 10);
const gigabytes = (megabytes) => oneDecimal(megabytes / megabytesPerGigabyte);
