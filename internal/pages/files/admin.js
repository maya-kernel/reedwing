import { copyText, send, showBriefly, showLasting } from "/assets/api.js";
import { abilityNames } from "/assets/names.js";
import { listenToOutsidePage, showOutsidePage } from "/assets/outside-page.js";
import { listenToOutside, showOutside } from "/assets/outside.js";
import { listenToTidal, showTidal } from "/assets/tidal.js";
import { listenToYouTube, showYouTube } from "/assets/youtube.js";

const refreshMs = 5000;
const dayMs = 24 * 60 * 60 * 1000;
const bytesPerGigabyte = 1024 ** 3;
const megabytesPerGigabyte = 1024;

const soundNames = { best: "Best", small: "Smaller" };
const placeNames = { music: "YouTube Music", all: "Everywhere" };
const updateNotes = {
  updated: "yt-dlp · updated",
  newest: "yt-dlp · already the newest",
  broken: "yt-dlp · the new version didn't work, so nothing changed",
  failed: "yt-dlp · couldn't update, try again later",
};

const element = (selector) => document.querySelector(selector);
const createAccountForm = element("#create-account");
const signInForm = element("#sign-in");
const dashboard = element("#dashboard");
const settingsForm = element("#settings");

let state;
let testNotice = "";
// The key made last, until it is hidden. The server can't show it again.
let newKey;

start();

function start() {
  createAccountForm.addEventListener("submit", createAccount);
  signInForm.addEventListener("submit", signIn);
  element("#sign-out").addEventListener("click", signOut);
  element("#test").addEventListener("click", playTestSong);
  element("#update").addEventListener("click", () => change("POST", "/admin/update"));
  element("#create-key").addEventListener("click", createKey);
  element("#hide-key").addEventListener("click", hideKey);
  element("#copy-key").addEventListener("click", () => copyNewKey("#copy-key", newKey.key, "Copy key"));
  element("#copy-setup-link").addEventListener("click", () => copyNewKey("#copy-setup-link", setupLink(), "Copy setup link"));
  listenToYouTube(change, refresh);
  listenToTidal(change, refresh);
  listenToOutside(change, refresh);
  listenToOutsidePage(change, refresh);
  settingsForm.addEventListener("change", saveSettings);
  settingsForm.addEventListener("submit", (event) => event.preventDefault());

  refresh();
  setInterval(() => {
    if (!document.hidden && !dashboard.hidden) refresh();
  }, refreshMs);
}

async function createAccount(event) {
  event.preventDefault();
  const { password, passwordAgain } = createAccountForm.elements;
  if (password.value !== passwordAgain.value) {
    showProblem(createAccountForm, "The two passwords are different.");
    return;
  }
  await enter(createAccountForm, "/admin/account");
}

async function signIn(event) {
  event.preventDefault();
  await enter(signInForm, "/admin/session");
}

async function enter(form, address) {
  const { userName, password, code } = form.elements;
  try {
    await send("POST", address, { body: { userName: userName.value, password: password.value, code: code?.value } });
  } catch (error) {
    showProblem(form, error.message);
    return;
  }
  showProblem(form, "");
  form.reset();
  await refresh();
}

function showProblem(form, message) {
  const problem = form.querySelector(".problem");
  problem.textContent = message;
  problem.hidden = !message;
}

async function signOut() {
  await change("DELETE", "/admin/session");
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
    state = await send("GET", "/admin/state");
  } catch (error) {
    if (error.code === "no_account") {
      showForm(createAccountForm);
    } else if (error.code === "signed_out" || error.code === "signed_out_outside") {
      askForCode(error.code === "signed_out_outside");
      showForm(signInForm);
    } else {
      showOffline(error.message);
    }
    return;
  }
  show();
}

function showForm(form) {
  const wasHidden = form.hidden;
  hideForms();
  newKey = undefined;
  dashboard.hidden = true;
  form.hidden = false;
  if (wasHidden) form.elements.userName.focus();
}

// Signing in from outside takes more than the password.
function askForCode(isNeeded) {
  element("#sign-in-code").hidden = !isNeeded;
  signInForm.elements.code.required = isNeeded;
}

function hideForms() {
  createAccountForm.hidden = true;
  signInForm.hidden = true;
}

function showOffline(message) {
  dashboard.hidden = false;
  showStatus("Offline", true);
  showNotice(message);
  setAvailable(false);
}

