// The part of the admin page about the host's own YouTube account.
import { copyText, send, showBriefly, whileBusy } from "/assets/api.js";

const element = (selector) => document.querySelector(selector);
const termsDialog = element("#youtube-terms");
const codeDialog = element("#enter-code");
const cookieDialog = element("#add-cookies");
const cookieFile = element("#cookie-file");

let state;
// What the host wanted to do when the terms opened.
let continueAfterTerms;
let loginProblem = "";
// Opens the code once when it was asked for here. After that the dialog can be closed.
let isCodeWanted = false;

// change sends something and shows how things are afterwards; refresh only shows.
export function listenToYouTube(change, refresh) {
  element("#accept-youtube-terms").addEventListener("click", () => {
    termsDialog.close();
    continueAfterTerms();
  });

  const signInToLavalink = async () => {
    if (!state.login.code) await getCode();
    isCodeWanted = !loginProblem;
    await refresh();
  };
  element("#login .sign-in").addEventListener("click", () => {
    if (state.login.code) signInToLavalink();
    else askToAccept(signInToLavalink);
  });
  element("#login .danger").addEventListener("click", () => change("DELETE", "/admin/youtube/lavalink"));
  element("#cancel-code").addEventListener("click", () => change("DELETE", "/admin/youtube/lavalink"));
  element("#copy-code").addEventListener("click", copyCode);

  element("#cookies .sign-in").addEventListener("click", () => askToAccept(openCookies));
  element("#cookies .danger").addEventListener("click", () => change("DELETE", "/admin/youtube/cookies"));
  element("#choose-cookies").addEventListener("click", () => cookieFile.click());
  cookieFile.addEventListener("change", async () => {
    await sendCookies();
    await refresh();
  });
}

function askToAccept(next) {
  continueAfterTerms = next;
  termsDialog.showModal();
}

async function getCode() {
  loginProblem = "";
  try {
    await whileBusy(element("#login .sign-in"), () => send("POST", "/admin/youtube/lavalink"));
  } catch (error) {
    loginProblem = error.message;
  }
}

export function showYouTube(newState) {
  state = newState;
  const { login, cookies } = state;
  element("#login").hidden = !login.isPossible;
  const loginStatus = loginProblem ? { words: loginProblem, look: "warning" } : statusOf(login);
  showPart("#login", login, loginStatus);
  showPart("#cookies", cookies, statusOf(cookies));
  if (!state.isAtHome) element("#cookies .sign-in").hidden = true;

  const signIn = element("#login .sign-in");
  if (signIn.dataset.busy !== "true") signIn.textContent = login.code ? "Show code" : "Sign in";
  showCode(login.code);
}

function showPart(place, { isSignedIn, isRefused, code }, { words, look }) {
  const status = element(`${place} small`);
  status.textContent = words;
  status.className = look;
  element(`${place} .sign-in`).hidden = isSignedIn && !isRefused && !code;
  element(`${place} .danger`).hidden = !isSignedIn;
}

function statusOf({ isSignedIn, isRefused, code }) {
  if (code) return { words: "Waiting for you to enter the code", look: "" };
  if (isRefused) return { words: "YouTube doesn't accept this sign-in any more", look: "warning" };
  if (isSignedIn) return { words: "Signed in", look: "good" };
  return { words: "Not signed in", look: "" };
}

function showCode(code) {
  if (!code) {
    codeDialog.close();
    return;
  }
  element("#code-text").textContent = code.text;
  for (const link of document.querySelectorAll(".code-page")) link.href = code.address;
  element("#enter-code p .code-page").textContent = code.address.replace(/^https:\/\/(www\.)?/, "");
  if (isCodeWanted && !codeDialog.open) codeDialog.showModal();
  isCodeWanted = false;
}

async function copyCode() {
  const label = element("#copy-code span");
  try {
    await copyText(element("#code-text").textContent);
    showBriefly(label, "Copied", "Copy code");
  } catch {
    showBriefly(label, "Couldn't copy", "Copy code");
  }
}

function openCookies() {
  showCookieProblem("");
  cookieDialog.showModal();
}

async function sendCookies() {
  const [file] = cookieFile.files;
  if (!file) return;
  showCookieProblem("");
  const button = element("#choose-cookies");
  try {
    const youTubeOnly = onlyYouTube(await file.text());
    await whileBusy(button, () => send("PUT", "/admin/youtube/cookies", { body: { file: youTubeOnly } }), "Checking…");
    cookieDialog.close();
  } catch (error) {
    showCookieProblem(error.message);
  } finally {
    // The same file can be chosen again.
    cookieFile.value = "";
  }
}

// Cookies of other websites never leave the browser.
function onlyYouTube(text) {
  return text.split(/\r?\n/).filter((line) => /^\S*youtube\.com\t/.test(line)).join("\n");
}

function showCookieProblem(message) {
  const problem = cookieDialog.querySelector(".problem");
  problem.textContent = message;
  problem.hidden = !message;
}
