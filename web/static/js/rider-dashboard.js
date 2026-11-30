"use strict";

// DOM references
const errorBanner = document.getElementById("error-banner");
const successBanner = document.getElementById("success-banner");
const welcomeHeading = document.getElementById("welcome");
const riderStatusLine = document.getElementById("rider-status-line");
const activeList = document.getElementById("active-list");
const activeBadge = document.getElementById("active-badge");
const deliveriesList = document.getElementById("deliveries-list");
const searchInput = document.getElementById("search-input");
const filterTabs = document.querySelectorAll(".filter-tab");
const refreshBtn = document.getElementById("refresh-button");
const logoutBtn = document.getElementById("logout");

// Metric cards
const statAssigned = document.getElementById("stat-assigned");
const statPickedUp = document.getElementById("stat-picked-up");
const statDelivered = document.getElementById("stat-delivered");
const statTotal = document.getElementById("stat-total");

// Modal elements
const detailsModal = document.getElementById("details-modal");
const modalClose = document.getElementById("modal-close");
const modalTitle = document.getElementById("modal-title");
const modalPickup = document.getElementById("modal-pickup");
const modalPickupMap = document.getElementById("modal-pickup-map");
const modalDropoff = document.getElementById("modal-dropoff");
const modalDropoffMap = document.getElementById("modal-dropoff-map");
const modalPhone = document.getElementById("modal-phone");
const modalPhoneLink = document.getElementById("modal-phone-link");
const modalStatus = document.getElementById("modal-status");
const modalDate = document.getElementById("modal-date");
const modalActions = document.getElementById("modal-actions");
const stepAssigned = document.getElementById("step-assigned");
const stepPickedUp = document.getElementById("step-picked-up");
const stepDelivered = document.getElementById("step-delivered");

const issueModal = document.getElementById("issue-modal");
const issueModalDescription = document.getElementById("issue-modal-description");
const issueCancel = document.getElementById("issue-cancel");
const issueConfirm = document.getElementById("issue-confirm");
const paginationStatus = document.getElementById("pagination-status");

let allDeliveries = [];
let activeDeliveriesList = [];
let serverStats = null;
let currentFilter = "all";
let currentSearch = "";
let pendingIssueDeliveryId = null;
let currentOffset = 0;
let hasMore = false;
const pageSize = 100;
const inFlightUpdates = new Set();
let lastFocusedElement = null;
let searchTimer = null;

function showError(msg) {
  if (!errorBanner) return;
  errorBanner.textContent = msg;
  errorBanner.hidden = false;
  if (successBanner) successBanner.hidden = true;
}

function showSuccess(msg) {
  if (!successBanner) return;
  successBanner.textContent = msg;
  successBanner.hidden = false;
  if (errorBanner) errorBanner.hidden = true;
  setTimeout(() => {
    if (successBanner && successBanner.textContent === msg) {
      successBanner.hidden = true;
    }
  }, 5000);
}

function clearAlerts() {
  if (errorBanner) errorBanner.hidden = true;
  if (successBanner) successBanner.hidden = true;
}

async function api(path, options = {}) {
  const method = options.method || "GET";
  const headers = { Accept: "application/json", ...(options.headers || {}) };
  if (options.body && typeof options.body === "object" && !(options.body instanceof FormData)) {
    headers["Content-Type"] = "application/json";
    options.body = JSON.stringify(options.body);
  }
  const res = await fetch(path, {
    method,
    credentials: "same-origin",
    cache: "no-store",
    headers,
    body: options.body,
  });

  if (res.status === 401) {
    window.location.replace("/login");
    throw new Error("Session expired. Please log in.");
  }

  const data = res.status === 204 ? {} : await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(data.error || `Request failed with status ${res.status}`);
  }
  return data;
}

