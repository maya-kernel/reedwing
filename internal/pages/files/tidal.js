// The part of the admin page about the host's own Tidal account.
import { send, whileBusy } from "/assets/api.js";

const element = (selector) => document.querySelector(selector);
const termsDialog = element("#tidal-terms");
const addressDialog = element("#tidal-address");
const signInButton = element("#tidal .sign-in");
const signOutButton = element("#tidal .danger");
const countryNames = new Intl.DisplayNames(["en"], { type: "region" });

let account;
// Opens the address once when it was asked for here. After that the dialog can be closed.
let isAddressWanted = false;

// change sends something and shows how things are afterwards; refresh only shows.
export function listenToTidal(change, refresh) {
  signInButton.addEventListener("click", () => {
    if (account.signInAddress) {
      isAddressWanted = true;
      showAddress();
    } else {
      showProblem("");
      termsDialog.showModal();
    }
  });
  element("#accept-tidal-terms").addEventListener("click", async () => {
    await getAddress();
    await refresh();
  });
  signOutButton.addEventListener("click", () => change("DELETE", "/admin/tidal"));
  element("#cancel-tidal").addEventListener("click", () => change("DELETE", "/admin/tidal"));
}

async function getAddress() {
  showProblem("");
  try {
    await whileBusy(element("#accept-tidal-terms"), () => send("POST", "/admin/tidal"));
    // Whoever cancelled meanwhile doesn't want to see it any more.
    isAddressWanted = termsDialog.open;
    termsDialog.close();
  } catch (error) {
    showProblem(error.message);
  }
}

function showProblem(message) {
  const problem = termsDialog.querySelector(".problem");
  problem.textContent = message;
  problem.hidden = !message;
}

export function showTidal(state, change) {
  account = state.tidal;
  element("#tidal").hidden = !account.isPossible;

  const { words, look } = statusOf(account);
  const status = element("#tidal small");
  status.textContent = words;
  status.className = look;
  signInButton.hidden = account.isSignedIn && !account.isRefused && !account.signInAddress;
  signInButton.textContent = account.signInAddress ? "Show address" : "Sign in";
  signOutButton.hidden = !account.isSignedIn;
  showKeys(state.links, change);
  showAddress();
}

// Keeps the switches while the keys are the same, so the one in use keeps the keyboard focus.
function showKeys(links, change) {
  const place = element("#lossless-keys");
  place.hidden = !account.isSignedIn || links.length === 0;

  const isSameList = links.length === place.children.length &&
    links.every(({ id }, position) => place.children[position].dataset.id === id);
  if (!isSameList) place.replaceChildren(...links.map((link) => switchFor(link, change)));
  links.forEach(({ name, hasLossless }, position) => {
    const row = place.children[position];
    row.querySelector("span").textContent = name;
    row.querySelector("input").checked = hasLossless;
  });
}

function switchFor({ id }, change) {
  const row = element("#ability-switch").content.firstElementChild.cloneNode(true);
  row.dataset.id = id;
  const toggle = row.querySelector("input");
  toggle.addEventListener("change", () => change("PATCH", `/admin/links/${id}`, { hasLossless: toggle.checked }));
  return row;
}

function statusOf({ isSignedIn, isRefused, country, signInAddress }) {
  if (signInAddress) return { words: "Waiting for you to sign in", look: "" };
  if (isRefused) return { words: "Tidal doesn't play lossless for this account", look: "warning" };
  if (isSignedIn) return { words: country ? `Signed in · ${countryNames.of(country)}` : "Signed in", look: "good" };
  return { words: "Not signed in", look: "" };
}

function showAddress() {
  const { signInAddress } = account;
  if (!signInAddress) {
    addressDialog.close();
    return;
  }
  for (const link of document.querySelectorAll(".tidal-page")) link.href = signInAddress;
  element("#tidal-address p .tidal-page").textContent = signInAddress.replace("https://", "");
  if (isAddressWanted && !addressDialog.open) addressDialog.showModal();
  isAddressWanted = false;
}
