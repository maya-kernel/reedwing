// Carries a message that can be shown to people.
export class RequestError extends Error {
  constructor(message, code) {
    super(message);
    this.code = code;
  }
}

export async function send(method, address, { body, key } = {}) {
  const headers = {};
  if (body) headers["Content-Type"] = "application/json";
  if (key) headers.Authorization = `Bearer ${key}`;

  const response = await reach(address, { method, headers, body: body && JSON.stringify(body) });
  const isJSON = response.headers.get("Content-Type")?.startsWith("application/json");
  const answer = isJSON ? await response.json() : null;
  if (!response.ok) {
    throw new RequestError(answer?.message ?? "That didn't work. Try again.", answer?.code);
  }
  return answer;
}

async function reach(address, options) {
  try {
    return await fetch(address, options);
  } catch {
    throw new RequestError("Reedwing can't be reached. Try again.", "offline");
  }
}

export async function copyText(text) {
  // Browsers only offer the clipboard on HTTPS and on this computer, so a page opened
  // over the home network needs the older way.
  if (navigator.clipboard) {
    await navigator.clipboard.writeText(text);
    return;
  }

  const field = document.createElement("textarea");
  field.value = text;
  field.readOnly = true;
  document.body.append(field);
  field.select();
  const hasCopied = document.execCommand("copy");
  field.remove();
  if (!hasCopied) throw new Error("the browser refused to copy");
}

const confirmationMs = 2000;

const timers = new WeakMap();

// Shows a message for a moment, then the usual words again.
export function showBriefly(label, message, usualWords) {
  clearTimeout(timers.get(label));
  label.textContent = message;
  timers.set(label, setTimeout(() => (label.textContent = usualWords), confirmationMs));
}

// Shows a message that stays.
export function showLasting(label, message) {
  clearTimeout(timers.get(label));
  label.textContent = message;
}

// Keeps a button from being pressed twice, and says that something is happening.
export async function whileBusy(button, action, words = "One moment…") {
  const usualWords = button.textContent;
  button.dataset.busy = true;
  button.disabled = true;
  button.textContent = words;
  try {
    return await action();
  } finally {
    button.dataset.busy = false;
    button.disabled = false;
    button.textContent = usualWords;
  }
}