function createBadge(status) {
  const badge = document.createElement("span");
  badge.className = "rounded-full px-3 py-1 text-xs font-bold capitalize ";
  switch (status) {
    case "assigned":
      badge.className += "bg-orange-50 text-orange-800 border border-orange-200";
      badge.textContent = "Ready for Pickup";
      break;
    case "picked_up":
      badge.className += "bg-emerald-100 text-emerald-900 border border-emerald-300";
      badge.textContent = "In Transit";
      break;
    case "delivered":
      badge.className += "bg-emerald-50 text-emerald-800";
      badge.textContent = "Delivered";
      break;
    case "failed":
      badge.className += "bg-red-50 text-red-800";
      badge.textContent = "Failed";
      break;
    case "cancelled":
      badge.className += "bg-stone-200 text-stone-700";
      badge.textContent = "Cancelled";
      break;
    default:
      badge.className += "bg-stone-100 text-stone-700";
      badge.textContent = String(status || "Pending").replaceAll("_", " ");
  }
  return badge;
}

function mapUrl(address) {
  return `https://www.google.com/maps/search/?api=1&query=${encodeURIComponent(address || "")}`;
}

function renderActiveCard(delivery) {
  const card = document.createElement("article");
  card.className = "rounded-2xl border-2 border-emerald-600/30 bg-emerald-50/20 p-5 shadow-sm transition hover:border-emerald-600/60";

  // Header row
  const top = document.createElement("div");
  top.className = "flex flex-wrap items-center justify-between gap-3 border-b border-stone-200/60 pb-3";

  const titleGroup = document.createElement("div");
  const title = document.createElement("h3");
  title.className = "font-bold text-stone-900";
  title.textContent = `Delivery #${delivery.id} · Order #${delivery.order_id}`;
  const date = document.createElement("p");
  date.className = "mt-0.5 text-xs text-stone-500";
  date.textContent = delivery.created_at ? `Assigned on ${new Date(delivery.created_at).toLocaleString()}` : "";
  titleGroup.append(title, date);

  top.append(titleGroup, createBadge(delivery.status));
  card.append(top);

  // Address info
  const details = document.createElement("div");
  details.className = "mt-4 grid gap-3 sm:grid-cols-2 text-sm";

  const pickupCol = document.createElement("div");
  pickupCol.className = "rounded-xl bg-white p-3 border border-stone-200";
  const pickupLabel = document.createElement("p");
  pickupLabel.className = "text-xs font-bold uppercase tracking-wider text-stone-500";
  pickupLabel.textContent = "Pickup Location (Vendor)";
  const pickupText = document.createElement("p");
  pickupText.className = "mt-1 font-medium text-stone-900";
  pickupText.textContent = delivery.pickup_address || "Shop address";
  const pickupLink = document.createElement("a");
  pickupLink.href = mapUrl(delivery.pickup_address);
  pickupLink.target = "_blank";
  pickupLink.rel = "noopener noreferrer";
  pickupLink.className = "mt-2 inline-block text-xs font-semibold text-emerald-800 hover:underline";
  pickupLink.textContent = "Map Directions ↗";
  pickupCol.append(pickupLabel, pickupText, pickupLink);

  const dropoffCol = document.createElement("div");
  dropoffCol.className = "rounded-xl bg-white p-3 border border-stone-200";
  const dropoffLabel = document.createElement("p");
  dropoffLabel.className = "text-xs font-bold uppercase tracking-wider text-stone-500";
  dropoffLabel.textContent = "Dropoff Address (Customer)";
  const dropoffText = document.createElement("p");
  dropoffText.className = "mt-1 font-medium text-stone-900";
  dropoffText.textContent = delivery.delivery_address || "Customer address";
  const dropoffLink = document.createElement("a");
  dropoffLink.href = mapUrl(delivery.delivery_address);
  dropoffLink.target = "_blank";
  dropoffLink.rel = "noopener noreferrer";
  dropoffLink.className = "mt-2 inline-block text-xs font-semibold text-emerald-800 hover:underline";
  dropoffLink.textContent = "Map Directions ↗";
  dropoffCol.append(dropoffLabel, dropoffText, dropoffLink);

  details.append(pickupCol, dropoffCol);
  card.append(details);

  // Customer contact phone
  if (delivery.phone) {
    const phoneRow = document.createElement("div");
    phoneRow.className = "mt-3 flex items-center justify-between rounded-xl bg-stone-100 px-3 py-2 text-sm";
    const phoneLabel = document.createElement("span");
    phoneLabel.className = "text-xs font-semibold text-stone-600";
    phoneLabel.textContent = "Customer Contact:";
    const phoneLink = document.createElement("a");
    phoneLink.href = `tel:${encodeURIComponent(delivery.phone)}`;
    phoneLink.className = "font-bold text-emerald-800 hover:underline";
    phoneLink.textContent = `📞 ${delivery.phone}`;
    phoneRow.append(phoneLabel, phoneLink);
    card.append(phoneRow);
  }

  // Action Buttons
  const actions = document.createElement("div");
  actions.className = "mt-4 flex flex-wrap items-center justify-end gap-2 border-t border-stone-200/60 pt-3";

  const detailsBtn = document.createElement("button");
  detailsBtn.className = "rounded-full border border-stone-300 bg-white px-4 py-2 text-xs font-semibold text-stone-700 hover:bg-stone-50";
  detailsBtn.textContent = "View Details";
  detailsBtn.addEventListener("click", () => openDetails(delivery));
  actions.append(detailsBtn);

  if (delivery.status === "assigned") {
    const pickupActionBtn = document.createElement("button");
    pickupActionBtn.className = "rounded-full bg-emerald-800 px-4 py-2 text-xs font-bold text-white hover:bg-emerald-900";
    pickupActionBtn.textContent = "Confirm Gas Pickup";
    pickupActionBtn.addEventListener("click", () => handleStatusChange(delivery.id, "picked_up", pickupActionBtn));

    const issueActionBtn = document.createElement("button");
    issueActionBtn.className = "rounded-full border border-red-200 bg-red-50 px-3 py-2 text-xs font-semibold text-red-700 hover:bg-red-100";
    issueActionBtn.textContent = "Report Issue";
    issueActionBtn.addEventListener("click", () => promptIssue(delivery.id));

    actions.append(issueActionBtn, pickupActionBtn);
  } else if (delivery.status === "picked_up") {
    const deliveredActionBtn = document.createElement("button");
    deliveredActionBtn.className = "rounded-full bg-emerald-800 px-4 py-2 text-xs font-bold text-white hover:bg-emerald-900";
    deliveredActionBtn.textContent = "Confirm Gas Delivered";
    deliveredActionBtn.addEventListener("click", () => handleStatusChange(delivery.id, "delivered", deliveredActionBtn));

    const issueActionBtn = document.createElement("button");
    issueActionBtn.className = "rounded-full border border-red-200 bg-red-50 px-3 py-2 text-xs font-semibold text-red-700 hover:bg-red-100";
    issueActionBtn.textContent = "Report Issue";
    issueActionBtn.addEventListener("click", () => promptIssue(delivery.id));

    actions.append(issueActionBtn, deliveredActionBtn);
  }

  card.append(actions);
  return card;
}