function show() {
  hideForms();
  dashboard.hidden = false;
  setAvailable(true);

  const problem = partsProblem();
  showStatus(problem ? "Slow start" : "Working", Boolean(problem));
  showNotice(testNotice || problem);
  showFigures();
  showNewKey();
  showLinks();
  showAbilities();
  showExceptions();
  showYouTube(state);
  showTidal(state, change);
  showOutside(state, refresh);
  showOutsidePage(state);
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

async function createKey() {
  try {
    newKey = await send("POST", "/admin/links");
    testNotice = "";
  } catch (error) {
    testNotice = error.message;
  }
  await refresh();
  if (newKey) element("#copy-key").focus();
}

function showNewKey() {
  if (!state.links.some((link) => link.id === newKey?.id)) newKey = undefined;
  element("#new-key").hidden = !newKey;
  element("#new-key-text").textContent = newKey?.key ?? "";
}

function hideKey() {
  newKey = undefined;
  showNewKey();
  element("#create-key").focus();
}

// Opens the public page with the key filled in.
const setupLink = () => `${state.outside.address || state.settings.publicAddress}/configure#${newKey.key}`;

async function copyNewKey(button, text, usualWords) {
  const label = element(`${button} span`);
  try {
    await copyText(text);
    showBriefly(label, "Copied", usualWords);
  } catch {
    showBriefly(label, "Couldn't copy", usualWords);
  }
}

function showLinks() {
  element("#links").hidden = state.links.length === 0;
  element("#no-links").hidden = state.links.length > 0;
  showRows("#links", "#link-row", state.links, (link) => link.id, addLinkActions, (row, link) => {
    row.querySelector(".name").textContent = link.name;
    row.querySelector(".key-start").textContent = `${link.keyStart}…`;
    row.querySelector(".name").dataset.keyStart = `${link.keyStart}…`;
    row.querySelector(".sound").textContent = soundOf(link);
    row.querySelector(".places").textContent = placeNames[link.choices.places];
    row.querySelector(".last-used").textContent = daysAgo(link.lastUsed);
    row.querySelector(".switch").checked = link.isOn;
    row.querySelector(".switch").setAttribute("aria-label", `${link.name} is on`);
    row.querySelector(".abilities").setAttribute("aria-label", `What ${link.name} can use`);
    row.querySelector(".danger").setAttribute("aria-label", `Remove ${link.name}`);
  });
}

function soundOf({ choices, hasLossless }) {
  const isLossless = hasLossless && choices.sound === "best" && state.tidal.isSignedIn;
  return isLossless ? "Lossless" : soundNames[choices.sound];
}

function addLinkActions(row, id) {
  const toggle = row.querySelector(".switch");
  toggle.addEventListener("change", () => change("PATCH", `/admin/links/${id}`, { isOn: toggle.checked }));
  row.querySelector(".abilities").addEventListener("click", () => openExceptions(id));
  row.querySelector(".danger").addEventListener("click", () => askToRemove(id));
}

const isOnForAll = (ability) => !(state.settings.abilitiesOff ?? []).includes(ability);

function showAbilities() {
  showSwitches(element("#abilities"), isOnForAll, (ability, isOn) => {
    const abilitiesOff = state.abilities.filter((other) => !(other === ability ? isOn : isOnForAll(other)));
    change("PUT", "/admin/settings", { abilitiesOff });
  });
}

let exceptionsFor;

function openExceptions(id) {
  exceptionsFor = id;
  showExceptions();
  element("#exceptions").showModal();
}

// A switch that says the same as the general one isn't an exception.
function showExceptions() {
  const link = state.links.find(({ id }) => id === exceptionsFor);
  if (!link) {
    element("#exceptions").close();
    return;
  }
  element("#exceptions h2").textContent = `What ${link.name} can use`;
  const exceptions = link.exceptions ?? {};
  showSwitches(element("#exceptions .ability-list"), (ability) => exceptions[ability] ?? isOnForAll(ability), (ability, isOn) => {
    const { [ability]: _, ...others } = exceptions;
    const wanted = isOn === isOnForAll(ability) ? others : { ...others, [ability]: isOn };
    change("PATCH", `/admin/links/${link.id}`, { exceptions: wanted });
  });
}

function showSwitches(place, isOn, onChange) {
  if (!place.hasChildNodes()) {
    for (const ability of state.abilities) {
      const row = element("#ability-switch").content.firstElementChild.cloneNode(true);
      row.dataset.ability = ability;
      row.querySelector("span").textContent = abilityNames[ability];
      place.append(row);
    }
  }
  for (const row of place.children) {
    const toggle = row.querySelector("input");
    toggle.checked = isOn(row.dataset.ability);
    toggle.onchange = () => onChange(row.dataset.ability, toggle.checked);
  }
}

function askToRemove(id) {
  const dialog = element("#remove");
  const { name } = state.links.find((link) => link.id === id);
  dialog.querySelector("h2").textContent = `Remove ${name}?`;
  // The dialog closes by itself. Its close event would come late in a tab that has
  // just been left.
  dialog.querySelector(".danger").onclick = () => change("DELETE", `/admin/links/${id}`);
  dialog.showModal();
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
  // The checked domain takes its place while there is one.
  element("#home-address").hidden = Boolean(state.outside.address);
  if (settingsForm.contains(document.activeElement)) return;
  settingsForm.elements.publicAddress.value = state.settings.publicAddress;
  settingsForm.elements.maxListeners.value = state.settings.maxListeners;
  settingsForm.elements.cacheGigabytes.value = gigabytes(state.settings.cacheMegabytes);
}

async function saveSettings() {
  const { publicAddress, maxListeners, cacheGigabytes } = settingsForm.elements;
  const note = element("#settings-note");
  try {
    state.settings = await send("PUT", "/admin/settings", {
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
    testNotice = testResult(await send("POST", "/admin/test-song"));
  } catch (error) {
    testNotice = error.message;
  }

  button.dataset.busy = false;
  label.textContent = "Play a test song";
  await refresh();
}

function testResult({ lossless, ...others }) {
  const tidalResults = { true: " Tidal plays too.", false: " Tidal doesn't play it." };
  return youTubeResult(others) + (tidalResults[lossless] ?? "");
}

function youTubeResult({ quick, prepared }) {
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

const oneDecimal = (value) => String(Math.round(value * 10) / 10);
const gigabytes = (megabytes) => oneDecimal(megabytes / megabytesPerGigabyte);
