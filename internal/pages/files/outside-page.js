// The switch that opens the admin page at the host's own domain.
import { send, whileBusy } from "/assets/api.js";
import { askToConfirm } from "/assets/outside.js";

const element = (selector) => document.querySelector(selector);
const setting = element("#outside-page-setting");
const toggle = setting.querySelector("input");
const words = setting.querySelector("small");
const scanDialog = element("#scan-code");
const scanForm = scanDialog.querySelector("form");

const usualWords = "Asks for your password and a code from your phone.";

let isOpen = false;
let problem = "";

// change sends something and shows how things are afterwards; refresh only shows.
export function listenToOutsidePage(change, refresh) {
  toggle.addEventListener("change", () => {
    // The switch moves once the change is made.
    toggle.checked = isOpen;
    if (isOpen) askToClose(change);
    else prepare();
  });
  scanForm.addEventListener("submit", async (event) => {
    event.preventDefault();
    await switchOn();
    await refresh();
  });
  scanDialog.querySelector(".cancel").addEventListener("click", () => scanDialog.close());
  // Nothing of the secret stays on the page.
  scanDialog.addEventListener("close", () => showSecret({ picture: "", secret: "", setupAddress: "" }));
}

export function showOutsidePage(state) {
  isOpen = state.isOpenOutside;
  element("#outside").hidden = !state.isAtHome;
  setting.hidden = !state.outside.address;
  if (isOpen) problem = "";
  if (toggle.dataset.busy !== "true") show();
  for (const part of document.querySelectorAll(".outside-page")) part.hidden = !isOpen;
}

function show() {
  toggle.checked = isOpen;
  words.textContent = problem || usualWords;
  words.classList.toggle("problem", Boolean(problem));
}

async function prepare() {
  problem = "";
  show();
  words.textContent = "Checking your address…";
  toggle.dataset.busy = true;
  toggle.disabled = true;
  try {
    showSecret(await send("POST", "/admin/outside/page"));
    showScanProblem("");
    scanForm.reset();
    scanDialog.showModal();
    scanForm.elements.code.focus();
  } catch (error) {
    problem = error.message;
  }
  toggle.dataset.busy = false;
  toggle.disabled = false;
  show();
}

function showSecret({ picture, secret, setupAddress }) {
  scanDialog.querySelector(".qr-code path").setAttribute("d", picture);
  scanDialog.querySelector(".secret").textContent = secret.replace(/(.{4})(?=.)/g, "$1 ");
  scanDialog.querySelector("a").href = setupAddress;
}

async function switchOn() {
  showScanProblem("");
  try {
    await whileBusy(scanForm.querySelector(".main"), () =>
      send("PUT", "/admin/outside/page", { body: { code: scanForm.elements.code.value } }));
    scanDialog.close();
  } catch (error) {
    showScanProblem(error.message);
    scanForm.elements.code.select();
  }
}

function askToClose(change) {
  askToConfirm({
    title: "Open this page only at home?",
    text: "Everyone who signed in from outside is signed out. Switching it on again needs a new QR code.",
    action: "Switch off",
    onConfirm: () => change("DELETE", "/admin/outside/page"),
  });
}

function showScanProblem(message) {
  const place = scanDialog.querySelector(".problem");
  place.textContent = message;
  place.hidden = !message;
}
