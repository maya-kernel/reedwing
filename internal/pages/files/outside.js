// The part of the admin page about reaching Reedwing from outside.
import { copyText, send, showBriefly, whileBusy } from "/assets/api.js";

const element = (selector) => document.querySelector(selector);
const elements = (selector) => [...document.querySelectorAll(selector)];
const tunnelForm = element("#tunnel-form");
const confirmDialog = element("#confirm-outside");

const connectingRefreshMs = 1500;
const exampleDomain = "music.example.com";
const wayNames = { tunnel: "Cloudflare Tunnel", proxy: "My own reverse proxy" };
const tunnelStatus = {
  off: { words: "Off", look: "" },
  starting: { words: "Connecting…", look: "" },
  connected: { words: "Connected", look: "good" },
  retrying: { words: "Not connected", look: "warning" },
  failed: { words: "Can't start", look: "warning" },
};

let access;
let typedDomain = "";
let isChangingAddress = false;
let isReplacingTunnel = false;
let areStepsOpen = false;
let connectingTimer;

const copies = {
  address: () => access.address,
  linkPage: () => linkPage(),
  adminPage: () => adminPage(),
  service: () => service(),
  snippet: () => snippet(),
};

// change sends something and shows how things are afterwards; refresh only shows.
export function listenToOutside(change, refresh) {
  for (const way of elements("#outside [name=way]")) {
    way.addEventListener("change", async () => {
      closeAll();
      await change("PUT", "/admin/outside/mode", { mode: way.value });
    });
  }
  for (const button of elements("#outside .copy")) {
    button.addEventListener("click", () => copy(button));
  }
  listenToAddress(change, refresh);
  listenToTunnel(change, refresh);
  listenToSteps(refresh);
}

function listenToAddress(change, refresh) {
  element("#check-again").addEventListener("click", async () => {
    showMessage(element("#outside-address .outcome"), "");
    const problem = await check(element("#check-again"), access.address);
    showMessage(element("#outside-address .outcome"), problem || "It works. Players can use this address from anywhere.");
    element("#outside-address .outcome").classList.toggle("problem", Boolean(problem));
    await refresh();
  });
  element("#change-address").addEventListener("click", () => {
    typedDomain = withoutScheme(access.address);
    isChangingAddress = true;
    show();
    element(`.guide[data-way=${access.mode}] .domain`).focus();
  });
  element("#keep-address").addEventListener("click", () => {
    closeAll();
    show();
  });
  element("#forget-address").addEventListener("click", () => {
    askToConfirm({
      title: "Forget this address?",
      text: `New setup links stop using ${withoutScheme(access.address)} until you check an address again. Your ${access.mode === "tunnel" ? "tunnel" : "proxy"} keeps running.`,
      action: "Forget address",
      onConfirm: () => change("DELETE", "/admin/outside/address"),
    });
  });
}

function listenToTunnel(change, refresh) {
  tunnelForm.addEventListener("submit", async (event) => {
    event.preventDefault();
    await saveTunnel();
    await refresh();
  });
  element("#replace-tunnel").addEventListener("click", () => {
    isReplacingTunnel = true;
    show();
    tunnelForm.elements.command.focus();
  });
  element("#keep-tunnel").addEventListener("click", () => {
    isReplacingTunnel = false;
    tunnelForm.reset();
    show();
  });
  element("#remove-tunnel").addEventListener("click", () => {
    askToConfirm({
      title: "Remove the tunnel?",
      text: "It stops, and Reedwing can't be reached at its domain any more. The tunnel stays in your Cloudflare account.",
      action: "Remove tunnel",
      onConfirm: () => change("DELETE", "/admin/outside/tunnel"),
    });
  });
}

