const DOCKED_CLASS = "docked";
const DEFAULT_NAME_FONT_SIZE = 18;
const DEFAULT_EMOTE_SIZE = 32;
// Each passenger starts its bounce this much later than the one before, so
// neighbouring names sit at different heights.
const BOUNCE_STAGGER_SECONDS = 0.6;
// Must match .car .passenger .name in overlay.css.
const NAME_LINE_HEIGHT = 1.25;
const NAME_PADDING_Y_PX = 2;
const IDLE_MOTION_CLASS = "idle-motion";
// Each car starts its wobble this much later than the car in front of it, so
// the chain ripples instead of moving as one rigid block.
const WOBBLE_STAGGER_SECONDS = 0.35;
const trainContainer = document.getElementById("traincontainer");
const testingBanner = document.getElementById("testingbanner");

// How many body cars are currently in the DOM. The server sends the full
// desired state on every change; we only add/remove the difference so
// existing cars keep their slide-in animation and don't replay it.
let renderedBodyCars = 0;

const events = new EventSource("/events");
events.onmessage = (event) => {
  let state;
  try {
    state = JSON.parse(event.data);
  } catch (error) {
    return;
  }
  render(state);
};

let clearTimer = null;

function render(state) {
  ensureLeadCar(state.leadImage, state.leadOffsetY || 0, state.leadPassengers || [], state.leadNames);
  trainContainer.classList.toggle(IDLE_MOTION_CLASS, Boolean(state.idleMotion));

  if (state.running) {
    testingBanner.hidden = !state.testing;
    clearTimeout(clearTimer);
    // Change the car count with animation OFF, so a width change doesn't slide
    // the chain sideways; then enable animation and dock it so it drives in
    // from the left.
    trainContainer.classList.remove("animate", "departing");
    reconcileBodyCars(state.carCount || 0, state.bodies || [], state.bodyPassengers || []);
    void trainContainer.offsetWidth; // flush layout before re-enabling transitions
    trainContainer.classList.add("shown", "animate", DOCKED_CLASS);
  } else if (trainContainer.classList.contains(DOCKED_CLASS)) {
    // Was docked: pull away forward (off the right), then hide and drop every
    // body car so the next arrival starts clean from the left.
    trainContainer.classList.add("animate", "departing");
    trainContainer.classList.remove(DOCKED_CLASS);
    clearTimeout(clearTimer);
    clearTimer = setTimeout(finishExit, departTransitionMs() + 100);
  } else {
    // Idle (e.g. page load before any start): make sure nothing shows.
    clearTimeout(clearTimer);
    finishExit();
  }
}

// The departure duration lives in overlay.css; read it back so the two never
// drift.
function departTransitionMs() {
  const raw = getComputedStyle(trainContainer).transitionDuration;
  return (parseFloat(raw) || 6) * 1000;
}

function finishExit() {
  testingBanner.hidden = true;
  trainContainer.querySelectorAll(".car.body").forEach((car) => car.remove());
  renderedBodyCars = 0;
  // Hide again and drop the animation/position classes so a later width change
  // doesn't animate and the next arrival starts from the parked-left position.
  trainContainer.classList.remove("animate", "shown", DOCKED_CLASS, "departing");
}

function ensureLeadCar(leadSlot, offsetY, passengers, nameLayout) {
  let lead = trainContainer.querySelector(".car.lead");
  if (!lead) {
    lead = createCar("car lead");
    // row-reverse: the first child sits at the right edge (front of the chain)
    trainContainer.prepend(lead);
  }
  lead.style.marginTop = offsetY + "px";
  setCarImage(lead, leadSlot ? "/media/lead" : "");
  setPassengers(lead, passengers, nameLayout);
}

function createCar(className) {
  const car = document.createElement("div");
  car.className = className;
  const names = document.createElement("div");
  names.className = "names";
  car.appendChild(names);
  return car;
}

// Passenger i sits at seat i of the slot's name layout (placed on the setup
// page): x/y are percent of the car box, the name is centered on that point
// and the passenger's last chat emote hangs below it.
// passengers: [{ name, emoteUrl }]
function setPassengers(car, passengers, nameLayout) {
  const seats = (nameLayout && nameLayout.seats) || [];
  const fontSize = (nameLayout && nameLayout.fontSize) || DEFAULT_NAME_FONT_SIZE;
  const emoteSize = (nameLayout && nameLayout.emoteSize) || DEFAULT_EMOTE_SIZE;
  const labels = [];
  passengers.forEach((passenger, index) => {
    const seat = seats[index];
    if (!seat) return;
    const label = createPassengerLabel(passenger, fontSize, emoteSize);
    label.style.animationDelay = -index * BOUNCE_STAGGER_SECONDS + "s";
    label.style.left = seat.x + "%";
    label.style.top = seat.y + "%";
    labels.push(label);
  });
  car.querySelector(".names").replaceChildren(...labels);
}

// textContent (not innerHTML) because names come from Twitch users; the
// emote URL is built by the server from a validated emote ID.
function createPassengerLabel(passenger, fontSize, emoteSize) {
  const label = document.createElement("div");
  label.className = "passenger";
  const nameHalfHeight = (fontSize * NAME_LINE_HEIGHT) / 2 + NAME_PADDING_Y_PX;
  label.style.transform = `translate(-50%, ${-nameHalfHeight}px)`;

  const name = document.createElement("div");
  name.className = "name";
  name.textContent = passenger.name;
  name.style.fontSize = fontSize + "px";
  label.appendChild(name);

  if (passenger.emoteUrl) {
    const emote = document.createElement("img");
    emote.className = "emote";
    emote.alt = "";
    emote.src = passenger.emoteUrl;
    emote.style.height = emoteSize + "px";
    emote.addEventListener("error", () => emote.remove());
    label.appendChild(emote);
  }
  return label;
}

// bodies: [{ slot, hasImage, gapX, offsetY }], one per configured body slot
// (always the full pool, whether or not it has an image).
// bodyPassengers: [["name", ...], ...], index = body car index.
function reconcileBodyCars(wantCount, bodies, bodyPassengers) {
  while (renderedBodyCars < wantCount) {
    const car = createCar("car body");
    trainContainer.appendChild(car);
    renderedBodyCars++;
  }
  while (renderedBodyCars > wantCount) {
    const last = trainContainer.querySelector(".car.body:last-child");
    if (!last) break;
    last.remove();
    renderedBodyCars--;
  }

  // Cycle the pool: car i uses bodies[i % pool size], and takes that slot's
  // own gap + vertical offset.
  trainContainer.querySelectorAll(".car.body").forEach((car, index) => {
    const body = bodies.length ? bodies[index % bodies.length] : null;
    car.style.marginRight = (body ? body.gapX : 10) + "px";
    car.style.marginTop = (body ? body.offsetY : 0) + "px";
    // index + 1: the lead car is position 0 in the wobble ripple
    car.style.setProperty("--wobble-delay", -(index + 1) * WOBBLE_STAGGER_SECONDS + "s");
    setCarImage(car, body && body.hasImage ? "/media/" + body.slot : "");
    setPassengers(car, bodyPassengers[index] || [], body ? body.names : null);
  });
}

function setCarImage(car, url) {
  car.style.backgroundImage = url ? `url("${url}")` : "";
  // .no-image shows the fallback rectangle only for an empty slot; a car with
  // an image stays transparent so no colour surrounds it.
  car.classList.toggle("no-image", !url);
}
