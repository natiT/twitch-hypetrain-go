// Name placement editor: one per car slot, appended to that slot's panel.
// Drag "User 1" / "User 2" (with a sample emote below) onto the car image; positions are stored as percent
// of the car box, so they match the overlay whatever the editor's size.
// Loaded after setup.js, which defines `slots` and builds the panels.

// Must match .car width/height in overlay.css; the editor draws the car
// bigger and scales the font by the same factor.
const OVERLAY_CAR_PX = 200;
const EDITOR_CAR_PX = 250;
const EDITOR_SCALE = EDITOR_CAR_PX / OVERLAY_CAR_PX;

// Same limits the server clamps to (internal/config/names.go).
const NAME_LIMITS = { xMin: -25, xMax: 125, yMin: -50, yMax: 125, sizeMin: 10, sizeMax: 48, emoteMin: 16, emoteMax: 128 };
const SEAT_COUNT = 2; // config.DefaultContributorsPerCar
// Must match overlay.js: the name's line height + vertical padding that center
// the name on the seat point.
const NAME_LINE_HEIGHT = 1.25;
const NAME_PADDING_Y_PX = 2;
// Placeholder emote under the sample names: Twitch's global "Kappa".
const SAMPLE_EMOTE_URL = "https://static-cdn.jtvnw.net/emoticons/v2/25/default/dark/2.0";
const DEFAULT_LAYOUT = { fontSize: 18, emoteSize: 32, seats: [{ x: 33, y: -12 }, { x: 66, y: -12 }] };

const nameLayouts = {};

for (const slot of slots) {
  nameLayouts[slot.media] = structuredClone(DEFAULT_LAYOUT);
  buildNameEditor(slot.media);
}

function buildNameEditor(media) {
  const editor = document.createElement("div");
  editor.className = "name-editor";
  editor.innerHTML = `
    <p><strong>Name positions</strong> – drag the names onto the image.</p>
    <div class="name-stage">
      <div class="name-car" id="${media}-namecar"></div>
    </div>
    <label>Name size: <span id="${media}-namesize-out"></span> px
      <input type="range" id="${media}-namesize" min="${NAME_LIMITS.sizeMin}" max="${NAME_LIMITS.sizeMax}"></label>
    <label>Emote size: <span id="${media}-emotesize-out"></span> px
      <input type="range" id="${media}-emotesize" min="${NAME_LIMITS.emoteMin}" max="${NAME_LIMITS.emoteMax}"></label>`;
  document.querySelector(`[data-panel="${media}"] .fields`).appendChild(editor);

  const car = document.getElementById(media + "-namecar");
  for (let seat = 0; seat < SEAT_COUNT; seat++) {
    const label = document.createElement("div");
    label.className = "passenger";
    label.dataset.seat = seat;
    const name = document.createElement("div");
    name.className = "name";
    name.textContent = "User " + (seat + 1);
    const emote = document.createElement("img");
    emote.className = "emote";
    emote.alt = "";
    emote.draggable = false;
    emote.src = SAMPLE_EMOTE_URL;
    label.append(name, emote);
    car.appendChild(label);
    makeDraggable(media, car, label, seat);
  }

  const sizeSlider = document.getElementById(media + "-namesize");
  sizeSlider.addEventListener("input", () => {
    nameLayouts[media].fontSize = Number(sizeSlider.value);
    renderNameEditor(media);
  });
  sizeSlider.addEventListener("change", () => postNameLayout(media));

  const emoteSlider = document.getElementById(media + "-emotesize");
  emoteSlider.addEventListener("input", () => {
    nameLayouts[media].emoteSize = Number(emoteSlider.value);
    renderNameEditor(media);
  });
  emoteSlider.addEventListener("change", () => postNameLayout(media));

  if (media === "lead") addLeadRidersPicker(editor);

  setNameEditorImage(media, "/media/" + media);
  renderNameEditor(media);
}

function showLeadRiders(count) {
  document.querySelectorAll("#lead-namecar .passenger").forEach((label) => {
    // style.display, because .passenger's display:flex overrides `hidden`
    label.style.display = Number(label.dataset.seat) < count ? "" : "none";
  });
}

