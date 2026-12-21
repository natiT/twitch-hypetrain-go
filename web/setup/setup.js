// Must match config.MaxBodyImages. Every slot gets a tab; the body count
// picker hides the ones not in use.
const MAX_BODY_SLOTS = 10;

// One descriptor per car slot: its /media name, tab label, and sliders.
const slots = [
  {
    media: "lead",
    label: "Lead",
    sliders: [{ field: "leadOffsetY", label: "Vertical offset", min: -200, max: 200, value: 0 }],
  },
];
for (let n = 1; n <= MAX_BODY_SLOTS; n++) {
  slots.push({
    media: "body" + n,
    label: "Body " + n,
    sliders: [
      { field: `body${n}GapX`, label: "Horizontal gap", min: -200, max: 400, value: 10 },
      { field: `body${n}OffsetY`, label: "Vertical offset", min: -200, max: 200, value: 0 },
    ],
  });
}

// ---- build the tab bar + one panel per slot ----
const tabBar = document.querySelector(".tabs");
const panelHost = document.querySelector(".tab-panels");

slots.forEach((slot, index) => {
  const tab = document.createElement("button");
  tab.type = "button";
  tab.textContent = slot.label;
  tab.dataset.target = slot.media;
  tab.classList.toggle("active", index === 0);
  tabBar.appendChild(tab);

  const panel = document.createElement("div");
  panel.className = "panel";
  panel.dataset.panel = slot.media;
  panel.hidden = index !== 0;
  panel.innerHTML = `
    <div class="slot-edit">
      <img id="${slot.media}-thumb" src="/media/${slot.media}" alt=""
           onload="this.style.visibility='visible'" onerror="this.style.visibility='hidden'">
      <div class="fields">
        <input type="file" id="${slot.media}-file" accept="image/*">
        <button type="button" id="${slot.media}-remove" class="secondary outline">Remove image</button>
        ${slot.sliders
          .map(
            (slider) => `
        <label>${slider.label}: <span id="${slider.field}-out">${slider.value}</span> px
          <input type="range" id="${slider.field}" min="${slider.min}" max="${slider.max}" value="${slider.value}"></label>`
          )
          .join("")}
      </div>
    </div>`;
  panelHost.appendChild(panel);
});

function selectTab(tab) {
  tabBar.querySelectorAll("button").forEach((button) => button.classList.toggle("active", button === tab));
  panelHost.querySelectorAll(".panel").forEach((panel) => {
    panel.hidden = panel.dataset.panel !== tab.dataset.target;
  });
}

tabBar.addEventListener("click", (event) => {
  const tab = event.target.closest("button");
  if (!tab) return;
  selectTab(tab);
});

// ---- body count picker ----
const bodyCountPicker = document.getElementById("body-count");
for (let n = 1; n <= MAX_BODY_SLOTS; n++) {
  bodyCountPicker.add(new Option(String(n), String(n)));
}

// Hide the tabs of body slots not in use; if the open tab gets hidden, fall
// back to the lead car's tab.
function showBodyTabs(count) {
  bodyCountPicker.value = String(count);
  tabBar.querySelectorAll("button").forEach((tab, index) => {
    tab.hidden = index > count; // index 0 is the lead tab
  });
  const active = tabBar.querySelector("button.active");
  if (!active || active.hidden) {
    selectTab(tabBar.querySelector("button"));
  }
}

bodyCountPicker.addEventListener("change", async () => {
  const body = new URLSearchParams({ count: bodyCountPicker.value });
  const response = await fetch("/body-count", { method: "POST", body });
  if (!response.ok) {
    alert("saving body count failed: " + (await response.text()));
    return;
  }
  showBodyTabs(Number(bodyCountPicker.value));
});

// ---- idle motion toggle ----
const idleMotionToggle = document.getElementById("idle-motion");
idleMotionToggle.addEventListener("change", async () => {
  const body = new URLSearchParams({ enabled: String(idleMotionToggle.checked) });
  const response = await fetch("/idle-motion", { method: "POST", body });
  if (!response.ok) {
    idleMotionToggle.checked = !idleMotionToggle.checked;
    alert("saving idle motion failed: " + (await response.text()));
  }
});

