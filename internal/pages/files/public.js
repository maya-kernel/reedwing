import { copyText, send, showBriefly } from "/assets/api.js";
import { readChoices, showChoices } from "/assets/choices.js";

const shownKeyLength = 6;

const lead = document.querySelector("#lead");
const createForm = document.querySelector("#create");
const changeForm = document.querySelector("#change");
const ready = document.querySelector("#ready");
const gone = document.querySelector("#gone");
const copyButton = document.querySelector("#copy");

start();

function start() {
  for (const place of document.querySelectorAll(".choices")) {
    place.replaceWith(document.querySelector("#choices").content.cloneNode(true));
  }
  createForm.addEventListener("submit", createLink);
  createForm.elements.key.addEventListener("change", showWhatTheKeyAllows);
  changeForm.addEventListener("submit", saveChanges);
  copyButton.addEventListener("click", copyLink);

  if (keyInAddress()) {
    openLink(keyInAddress());
  } else {
    showCreateForm();
  }
}

// A link looks like /<key>/manifest.json.
function keyInAddress() {
  const parts = location.pathname.split("/");
  return parts.length === 3 && parts[2] === "manifest.json" ? decodeURIComponent(parts[1]) : "";
}

const addressOf = (key) => `/${encodeURIComponent(key)}/manifest.json`;

function showCreateForm() {
  const { key, name } = createForm.elements;
  // A setup link brings the key along.
  key.value = decodeURIComponent(location.hash.slice(1));
  createForm.hidden = false;
  (key.value ? name : key).focus();
  showWhatTheKeyAllows();
}

// Until there is a working key, only the choices every key has can be shown.
async function showWhatTheKeyAllows() {
  const key = createForm.elements.key.value.trim();
  const choices = readChoices(createForm);
  let details = { abilities: [], languages: [] };
  try {
    if (key) details = await send("GET", "/links/mine", { key });
  } catch {
    // Sending the form says what is wrong with the key.
  }
  if (createForm.elements.key.value.trim() !== key) return;
  showChoices(createForm, { ...details, choices });
  createForm.querySelector(".toggle").hidden = !details.languages.length;
}

async function createLink(event) {
  event.preventDefault();
  await submit(createForm, async () => {
    const key = createForm.elements.key.value.trim();
    const details = readForm(createForm);
    await send("PUT", "/links/mine", { key, body: details });

    // Reloading the page now shows the link instead of losing it.
    history.replaceState(null, "", addressOf(key));
    createForm.hidden = true;
    lead.textContent = "Your link is ready.";
    showLink(key, details.name);
    copyButton.focus();
  });
}

async function openLink(key) {
  try {
    const details = await send("GET", "/links/mine", { key });
    lead.textContent = "Your link";
    showLink(key, details.name);
    // The form below shows the name and the choices already.
    document.querySelector("#link-name").hidden = true;
    document.querySelector("#later").hidden = true;
    changeForm.elements.name.value = details.name;
    showChoices(changeForm, details);
    changeForm.hidden = false;
  } catch (error) {
    const isGone = error.code === "unauthorized";
    document.querySelector("#gone-text").textContent = isGone
      ? "This link doesn't work any more. Ask the person who gave it to you for a new API key."
      : error.message;
    lead.hidden = true;
    gone.hidden = false;
  }
}

function showLink(key, name) {
  document.querySelector("#link-name").textContent = name;
  document.querySelector("#link").textContent =
    `${location.origin}/${key.slice(0, shownKeyLength)}…/manifest.json`;
  ready.hidden = false;
}

async function saveChanges(event) {
  event.preventDefault();
  await submit(changeForm, async () => {
    const details = readForm(changeForm);
    await send("PUT", "/links/mine", { key: keyInAddress(), body: details });
    showBriefly(changeForm.querySelector("button span"), "Saved", "Save changes");
  });
}

async function copyLink() {
  const label = copyButton.querySelector("span");
  try {
    await copyText(location.origin + addressOf(keyInAddress()));
    showBriefly(label, "Copied", "Copy link");
  } catch {
    showBriefly(label, "Copy it from the address bar", "Copy link");
  }
}

function readForm(form) {
  return { name: form.elements.name.value.trim(), choices: readChoices(form) };
}

// Keeps a form from being sent twice and shows what went wrong.
async function submit(form, action) {
  const button = form.querySelector("button");
  const problem = form.querySelector(".problem");
  problem.hidden = true;
  button.disabled = true;
  try {
    await action();
  } catch (error) {
    problem.textContent = error.code === "unauthorized" ? "This API key is wrong or switched off." : error.message;
    problem.hidden = false;
  } finally {
    button.disabled = false;
  }
}