function addLeadRidersPicker(editor) {
  const wrapper = document.createElement("label");
  wrapper.textContent = "Riders on lead car";
  const picker = document.createElement("select");
  picker.id = "lead-riders";
  for (let count = 1; count <= SEAT_COUNT; count++) {
    picker.add(new Option(String(count), String(count)));
  }
  picker.value = String(SEAT_COUNT);
  picker.addEventListener("change", async () => {
    const body = new URLSearchParams({ count: picker.value });
    const response = await fetch("/lead-riders", { method: "POST", body });
    if (!response.ok) {
      alert("saving lead riders failed: " + (await response.text()));
      return;
    }
    showLeadRiders(Number(picker.value));
  });
  wrapper.appendChild(picker);
  editor.appendChild(wrapper);
}

function makeDraggable(media, car, label, seat) {
  label.addEventListener("pointerdown", (event) => {
    label.setPointerCapture(event.pointerId);
    event.preventDefault();
  });
  label.addEventListener("pointermove", (event) => {
    if (!label.hasPointerCapture(event.pointerId)) return;
    const carBox = car.getBoundingClientRect();
    const xPercent = ((event.clientX - carBox.left) / carBox.width) * 100;
    const yPercent = ((event.clientY - carBox.top) / carBox.height) * 100;
    nameLayouts[media].seats[seat] = {
      x: clampPercent(xPercent, NAME_LIMITS.xMin, NAME_LIMITS.xMax),
      y: clampPercent(yPercent, NAME_LIMITS.yMin, NAME_LIMITS.yMax),
    };
    renderNameEditor(media);
  });
  label.addEventListener("pointerup", (event) => {
    label.releasePointerCapture(event.pointerId);
    postNameLayout(media);
  });
}

function clampPercent(value, low, high) {
  return Math.round(Math.min(high, Math.max(low, value)));
}

function renderNameEditor(media) {
  const layout = nameLayouts[media];
  const car = document.getElementById(media + "-namecar");
  car.querySelectorAll(".passenger").forEach((label) => {
    const seat = layout.seats[Number(label.dataset.seat)];
    const fontSize = layout.fontSize * EDITOR_SCALE;
    const nameHalfHeight = (fontSize * NAME_LINE_HEIGHT) / 2 + NAME_PADDING_Y_PX * EDITOR_SCALE;
    label.style.left = seat.x + "%";
    label.style.top = seat.y + "%";
    label.style.transform = `translate(-50%, ${-nameHalfHeight}px)`;
    label.querySelector(".name").style.fontSize = fontSize + "px";
    label.querySelector(".emote").style.height = layout.emoteSize * EDITOR_SCALE + "px";
  });
  document.getElementById(media + "-namesize").value = layout.fontSize;
  document.getElementById(media + "-namesize-out").textContent = layout.fontSize;
  document.getElementById(media + "-emotesize").value = layout.emoteSize;
  document.getElementById(media + "-emotesize-out").textContent = layout.emoteSize;
}

async function postNameLayout(media) {
  const response = await fetch("/name-layout/" + media, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(nameLayouts[media]),
  });
  if (!response.ok) {
    alert("saving name positions failed: " + (await response.text()));
  }
}

// Called by setup.js after an upload ("/media/…?t=…") or removal ("").
function setNameEditorImage(media, url) {
  const car = document.getElementById(media + "-namecar");
  car.style.backgroundImage = url ? `url("${url}")` : "";
}

function applyStoredNameLayout(media, stored) {
  if (!stored || !Array.isArray(stored.seats) || stored.seats.length < SEAT_COUNT) return;
  nameLayouts[media] = { fontSize: stored.fontSize, emoteSize: stored.emoteSize, seats: stored.seats.slice(0, SEAT_COUNT) };
  renderNameEditor(media);
}

fetch("/overlay-config")
  .then((response) => {
    if (!response.ok) throw new Error("HTTP " + response.status);
    return response.json();
  })
  .then((stored) => {
    applyStoredNameLayout("lead", stored.leadNames);
    document.getElementById("lead-riders").value = String(stored.leadRiders);
    showLeadRiders(stored.leadRiders);
    (stored.bodies || []).forEach((body, index) => applyStoredNameLayout("body" + (index + 1), body.names));
  })
  .catch((error) => console.error("could not load name positions:", error));