function renderDeliveryRow(delivery) {
  const row = document.createElement("div");
  row.className = "rounded-2xl border border-stone-200 bg-white p-4 shadow-sm transition hover:border-emerald-300 sm:p-5";

  const top = document.createElement("div");
  top.className = "flex flex-wrap items-center justify-between gap-3";

  const left = document.createElement("div");
  const title = document.createElement("h3");
  title.className = "font-semibold text-stone-900";
  title.textContent = `Delivery #${delivery.id} · Order #${delivery.order_id}`;

  const date = document.createElement("p");
  date.className = "mt-0.5 text-xs text-stone-500";
  date.textContent = delivery.delivered_at
    ? `Delivered on ${new Date(delivery.delivered_at).toLocaleString()}`
    : delivery.created_at
      ? `Assigned on ${new Date(delivery.created_at).toLocaleString()}`
      : "";
  left.append(title, date);

  top.append(left, createBadge(delivery.status));
  row.append(top);

  const middle = document.createElement("div");
  middle.className = "mt-3 grid gap-2 sm:grid-cols-2 text-xs text-stone-600";
  const pickupP = document.createElement("p");
  pickupP.textContent = `Pickup: ${delivery.pickup_address || "Shop"}`;
  const dropoffP = document.createElement("p");
  dropoffP.textContent = `Deliver to: ${delivery.delivery_address || "Customer address"}`;
  middle.append(pickupP, dropoffP);
  row.append(middle);

  const bottom = document.createElement("div");
  bottom.className = "mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-stone-100 pt-3";

  const phoneSpan = document.createElement("span");
  phoneSpan.className = "text-xs text-stone-500";
  phoneSpan.textContent = delivery.phone ? `Customer: ${delivery.phone}` : "";

  const btnGroup = document.createElement("div");
  btnGroup.className = "flex items-center gap-2";

  const detailsBtn = document.createElement("button");
  detailsBtn.className = "rounded-full border border-stone-300 px-3 py-1.5 text-xs font-semibold hover:bg-stone-50";
  detailsBtn.textContent = "Details";
  detailsBtn.addEventListener("click", () => openDetails(delivery));
  btnGroup.append(detailsBtn);

  if (delivery.status === "assigned") {
    const pickupBtn = document.createElement("button");
    pickupBtn.className = "rounded-full bg-emerald-800 px-3 py-1.5 text-xs font-bold text-white hover:bg-emerald-900";
    pickupBtn.textContent = "Pickup";
    pickupBtn.addEventListener("click", () => handleStatusChange(delivery.id, "picked_up", pickupBtn));
    btnGroup.append(pickupBtn);
  } else if (delivery.status === "picked_up") {
    const deliverBtn = document.createElement("button");
    deliverBtn.className = "rounded-full bg-emerald-800 px-3 py-1.5 text-xs font-bold text-white hover:bg-emerald-900";
    deliverBtn.textContent = "Delivered";
    deliverBtn.addEventListener("click", () => handleStatusChange(delivery.id, "delivered", deliverBtn));
    btnGroup.append(deliverBtn);
  }

  bottom.append(phoneSpan, btnGroup);
  row.append(bottom);
  return row;
}