// ---- trigger buttons ----
const buttonActions = {
  starthypetrain: "start",
  addTrain: "add",
  endhypetrain: "end",
};
for (const [buttonId, action] of Object.entries(buttonActions)) {
  document.getElementById(buttonId).addEventListener("click", () => {
    fetch("/trigger/" + action, { method: "POST" });
  });
}

// ---- image uploads ----
for (const slot of slots) {
  const inputEl = document.getElementById(slot.media + "-file");
  const thumbEl = document.getElementById(slot.media + "-thumb");
  const removeEl = document.getElementById(slot.media + "-remove");

  inputEl.addEventListener("change", async () => {
    const file = inputEl.files[0];
    if (!file) return;

    const body = new FormData();
    body.append("file", file);
    const response = await fetch("/upload/" + slot.media, { method: "POST", body });

    if (response.ok) {
      const freshUrl = "/media/" + slot.media + "?t=" + Date.now();
      thumbEl.src = freshUrl;
      setNameEditorImage(slot.media, freshUrl);
    } else {
      alert("upload failed: " + (await response.text()));
    }
  });

  removeEl.addEventListener("click", async () => {
    const response = await fetch("/media/" + slot.media, { method: "DELETE" });
    if (response.ok) {
      thumbEl.removeAttribute("src");
      thumbEl.style.visibility = "hidden";
      inputEl.value = "";
      setNameEditorImage(slot.media, "");
    } else {
      alert("delete failed: " + (await response.text()));
    }
  });
}

// ---- spacing sliders ----
// Every slider posts the full set of fields; the server clamps and persists,
// the overlay + preview iframe update via the state broadcast. POST is
// throttled during a drag and always fires once more on release.
const spacing = slots
  .flatMap((slot) => slot.sliders)
  .map((slider) => ({
    field: slider.field,
    slider: document.getElementById(slider.field),
    out: document.getElementById(slider.field + "-out"),
  }));

let lastSpacingPost = 0;

function postSpacing() {
  lastSpacingPost = performance.now();
  const body = new URLSearchParams();
  for (const entry of spacing) {
    body.append(entry.field, entry.slider.value);
  }
  fetch("/overlay-config", { method: "POST", body });
}

for (const entry of spacing) {
  entry.slider.addEventListener("input", () => {
    entry.out.textContent = entry.slider.value;
    if (performance.now() - lastSpacingPost >= 50) postSpacing();
  });
  entry.slider.addEventListener("change", postSpacing);
}

function setSlider(field, value) {
  const entry = spacing.find((candidate) => candidate.field === field);
  if (!entry || typeof value !== "number") return;
  entry.slider.value = value;
  entry.out.textContent = value;
}

// Restore stored slider positions on load.
fetch("/overlay-config")
  .then((response) => response.json())
  .then((stored) => {
    showBodyTabs(stored.bodyCount);
    idleMotionToggle.checked = Boolean(stored.idleMotion);
    setSlider("leadOffsetY", stored.leadOffsetY);
    (stored.bodies || []).forEach((bodySlot, index) => {
      setSlider(`body${index + 1}GapX`, bodySlot.gapX);
      setSlider(`body${index + 1}OffsetY`, bodySlot.offsetY);
    });
  })
  .catch((error) => console.error("could not load overlay config:", error));

// ---- Twitch authorization (Device Code Flow) ----
const twitchStatusText = document.getElementById("twitch-status");
const twitchAuthorizeButton = document.getElementById("twitch-authorize");
const twitchLogoutButton = document.getElementById("twitch-logout");
const twitchDeviceBox = document.getElementById("twitch-device");
const twitchUserCode = document.getElementById("twitch-user-code");
const twitchVerificationLink = document.getElementById("twitch-verification-link");

const TWITCH_STATUS_LABELS = {
  disabled: "Save your Twitch client ID in step 1 first.",
  unauthenticated: "Not connected to Twitch.",
  connecting: "Connecting to Twitch…",
  connected: "Connected. Listening for hype train events.",
  error: "Twitch connection problem.",
};

