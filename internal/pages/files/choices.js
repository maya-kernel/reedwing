import { abilityNames } from "./names.js";

const maxLanguages = 5;

// In the order a Home shows them.
const categoryNames = {
  "new-songs": "New songs",
  "new-releases": "New albums",
  "biggest-hits": "Biggest hits",
  "popular-artists": "Popular artists",
  countries: "Around the world",
  "top-songs": "Top songs",
  "genre-charts": "Genre charts",
};

const defaults = { sound: "best", places: "all", abilitiesOff: [], homeOff: [], languages: [], hideExplicit: false };

// Fills a form with choices, and with what the host lets this key choose from.
export function showChoices(form, { choices, abilities, languages, hasLossless = false }) {
  const { sound, places, abilitiesOff, homeOff, languages: chosen, hideExplicit } = { ...defaults, ...choices };
  form.elements.sound.value = sound;
  form.elements.places.value = places;
  form.elements.hideExplicit.checked = hideExplicit;
  form.querySelector(".lossless").hidden = !hasLossless;

  const usable = abilities.map((ability) => [ability, abilityNames[ability]]);
  addChips(form, ".abilities", "abilities", usable, (ability) => !abilitiesOff.includes(ability));
  addChips(form, ".home", "home", Object.entries(categoryNames), (category) => !homeOff.includes(category));
  addChips(form, ".languages", "languages", languages.map(({ code, name }) => [code, name]), (code) => chosen.includes(code));
  form.querySelector(".abilities").hidden = usable.length === 0;

  form.onchange = () => showWhatFits(form);
  showWhatFits(form);
}

export function readChoices(form) {
  const { sound, places, hideExplicit } = form.elements;
  return {
    sound: sound.value,
    places: places.value,
    abilitiesOff: valuesOf(form, "abilities", false),
    homeOff: valuesOf(form, "home", false),
    languages: valuesOf(form, "languages", true),
    hideExplicit: hideExplicit.checked,
  };
}

const boxes = (form, name) => [...form.querySelectorAll(`input[name="${name}"]`)];

const valuesOf = (form, name, isChecked) =>
  boxes(form, name).filter((box) => box.checked === isChecked).map((box) => box.value);

function addChips(form, place, name, entries, isOn) {
  const chips = entries.map(([value, words]) => {
    const box = Object.assign(document.createElement("input"), { type: "checkbox", name, value, checked: isOn(value) });
    const chip = document.createElement("label");
    chip.append(box, words);
    return chip;
  });
  form.querySelector(`${place} .chips`).replaceChildren(...chips);
}

// Home's own choices only matter while there is a Home.
function showWhatFits(form) {
  const hasHome = boxes(form, "abilities").some((box) => box.value === "home" && box.checked);
  form.querySelector(".home").hidden = !hasHome;
  form.querySelector(".languages").hidden = !hasHome;

  const languages = boxes(form, "languages");
  const chosen = languages.filter((box) => box.checked);
  for (const box of languages) box.disabled = !box.checked && chosen.length >= maxLanguages;
  form.querySelector(".chosen").textContent =
    chosen.map((box) => box.parentElement.textContent).join(", ") || "None";
}