function updateStats() {
  const assigned = serverStats ? Number(serverStats.assigned_count || 0) : activeDeliveriesList.filter((d) => d.status === "assigned").length;
  const pickedUp = serverStats ? Number(serverStats.picked_up_count || 0) : activeDeliveriesList.filter((d) => d.status === "picked_up").length;
  const delivered = serverStats ? Number(serverStats.delivered_count || 0) : allDeliveries.filter((d) => d.status === "delivered").length;
  const total = serverStats ? Number(serverStats.total_count || 0) : allDeliveries.length;

  if (statAssigned) statAssigned.textContent = String(assigned);
  if (statPickedUp) statPickedUp.textContent = String(pickedUp);
  if (statDelivered) statDelivered.textContent = String(delivered);
  if (statTotal) statTotal.textContent = String(total);

  const activeCount = assigned + pickedUp;
  if (activeBadge) activeBadge.textContent = `${activeCount} active`;
}

function renderUI() {
  updateStats();

  const activeDeliveries = activeDeliveriesList.filter((d) => d.status === "assigned" || d.status === "picked_up");
  if (activeList) {
    activeList.replaceChildren();
    if (activeDeliveries.length === 0) {
      const empty = document.createElement("div");
      empty.className = "rounded-2xl border border-dashed border-stone-200 p-8 text-center";
      const p = document.createElement("p");
      p.className = "font-medium text-stone-700";
      p.textContent = "No active deliveries right now.";
      const sub = document.createElement("p");
      sub.className = "mt-1 text-xs text-stone-500";
      sub.textContent = "When a vendor confirms an order, your new delivery assignments will appear here.";
      empty.append(p, sub);
      activeList.append(empty);
    } else {
      activeDeliveries.forEach((d) => activeList.append(renderActiveCard(d)));
    }
  }

  if (paginationStatus) {
    if (allDeliveries.length > 0) {
      const totalLabel = serverStats && currentFilter === "all" && !currentSearch.trim()
        ? ` of ${Number(serverStats.total_count || allDeliveries.length)}`
        : "";
      paginationStatus.textContent = hasMore
        ? `Showing ${allDeliveries.length}${totalLabel} deliveries (more available)`
        : `Showing ${allDeliveries.length}${totalLabel} deliveries`;
      paginationStatus.hidden = false;
    } else {
      paginationStatus.hidden = true;
    }
  }

  if (deliveriesList) {
    deliveriesList.replaceChildren();
    if (allDeliveries.length === 0) {
      const empty = document.createElement("div");
      empty.className = "py-8 text-center text-sm text-stone-500";
      empty.textContent = currentFilter === "all" && !currentSearch.trim()
        ? "No deliveries assigned to your account yet."
        : "No deliveries match your selected filters.";
      deliveriesList.append(empty);
    } else {
      allDeliveries.forEach((d) => deliveriesList.append(renderDeliveryRow(d)));
      if (hasMore) {
        const loadMoreWrap = document.createElement("div");
        loadMoreWrap.className = "pt-2 text-center";
        const loadMoreBtn = document.createElement("button");
        loadMoreBtn.type = "button";
        loadMoreBtn.className = "w-full rounded-2xl border border-stone-300 bg-white py-3 text-sm font-semibold text-stone-700 hover:bg-stone-50 disabled:opacity-50 disabled:cursor-not-allowed";
        loadMoreBtn.textContent = "Load More Deliveries";
        loadMoreBtn.addEventListener("click", (e) => loadDeliveries(false, e.currentTarget));
        loadMoreWrap.append(loadMoreBtn);
        deliveriesList.append(loadMoreWrap);
      }
    }
  }
}

