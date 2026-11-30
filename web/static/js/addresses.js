"use strict";

const list = document.getElementById("address-list");
const empty = document.getElementById("address-empty");
const form = document.getElementById("address-form");
const formError = document.getElementById("form-error");
const errorBox = document.getElementById("address-error");
const saveButton = document.getElementById("save-address");
const cancelButton = document.getElementById("cancel-edit");
const locateButton = document.getElementById("locate-me");
const geoStatus = document.getElementById("geo-status");
const geoPreview = document.getElementById("geo-preview");
const geoPreviewCoords = document.getElementById("geo-preview-coords");
const geoPreviewLink = document.getElementById("geo-preview-link");
const geoConfirmWrap = document.getElementById("geo-confirm-wrap");
const geoConfirm = document.getElementById("geo-confirm");
const clearCoordsBtn = document.getElementById("clear-coords");
let addresses = [];
let editingID = null;
let locateRequestID = 0;
let requiresGeoConfirm = false;

function updateCoordPreview(latVal, lngVal, needsConfirm = false) {
  if (!geoPreview) return;
  const latStr = String(latVal ?? "").trim();
  const lngStr = String(lngVal ?? "").trim();
  const lat = Number(latStr);
  const lng = Number(lngStr);
  if (latStr !== "" && lngStr !== "" && Number.isFinite(lat) && Number.isFinite(lng)) {
    if (geoPreviewCoords) geoPreviewCoords.textContent = `GPS pin: ${lat.toFixed(5)}, ${lng.toFixed(5)}`;
    if (geoPreviewLink) geoPreviewLink.href = `https://www.google.com/maps/search/?api=1&query=${encodeURIComponent(lat + "," + lng)}`;
    if (geoConfirmWrap) geoConfirmWrap.hidden = !needsConfirm;
    if (geoConfirm && !needsConfirm) geoConfirm.checked = false;
    requiresGeoConfirm = needsConfirm;
    geoPreview.hidden = false;
  } else {
    geoPreview.hidden = true;
    if (geoConfirmWrap) geoConfirmWrap.hidden = true;
    if (geoConfirm) geoConfirm.checked = false;
    requiresGeoConfirm = false;
  }
}

function showError(target, message) {
  target.textContent = message;
  target.hidden = false;
}

function showGeoStatus(message, isError = false) {
  if (!geoStatus) return;
  geoStatus.textContent = message;
  geoStatus.className = isError ? "mt-2 text-xs text-amber-800" : "mt-2 text-xs text-emerald-800 font-medium";
  geoStatus.hidden = false;
}

async function request(path, options = {}) {
  const response = await fetch(path, { credentials: "same-origin", cache: "no-store", ...options });
  const body = response.status === 204 ? {} : await response.json();
  if (response.status === 401) {
    window.location.replace("/login");
    throw new Error("Please log in to manage your addresses.");
  }
  if (!response.ok) throw new Error(body.error || "Address request could not be completed.");
  return body;
}