function listenToSteps(refresh) {
  element("#outside .disclosure").addEventListener("click", () => {
    areStepsOpen = !areStepsOpen;
    show();
  });
  for (const input of elements("#outside .domain")) {
    input.addEventListener("input", () => {
      typedDomain = input.value;
      show();
    });
  }
  for (const choice of elements("#outside [name=place], #outside [name=proxy]")) {
    choice.addEventListener("change", show);
  }
  for (const step of elements("#outside .check-step")) {
    step.querySelector("form").addEventListener("submit", async (event) => {
      event.preventDefault();
      await checkTyped(step);
      await refresh();
    });
  }
}

async function saveTunnel() {
  const problem = tunnelForm.querySelector(".problem");
  const { command } = tunnelForm.elements;
  showMessage(problem, "");
  try {
    await whileBusy(tunnelForm.querySelector(".main"), () =>
      send("PUT", "/admin/outside/tunnel", { body: { command: command.value } }), "Saving…");
    isReplacingTunnel = false;
    tunnelForm.reset();
  } catch (error) {
    showMessage(problem, error.message);
  }
}

async function checkTyped(step) {
  const problem = step.querySelector(".problem");
  showMessage(problem, "");
  const message = await check(step.querySelector(".main"), domain());
  showMessage(problem, message);
  if (!message) closeAll();
}

// Returns what is wrong with an address, or nothing.
async function check(button, address) {
  try {
    const { problem } = await whileBusy(button, () =>
      send("POST", "/admin/outside/check", { body: { address } }), "Checking…");
    return problem;
  } catch (error) {
    return error.message;
  }
}

function closeAll() {
  typedDomain = "";
  isChangingAddress = false;
  isReplacingTunnel = false;
  areStepsOpen = false;
  for (const problem of elements("#outside .check-step .problem, #outside-address .outcome")) showMessage(problem, "");
}

// refresh shows a connecting tunnel sooner than the page's usual rhythm would.
export function showOutside(state, refresh) {
  access = state.outside;
  show();
  clearTimeout(connectingTimer);
  if (access.tunnel.connection === "starting") connectingTimer = setTimeout(refresh, connectingRefreshMs);
}

function show() {
  const isWorking = Boolean(access.address) && !isChangingAddress;
  showStatus();
  showWays();

  element("#outside-address").hidden = !isWorking;
  element("#address-text").textContent = access.address;
  showPageAddress(element("#link-page-text"), linkPage());
  showPageAddress(element("#outside-page-text"), adminPage());

  showSteps(isWorking);
  showTunnelSteps();
  showProxySteps();
}

// Where there is little room, the line breaks before the page's name and not inside it.
function showPageAddress(place, pageAddress) {
  const page = pageAddress.slice(access.address.length);
  place.replaceChildren(access.address, document.createElement("wbr"), page);
}

function showStatus() {
  const { words, look } = currentStatus();
  const status = element("#outside header small");
  status.textContent = words;
  status.className = look;
}

function currentStatus() {
  const { mode, address, tunnel } = access;
  if (mode === "tunnel" && tunnel.hasToken && !(address && tunnel.connection === "connected")) {
    return tunnelStatus[tunnel.connection];
  }
  return address ? { words: "Working", look: "good" } : { words: "", look: "" };
}

function showWays() {
  for (const way of elements("#outside .way")) {
    const choice = way.querySelector("input");
    choice.checked = choice.value === access.mode;
    way.querySelector(".way-note").textContent = pausedNote(choice.value);
  }
}

// Says what a way that isn't chosen still keeps.
function pausedNote(way) {
  if (way === access.mode) return "";
  const address = withoutScheme(access.paused[way] ?? "");
  if (address) return `Paused · ${address}`;
  return way === "tunnel" && access.tunnel.hasToken ? "Paused" : "";
}