async function handleStatusChange(deliveryId, newStatus, btn) {
  if (inFlightUpdates.has(deliveryId)) return;
  inFlightUpdates.add(deliveryId);
  clearAlerts();
  const originalText = btn ? btn.textContent : "";
  if (btn) {
    btn.disabled = true;
    btn.textContent = "Updating…";
  }

  try {
    const res = await api(`/api/rider/deliveries/${deliveryId}`, {
      method: "PATCH",
      body: { status: newStatus },
    });

    const updated = res.delivery;
    const updateEntry = (list) => {
      const idx = list.findIndex((d) => d.id === deliveryId);
      if (idx >= 0) {
        list[idx].status = updated.status;
        list[idx].delivered_at = updated.delivered_at;
        list[idx].updated_at = updated.updated_at;
        return list[idx];
      }
      return null;
    };
    const updatedItem = updateEntry(allDeliveries) || updateEntry(activeDeliveriesList);
    updateEntry(activeDeliveriesList);

    showSuccess(`Delivery #${deliveryId} successfully updated to ${newStatus.replaceAll("_", " ")}.`);
    await loadDeliveries(true);

    if (detailsModal && !detailsModal.hidden && modalTitle.textContent.includes(`#${deliveryId}`) && updatedItem) {
      openDetails(updatedItem);
    }
  } catch (err) {
    showError(err.message || "Failed to update delivery status.");
    if (btn) {
      btn.disabled = false;
      btn.textContent = originalText;
    }
  } finally {
    inFlightUpdates.delete(deliveryId);
  }
}