function addressCard(address) {
  const card = document.createElement("article");
  card.className = "rounded-2xl border border-stone-200 bg-white p-5 shadow-sm";
  const label = document.createElement("p");
  label.className = "text-xs font-bold uppercase tracking-[0.13em] text-emerald-700";
  label.textContent = address.label || "Address";
  const line = document.createElement("p");
  line.className = "mt-3 font-semibold text-stone-900";
  line.textContent = address.address_line;
  const city = document.createElement("p");
  city.className = "mt-1 text-sm text-stone-600";
  city.textContent = address.city;

  card.append(label, line, city);

  const hasCoords = address.latitude !== null && address.latitude !== undefined && address.longitude !== null && address.longitude !== undefined && String(address.latitude).trim() !== "" && String(address.longitude).trim() !== "";
  if (hasCoords) {
    const latNum = Number(address.latitude);
    const lngNum = Number(address.longitude);
    const coordsBadge = document.createElement("p");
    coordsBadge.className = "mt-2 inline-flex items-center gap-1 rounded-full border border-emerald-200 bg-emerald-50 px-2.5 py-0.5 text-xs font-medium text-emerald-800";
    coordsBadge.textContent = `📍 ${latNum.toFixed(5)}, ${lngNum.toFixed(5)}`;
    card.append(coordsBadge);
  }

  const actions = document.createElement("div");
  actions.className = "mt-5 flex flex-wrap items-center gap-4";
  const edit = document.createElement("button");
  edit.type = "button";
  edit.className = "text-sm font-semibold text-emerald-800 hover:underline";
  edit.textContent = "Edit";
  edit.addEventListener("click", () => beginEdit(address));
  const remove = document.createElement("button");
  remove.type = "button";
  remove.className = "text-sm font-semibold text-red-700 hover:underline";
  remove.textContent = "Delete";
  remove.addEventListener("click", () => deleteAddress(address.id));

  const mapLink = document.createElement("a");
  mapLink.className = "text-sm font-semibold text-emerald-800 hover:underline inline-flex items-center gap-1";
  mapLink.target = "_blank";
  mapLink.rel = "noopener noreferrer";
  if (hasCoords) {
    mapLink.href = `https://www.google.com/maps/search/?api=1&query=${encodeURIComponent(address.latitude + "," + address.longitude)}`;
    mapLink.textContent = "View on Map ↗";
  } else {
    mapLink.href = `https://www.google.com/maps/search/?api=1&query=${encodeURIComponent(address.address_line + ", " + address.city)}`;
    mapLink.textContent = "Search on Map ↗";
  }

  actions.append(edit, remove, mapLink);
  card.append(actions);
  return card;
}

function render() {
  list.replaceChildren();
  empty.hidden = addresses.length > 0;
  addresses.forEach((address) => list.append(addressCard(address)));
}

function beginEdit(address) {
  locateRequestID++;
  if (locateButton) locateButton.disabled = false;
  editingID = address.id;
  form.elements.label.value = address.label || "";
  form.elements.address_line.value = address.address_line || "";
  form.elements.city.value = address.city || "";
  form.elements.latitude.value = address.latitude !== null && address.latitude !== undefined ? address.latitude : "";
  form.elements.longitude.value = address.longitude !== null && address.longitude !== undefined ? address.longitude : "";
  updateCoordPreview(form.elements.latitude.value, form.elements.longitude.value, false);
  document.getElementById("form-eyebrow").textContent = "Update delivery details";
  document.getElementById("form-title").textContent = "Edit address";
  saveButton.textContent = "Save changes";
  cancelButton.classList.remove("hidden");
  if (geoStatus) geoStatus.hidden = true;
  form.scrollIntoView({ behavior: "smooth", block: "start" });
}

function resetForm() {
  locateRequestID++;
  if (locateButton) locateButton.disabled = false;
  editingID = null;
  form.reset();
  form.elements.latitude.value = "";
  form.elements.longitude.value = "";
  updateCoordPreview("", "", false);
  document.getElementById("form-eyebrow").textContent = "New delivery address";
  document.getElementById("form-title").textContent = "Add an address";
  saveButton.textContent = "Save address";
  cancelButton.classList.add("hidden");
  formError.hidden = true;
  if (geoStatus) geoStatus.hidden = true;
}

if (locateButton) {
  locateButton.addEventListener("click", () => {
    if (!navigator.geolocation) {
      showGeoStatus("Geolocation is not supported by your browser.", true);
      return;
    }
    const requestId = ++locateRequestID;
    const targetId = editingID;
    showGeoStatus("Detecting current coordinates…");
    locateButton.disabled = true;
    navigator.geolocation.getCurrentPosition(
      (pos) => {
        if (requestId !== locateRequestID || targetId !== editingID) return;
        locateButton.disabled = false;
        if (!Number.isFinite(pos.coords.latitude) || !Number.isFinite(pos.coords.longitude)) {
          showGeoStatus("Detected coordinates were invalid. Please enter them manually or leave them blank.", true);
          return;
        }
        const lat = pos.coords.latitude.toFixed(6);
        const lng = pos.coords.longitude.toFixed(6);
        form.elements.latitude.value = lat;
        form.elements.longitude.value = lng;
        if (geoConfirm) geoConfirm.checked = false;
        updateCoordPreview(lat, lng, true);
        showGeoStatus("Location detected. Verify on the map and confirm below before saving.");
      },
      (err) => {
        if (requestId !== locateRequestID || targetId !== editingID) return;
        locateButton.disabled = false;
        let msg = "Could not retrieve location.";
        if (err.code === 1) msg = "Location permission denied.";
        else if (err.code === 2) msg = "Location information is unavailable.";
        else if (err.code === 3) msg = "Location request timed out.";
        showGeoStatus(msg + " You can enter coordinates manually or leave them blank.", true);
      },
      { enableHighAccuracy: true, timeout: 10000, maximumAge: 60000 }
    );
  });
}