function showSteps(isWorking) {
  const isOpen = !isWorking || areStepsOpen;
  element("#outside-steps").hidden = access.mode === "off";
  element("#outside .steps-head").hidden = !isWorking && !isChangingAddress;
  element("#outside .disclosure").hidden = !isWorking;
  element("#outside .disclosure").setAttribute("aria-expanded", isOpen);
  element("#outside .disclosure span").textContent = `Setup steps · ${wayNames[access.mode] ?? ""}`;
  element("#keep-address").hidden = !isChangingAddress;

  for (const guide of elements("#outside .guide")) guide.hidden = !isOpen || guide.dataset.way !== access.mode;
  for (const step of elements("#outside .check-step")) {
    step.hidden = isWorking;
    const button = step.querySelector(".main");
    button.disabled = button.dataset.busy === "true" || !domain();
  }
  for (const input of elements("#outside .domain")) {
    if (input !== document.activeElement) input.value = typedDomain;
  }
}

function showTunnelSteps() {
  const { hasToken, id, connection, problem } = access.tunnel;
  const isAsking = !hasToken || isReplacingTunnel;
  element("#outside .saved-tunnel").hidden = isAsking;
  element("#tunnel-id").textContent = `tunnel ${id.slice(0, 8)}`;
  tunnelForm.hidden = !isAsking;
  element("#keep-tunnel").hidden = !hasToken;
  showMessage(element("#tunnel-problem"), problem);
  element("#service-text").textContent = service();
  element("#tunnel-check-hint").textContent = hasToken && connection !== "connected"
    ? "Wait until the tunnel is connected, then check your address."
    : "Reedwing calls itself through the internet to make sure your address really reaches it.";
}

function showProxySteps() {
  const place = chosen("place");
  const proxy = chosen("proxy");
  for (const part of elements("#outside [data-place]")) part.hidden = part.dataset.place !== place;
  for (const part of elements("#outside [data-proxy]")) part.hidden = part.dataset.proxy !== proxy;

  const labels = domain().split(".");
  element("#record-name").textContent = labels.length > 2 ? labels[0] : "music";
  element("#snippet-text").textContent = snippet();
  element("#certbot-text").textContent = `certbot --nginx -d ${domain() || exampleDomain}`;
  element("#outside .typed-domain").textContent = domain() || "Enter your domain in step 1";
  element("#outside .typed-domain").classList.toggle("quiet", !domain());
}

function snippet() {
  const name = domain() || exampleDomain;
  if (chosen("proxy") === "caddy") return `${name} {\n\treverse_proxy ${upstream()}\n}`;
  return `server {
    listen 80;
    server_name ${name};

    location / {
        proxy_pass http://${upstream()};
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_buffering off;
    }
}`;
}

// Where the proxy finds Reedwing. Docker may publish another port than Reedwing listens on, so
// the one this page was opened at counts.
function upstream() {
  const port = location.port || access.port;
  const isNetworkAddress = !["localhost", "127.0.0.1", "[::1]"].includes(location.hostname);
  const hosts = {
    docker: "host.docker.internal",
    host: "localhost",
    other: isNetworkAddress ? location.hostname : "<this computer's address>",
  };
  return `${hosts[chosen("place")]}:${port}`;
}

const chosen = (name) => element(`#outside [name=${name}]:checked`).value;
const service = () => `http://localhost:${access.port}`;
const linkPage = () => `${access.address}/configure`;
const adminPage = () => `${access.address}/admin`;
const withoutScheme = (address) => address.replace(/^https?:\/\//i, "");
const domain = () => withoutScheme(typedDomain.trim()).replace(/[/?#].*$/, "").toLowerCase();

async function copy(button) {
  const label = button.querySelector("span");
  try {
    await copyText(copies[button.dataset.copies]());
    showBriefly(label, "Copied", "Copy");
  } catch {
    showBriefly(label, "Couldn't copy", "Copy");
  }
}

export function askToConfirm({ title, text, action, onConfirm }) {
  const button = confirmDialog.querySelector(".danger");
  confirmDialog.querySelector("h2").textContent = title;
  confirmDialog.querySelector("p").textContent = text;
  button.textContent = action;
  // The dialog closes by itself.
  button.onclick = () => {
    closeAll();
    onConfirm();
  };
  confirmDialog.showModal();
}

function showMessage(place, message) {
  place.textContent = message;
  place.hidden = !message;
}