function getFocusableElements(container) {
  if (!container) return [];
  return Array.from(
    container.querySelectorAll('button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])')
  ).filter((el) => !el.hidden && el.offsetParent !== null);
}

function trapFocus(e, modal) {
  if (e.key !== "Tab" || !modal || modal.hidden) return;
  const focusable = getFocusableElements(modal);
  if (focusable.length === 0) return;
  const first = focusable[0];
  const last = focusable[focusable.length - 1];
  if (e.shiftKey && document.activeElement === first) {
    e.preventDefault();
    last.focus();
  } else if (!e.shiftKey && document.activeElement === last) {
    e.preventDefault();
    first.focus();
  }
}

function closeIssueModal() {
  pendingIssueDeliveryId = null;
  if (issueModal) issueModal.hidden = true;
  if (lastFocusedElement && lastFocusedElement.isConnected) {
    lastFocusedElement.focus();
  }
}

function promptIssue(deliveryId) {
  pendingIssueDeliveryId = deliveryId;
  lastFocusedElement = document.activeElement;
  const delivery = activeDeliveriesList.find((d) => d.id === deliveryId) || allDeliveries.find((d) => d.id === deliveryId);
  if (issueModalDescription) {
    if (delivery && delivery.status === "picked_up") {
      issueModalDescription.textContent = "Are you sure you want to mark this delivery as failed? Because the cylinder has already been picked up, reserved inventory will not be released back to stock until reconciled with the vendor. This action cannot be undone.";
    } else {
      issueModalDescription.textContent = "Are you sure you want to mark this delivery as failed? Because pickup has not occurred yet, reserved inventory will be released back to stock. This action cannot be undone.";
    }
  }
  if (issueModal) {
    issueModal.hidden = false;
    if (issueCancel) issueCancel.focus();
  }
}

if (issueCancel) {
  issueCancel.addEventListener("click", closeIssueModal);
}

if (issueConfirm) {
  issueConfirm.addEventListener("click", async () => {
    if (!pendingIssueDeliveryId) return;
    const targetId = pendingIssueDeliveryId;
    pendingIssueDeliveryId = null;
    if (issueModal) issueModal.hidden = true;
    await handleStatusChange(targetId, "failed", issueConfirm);
  });
}