async function loadAddresses() {
  try {
    const body = await request("/api/customer/addresses", { headers: { Accept: "application/json" } });
    addresses = body.addresses || [];
    render();
  } catch (error) {
    showError(errorBox, error.message);
  }
}

async function deleteAddress(id) {
  if (!window.confirm("Delete this saved address?")) return;
  errorBox.hidden = true;
  try {
    await request(`/api/customer/addresses/${encodeURIComponent(id)}`, { method: "DELETE", headers: { Accept: "application/json" } });
    addresses = addresses.filter((address) => Number(address.id) !== Number(id));
    render();
  } catch (error) {
    showError(errorBox, error.message);
  }
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  formError.hidden = true;
  saveButton.disabled = true;
  const payload = Object.fromEntries(new FormData(form));
  payload.label = String(payload.label || "").trim() || "Home";
  payload.address_line = String(payload.address_line || "").trim();
  payload.city = String(payload.city || "").trim();

  const latStr = String(payload.latitude || "").trim();
  const lngStr = String(payload.longitude || "").trim();
  if (latStr !== "" || lngStr !== "") {
    if (latStr === "" || lngStr === "") {
      showError(formError, "Provide both latitude and longitude, or leave both empty.");
      saveButton.disabled = false;
      return;
    }
    const lat = Number(latStr);
    const lng = Number(lngStr);
    if (!Number.isFinite(lat) || lat < -90 || lat > 90) {
      showError(formError, "Latitude must be a valid finite number between -90 and 90.");
      saveButton.disabled = false;
      return;
    }
    if (!Number.isFinite(lng) || lng < -180 || lng > 180) {
      showError(formError, "Longitude must be a valid finite number between -180 and 180.");
      saveButton.disabled = false;
      return;
    }
    if (requiresGeoConfirm && geoConfirm && !geoConfirm.checked) {
      showError(formError, "Please confirm that the detected GPS pin matches your delivery destination, or clear the pin.");
      saveButton.disabled = false;
      return;
    }
    payload.latitude = lat;
    payload.longitude = lng;
    payload.clear_coordinates = false;
  } else {
    delete payload.latitude;
    delete payload.longitude;
    if (editingID !== null) {
      payload.clear_coordinates = true;
    }
  }

  const method = editingID === null ? "POST" : "PATCH";
  const url = editingID === null ? "/api/customer/addresses" : `/api/customer/addresses/${encodeURIComponent(editingID)}`;
  try {
    const body = await request(url, { method, headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify(payload) });
    if (editingID === null) addresses.push(body.address);
    else addresses = addresses.map((address) => Number(address.id) === Number(editingID) ? body.address : address);
    render();
    resetForm();
  } catch (error) {
    showError(formError, error.message);
  } finally {
    saveButton.disabled = false;
  }
});

if (clearCoordsBtn) {
  clearCoordsBtn.addEventListener("click", () => {
    form.elements.latitude.value = "";
    form.elements.longitude.value = "";
    updateCoordPreview("", "", false);
    if (geoStatus) geoStatus.hidden = true;
  });
}

if (form.elements.latitude && form.elements.longitude) {
  const syncManualPreview = () => updateCoordPreview(form.elements.latitude.value, form.elements.longitude.value, false);
  form.elements.latitude.addEventListener("input", syncManualPreview);
  form.elements.longitude.addEventListener("input", syncManualPreview);
}

cancelButton.addEventListener("click", resetForm);
loadAddresses();