function renderTwitchStatus(status) {
  const baseLabel = TWITCH_STATUS_LABELS[status.state] || status.state;
  let detail = "";
  if (status.state === "connected" && status.login) {
    detail = ` (as ${status.login})`;
  } else if (status.detail) {
    detail = ` – ${status.detail}`;
  }
  twitchStatusText.textContent = baseLabel + detail;

  const configured = status.state !== "disabled";
  twitchAuthorizeButton.hidden = !configured || status.state === "connected";
  twitchLogoutButton.hidden = status.state !== "connected";
  if (status.state === "connected" || status.state === "unauthenticated") {
    twitchDeviceBox.hidden = true;
  }
}

async function refreshTwitchStatus() {
  try {
    const response = await fetch("/twitch/auth/status");
    if (response.ok) {
      renderTwitchStatus(await response.json());
    }
  } catch {
    // leave the last rendered status in place until the next poll
  }
}

twitchAuthorizeButton.addEventListener("click", async () => {
  twitchAuthorizeButton.setAttribute("aria-busy", "true");
  try {
    const response = await fetch("/twitch/auth/start", { method: "POST" });
    if (!response.ok) {
      twitchStatusText.textContent = "Could not start Twitch authorization: " + (await response.text());
      return;
    }
    const prompt = await response.json();
    twitchUserCode.textContent = prompt.user_code;
    twitchVerificationLink.href = prompt.verification_uri;
    twitchVerificationLink.textContent = prompt.verification_uri;
    twitchDeviceBox.hidden = false;
  } finally {
    twitchAuthorizeButton.removeAttribute("aria-busy");
  }
});

twitchLogoutButton.addEventListener("click", async () => {
  await fetch("/twitch/auth/logout", { method: "POST" });
  refreshTwitchStatus();
});

// ---- Twitch client ID (required, step 1) ----
const clientIdForm = document.getElementById("twitch-client-id-form");
const clientIdInput = document.getElementById("twitch-client-id");
const clientIdHint = document.getElementById("twitch-client-id-hint");

function renderClientIdHint(info) {
  clientIdHint.textContent = info.clientId
    ? "Client ID saved. Continue with step 2."
    : "No client ID saved yet. The Twitch connection stays off until you save one.";
}

async function loadClientId() {
  try {
    const response = await fetch("/twitch/client-id");
    if (!response.ok) throw new Error("HTTP " + response.status);
    const info = await response.json();
    clientIdInput.value = info.clientId;
    renderClientIdHint(info);
  } catch (error) {
    console.error("could not load Twitch client ID:", error);
  }
}

clientIdForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const body = new URLSearchParams({ clientId: clientIdInput.value.trim() });
  const response = await fetch("/twitch/client-id", { method: "POST", body });
  if (!response.ok) {
    alert("saving client ID failed: " + (await response.text()));
    return;
  }
  twitchDeviceBox.hidden = true;
  await loadClientId();
  refreshTwitchStatus();
});

loadClientId();
refreshTwitchStatus();
setInterval(refreshTwitchStatus, 3000);

// ---- overlay link ----
const OVERLAY_PATH = "/overlay/overlay.html";
const COPY_FEEDBACK_MS = 1500;
const overlayUrlInput = document.getElementById("overlay-url");
const overlayCopyButton = document.getElementById("overlay-url-copy");

overlayUrlInput.value = window.location.origin + OVERLAY_PATH;
overlayUrlInput.addEventListener("focus", () => overlayUrlInput.select());

overlayCopyButton.addEventListener("click", async () => {
  try {
    await navigator.clipboard.writeText(overlayUrlInput.value);
    overlayCopyButton.textContent = "Copied!";
  } catch (error) {
    console.error("could not copy overlay URL:", error);
    overlayUrlInput.select();
    overlayCopyButton.textContent = "Press Ctrl+C";
  }
  setTimeout(() => { overlayCopyButton.textContent = "Copy"; }, COPY_FEEDBACK_MS);
});