function openDetails(delivery) {
  if (!detailsModal) return;
  if (detailsModal.hidden) {
    lastFocusedElement = document.activeElement;
  }
  modalTitle.textContent = `Delivery #${delivery.id} (Order #${delivery.order_id})`;
  modalPickup.textContent = delivery.pickup_address || "Vendor location";
  modalPickupMap.href = mapUrl(delivery.pickup_address);
  modalDropoff.textContent = delivery.delivery_address || "Customer address";
  modalDropoffMap.href = mapUrl(delivery.delivery_address);

  modalPhone.textContent = delivery.phone || "Not specified";
  if (delivery.phone) {
    modalPhoneLink.href = `tel:${encodeURIComponent(delivery.phone)}`;
    modalPhoneLink.hidden = false;
  } else {
    modalPhoneLink.hidden = true;
  }

  modalStatus.textContent = String(delivery.status || "").replaceAll("_", " ");
  modalDate.textContent = delivery.delivered_at
    ? `Completed at: ${new Date(delivery.delivered_at).toLocaleString()}`
    : delivery.created_at
      ? `Assigned: ${new Date(delivery.created_at).toLocaleString()}`
      : "";

  // Stepper highlight
  const norm = String(delivery.status || "pending").toLowerCase();
  const isFailed = norm === "failed" || norm === "cancelled";

  stepAssigned.className = "rounded-xl border p-2 ";
  stepPickedUp.className = "rounded-xl border p-2 ";
  stepDelivered.className = "rounded-xl border p-2 ";

  if (isFailed) {
    stepAssigned.className += "bg-red-50 text-red-800 border-red-300";
    stepPickedUp.className += "bg-stone-100 text-stone-400";
    stepDelivered.className += "bg-stone-100 text-stone-400";
  } else {
    stepAssigned.className += norm !== "pending" ? "bg-emerald-100 text-emerald-900 border-emerald-400" : "bg-stone-100 text-stone-500";
    stepPickedUp.className += norm === "picked_up" || norm === "delivered" ? "bg-emerald-100 text-emerald-900 border-emerald-400" : "bg-stone-100 text-stone-500";
    stepDelivered.className += norm === "delivered" ? "bg-emerald-600 text-white font-bold" : "bg-stone-100 text-stone-500";
  }

  // Modal action buttons
  modalActions.replaceChildren();
  const closeBtn = document.createElement("button");
  closeBtn.className = "rounded-full border border-stone-300 px-4 py-2 text-sm font-semibold hover:bg-stone-100";
  closeBtn.textContent = "Close";
  closeBtn.addEventListener("click", closeDetails);
  modalActions.append(closeBtn);

  if (delivery.status === "assigned") {
    const issueBtn = document.createElement("button");
    issueBtn.className = "rounded-full border border-red-200 bg-red-50 px-4 py-2 text-sm font-semibold text-red-700 hover:bg-red-100";
    issueBtn.textContent = "Report Issue";
    issueBtn.addEventListener("click", () => promptIssue(delivery.id));

    const pickupBtn = document.createElement("button");
    pickupBtn.className = "rounded-full bg-emerald-800 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-900";
    pickupBtn.textContent = "Confirm Gas Pickup";
    pickupBtn.addEventListener("click", () => handleStatusChange(delivery.id, "picked_up", pickupBtn));

    modalActions.append(issueBtn, pickupBtn);
  } else if (delivery.status === "picked_up") {
    const issueBtn = document.createElement("button");
    issueBtn.className = "rounded-full border border-red-200 bg-red-50 px-4 py-2 text-sm font-semibold text-red-700 hover:bg-red-100";
    issueBtn.textContent = "Report Issue";
    issueBtn.addEventListener("click", () => promptIssue(delivery.id));

    const deliverBtn = document.createElement("button");
    deliverBtn.className = "rounded-full bg-emerald-800 px-5 py-2 text-sm font-bold text-white hover:bg-emerald-900";
    deliverBtn.textContent = "Confirm Gas Delivered";
    deliverBtn.addEventListener("click", () => handleStatusChange(delivery.id, "delivered", deliverBtn));

    modalActions.append(issueBtn, deliverBtn);
  }

  detailsModal.hidden = false;
  if (modalClose) modalClose.focus();
}

function closeDetails() {
  if (detailsModal) detailsModal.hidden = true;
  if (lastFocusedElement && lastFocusedElement.isConnected) {
    lastFocusedElement.focus();
  }
}

if (modalClose) modalClose.addEventListener("click", closeDetails);

window.addEventListener("click", (e) => {
  if (issueModal && e.target === issueModal) {
    closeIssueModal();
    return;
  }
  if (detailsModal && e.target === detailsModal) closeDetails();
});

window.addEventListener("keydown", (e) => {
  if (e.key === "Escape") {
    if (issueModal && !issueModal.hidden) {
      closeIssueModal();
      return;
    }
    if (detailsModal && !detailsModal.hidden) {
      closeDetails();
    }
  } else if (e.key === "Tab") {
    if (issueModal && !issueModal.hidden) {
      trapFocus(e, issueModal);
    } else if (detailsModal && !detailsModal.hidden) {
      trapFocus(e, detailsModal);
    }
  }
});

filterTabs.forEach((tab) => {
  tab.addEventListener("click", (e) => {
    filterTabs.forEach((t) => {
      t.className = "filter-tab rounded-full bg-stone-100 px-3.5 py-1.5 text-xs font-bold text-stone-700 hover:bg-stone-200";
    });
    e.currentTarget.className = "filter-tab rounded-full bg-emerald-800 px-3.5 py-1.5 text-xs font-bold text-white";
    currentFilter = e.currentTarget.dataset.filter || "all";
    loadDeliveries(true);
  });
});

if (searchInput) {
  searchInput.addEventListener("input", (e) => {
    currentSearch = e.target.value;
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => loadDeliveries(true), 250);
  });
}

if (refreshBtn) {
  refreshBtn.addEventListener("click", async () => {
    refreshBtn.disabled = true;
    refreshBtn.textContent = "Refreshing…";
    try {
      await loadDeliveries(true);
    } finally {
      refreshBtn.disabled = false;
      refreshBtn.textContent = "Refresh";
    }
  });
}

if (logoutBtn) {
  logoutBtn.addEventListener("click", async (e) => {
    e.currentTarget.disabled = true;
    try {
      await api("/api/auth/logout", { method: "POST" });
      window.location.replace("/login");
    } catch {
      window.location.replace("/login");
    }
  });
}

let isDeliveriesLoading = false;

async function loadDeliveries(reset = true, btn = null) {
  if (isDeliveriesLoading) return;
  isDeliveriesLoading = true;
  if (btn) {
    btn.disabled = true;
    btn.textContent = "Loading…";
  }
  try {
    if (reset) {
      currentOffset = 0;
      allDeliveries = [];
    }
    const params = new URLSearchParams({
      limit: String(pageSize),
      offset: String(currentOffset),
    });
    if (currentFilter && currentFilter !== "all") {
      params.set("status", currentFilter);
    }
    if (currentSearch.trim()) {
      params.set("q", currentSearch.trim());
    }
    const requests = [api(`/api/rider/deliveries?${params.toString()}`)];
    if (reset) {
      requests.push(api("/api/rider/deliveries?status=active"));
    }
    const [listData, activeData] = await Promise.all(requests);
    if (listData.stats) {
      serverStats = listData.stats;
    }
    if (activeData && Array.isArray(activeData.deliveries)) {
      activeDeliveriesList = activeData.deliveries;
    }
    const fetched = Array.isArray(listData.deliveries) ? listData.deliveries : [];
    hasMore = Boolean(listData.has_more);
    currentOffset += fetched.length;
    if (reset) {
      allDeliveries = fetched;
    } else {
      const existing = new Set(allDeliveries.map((d) => d.id));
      allDeliveries = allDeliveries.concat(fetched.filter((d) => !existing.has(d.id)));
    }
    renderUI();
  } catch (err) {
    showError(err.message || "Failed to load assigned deliveries.");
    if (btn) {
      btn.disabled = false;
      btn.textContent = "Load More Deliveries";
    }
  } finally {
    isDeliveriesLoading = false;
  }
}

async function init() {
  try {
    const [meResult, profileResult] = await Promise.all([
      api("/api/auth/me"),
      api("/api/rider/registration").catch(() => null),
    ]);

    const user = meResult.user;
    if (welcomeHeading) {
      welcomeHeading.textContent = `Welcome, ${user.name}.`;
    }

    if (riderStatusLine) {
      if (profileResult && profileResult.rider) {
        const city = profileResult.rider.city || "Kenya";
        const status = profileResult.rider.status || "unknown";
        if (status === "approved") {
          riderStatusLine.textContent = `Approved Delivery Partner · ${city}`;
        } else {
          riderStatusLine.textContent = `Verification Status: ${status} · ${city}`;
          showError(`Your rider profile status is "${status}". Approved status is required to manage deliveries.`);
        }
      } else {
        riderStatusLine.textContent = "Delivery Partner · Verification status unavailable";
      }
    }

    await loadDeliveries(true);
  } catch (err) {
    showError(err.message || "Unable to initialize rider dashboard.");
  }
}

init();
