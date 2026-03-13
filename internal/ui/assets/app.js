const dom = {};
let state = { active_profile: "", profiles: [], connected: {} };
let explorer = null;
let selectedTemplate = "";
let editingProfileName = "";
let resultTabs = [];

document.addEventListener("DOMContentLoaded", async () => {
  cacheDom();
  bindEvents();
  await refreshState();
});

function cacheDom() {
  const ids = [
    "statusBadge",
    "statusLine",
    "connectionSelect",
    "connectButton",
    "disconnectButton",
    "refreshExplorerButton",
    "manageButton",
    "connectionInfo",
    "explorerState",
    "objectExplorer",
    "insertTemplateButton",
    "explorerHint",
    "modeSelect",
    "timeoutInput",
    "runButton",
    "queryEditor",
    "resultTabs",
    "resultContent",
    "configModal",
    "closeModalButton",
    "newProfileButton",
    "profileList",
    "profileName",
    "envPath",
    "server",
    "port",
    "database",
    "user",
    "password",
    "encrypt",
    "profileTimeout",
    "importEnvButton",
    "saveProfileButton",
    "deleteProfileButton",
    "connectProfileButton",
  ];

  for (const id of ids) {
    dom[id] = document.getElementById(id);
  }
}

function bindEvents() {
  dom.connectionSelect.addEventListener("change", runEvent(onConnectionChanged));
  dom.connectButton.addEventListener("click", runEvent(connectCurrentProfile));
  dom.disconnectButton.addEventListener("click", runEvent(disconnectCurrentProfile));
  dom.refreshExplorerButton.addEventListener("click", runEvent(() => loadExplorer(true)));
  dom.manageButton.addEventListener("click", openConfigModal);
  dom.insertTemplateButton.addEventListener("click", insertSelectedTemplate);
  dom.runButton.addEventListener("click", runEvent(runQuery));

  dom.closeModalButton.addEventListener("click", closeConfigModal);
  document.querySelectorAll("[data-close-modal]").forEach((node) => {
    node.addEventListener("click", closeConfigModal);
  });
  dom.newProfileButton.addEventListener("click", clearProfileForm);
  dom.importEnvButton.addEventListener("click", runEvent(importEnvProfile));
  dom.saveProfileButton.addEventListener("click", runEvent(saveProfile));
  dom.deleteProfileButton.addEventListener("click", runEvent(deleteProfile));
  dom.connectProfileButton.addEventListener("click", runEvent(saveAndConnectProfile));
}

function runEvent(handler) {
  return () => Promise.resolve().then(handler).catch((error) => {
    console.error(error);
  });
}

async function refreshState() {
  const nextState = await api("/api/state");
  applyState(nextState);

  const name = currentProfileName();
  if (name && state.connected[name]) {
    try {
      await loadExplorer(false);
    } catch (_error) {
      renderExplorer(null);
    }
  } else {
    renderExplorer(null);
    renderEmptyResults("Run a query to see results.");
  }

  setStatus("Ready");
}

function applyState(nextState) {
  state = nextState;
  renderConnectionOptions();
  renderConnectionInfo();
  renderProfileList();
  updateButtons();
}

function renderConnectionOptions() {
  const selected = currentProfileName() || state.active_profile;
  dom.connectionSelect.innerHTML = "";

  if (!state.profiles.length) {
    const option = document.createElement("option");
    option.textContent = "No saved connections";
    option.value = "";
    dom.connectionSelect.appendChild(option);
    dom.connectionSelect.value = "";
    return;
  }

  for (const profile of state.profiles) {
    const option = document.createElement("option");
    option.value = profile.name;
    option.textContent = state.connected[profile.name] ? `${profile.name} (connected)` : profile.name;
    dom.connectionSelect.appendChild(option);
  }

  const target = selected && state.profiles.some((profile) => profile.name === selected)
    ? selected
    : state.profiles[0].name;
  dom.connectionSelect.value = target;
}

function renderConnectionInfo() {
  const profile = selectedProfile();
  if (!profile) {
    dom.connectionInfo.textContent = "No saved connection. Open the Config Window to add or import one.";
    return;
  }

  const status = state.connected[profile.name] ? "connected" : "disconnected";
  dom.connectionInfo.textContent = `${profile.name} [${status}]  server=${profile.server}; database=${profile.database}; port=${profile.port}; user=${profile.user}; encrypt=${profile.encrypt || "disable"}`;
}

function renderProfileList() {
  dom.profileList.innerHTML = "";

  if (!state.profiles.length) {
    dom.profileList.innerHTML = `<div class="empty-state">No saved profiles yet.</div>`;
    return;
  }

  for (const profile of state.profiles) {
    const card = document.createElement("button");
    card.type = "button";
    card.className = `profile-card${profile.name === editingProfileName ? " active" : ""}`;
    card.innerHTML = `
      <div class="profile-title">
        <span>${escapeHtml(profile.name)}</span>
        ${state.connected[profile.name] ? '<span class="pill">connected</span>' : ""}
      </div>
      <div class="profile-meta">${escapeHtml(`${profile.server}:${profile.port} / ${profile.database}`)}</div>
    `;
    card.addEventListener("click", () => selectProfileForEdit(profile.name));
    dom.profileList.appendChild(card);
  }
}

function updateButtons() {
  const hasProfile = Boolean(selectedProfile());
  const name = currentProfileName();
  const connected = Boolean(name && state.connected[name]);
  dom.connectButton.disabled = !hasProfile || connected;
  dom.disconnectButton.disabled = !hasProfile || !connected;
  dom.refreshExplorerButton.disabled = !hasProfile;
  dom.runButton.disabled = !hasProfile;
  dom.insertTemplateButton.disabled = !selectedTemplate;
}

async function onConnectionChanged() {
  try {
    const name = currentProfileName();
    await api("/api/active-profile", {
      method: "POST",
      body: { name },
    });
    state.active_profile = name;
    renderConnectionInfo();
    updateButtons();

    if (name && state.connected[name]) {
      await loadExplorer(false);
    } else {
      renderExplorer(null);
    }
  } catch (error) {
    showError(error.message || String(error));
  }
}

async function connectCurrentProfile() {
  const profile = selectedProfile();
  if (!profile) {
    return showError("Create or select a connection first.");
  }

  await withBusy(`Connecting to ${profile.name}...`, async () => {
    const response = await api("/api/connections/connect", {
      method: "POST",
      body: { name: profile.name, timeout_seconds: currentTimeout() },
    });
    applyState(response.state);
    renderExplorer(response.explorer);
    setStatus(`Connected to ${profile.name}.`);
  });
}

async function disconnectCurrentProfile() {
  const profile = selectedProfile();
  if (!profile) {
    return;
  }

  await withBusy(`Disconnecting ${profile.name}...`, async () => {
    const nextState = await api("/api/connections/disconnect", {
      method: "POST",
      body: { name: profile.name },
    });
    applyState(nextState);
    renderExplorer(null);
    setStatus(`Disconnected from ${profile.name}.`);
  });
}

async function loadExplorer(manual) {
  const profile = selectedProfile();
  if (!profile) {
    if (manual) {
      showError("Select a connection first.");
    }
    return;
  }

  await withBusy(`Loading object explorer for ${profile.name}...`, async () => {
    const response = await api(`/api/explorer?name=${encodeURIComponent(profile.name)}&timeout_seconds=${encodeURIComponent(currentTimeout())}`);
    applyState(response.state);
    renderExplorer(response.explorer);
    setStatus(`Object explorer ready for ${profile.name}.`);
  }, !manual);
}

function renderExplorer(nextExplorer) {
  explorer = nextExplorer;
  selectedTemplate = "";
  dom.insertTemplateButton.disabled = true;

  if (!nextExplorer) {
    dom.explorerState.textContent = "No explorer loaded.";
    dom.objectExplorer.className = "explorer-tree empty-state";
    dom.objectExplorer.textContent = "Select a connection and connect to load objects.";
    dom.explorerHint.textContent = "Select a table, view, or procedure to enable template insertion.";
    return;
  }

  dom.explorerState.textContent = `${currentProfileName()} / ${nextExplorer.database}`;
  dom.objectExplorer.className = "explorer-tree";
  dom.objectExplorer.innerHTML = buildExplorerMarkup(nextExplorer);
  dom.explorerHint.textContent = "Select a table, view, or procedure to insert a SQL template.";

  dom.objectExplorer.querySelectorAll(".explorer-item").forEach((button) => {
    button.addEventListener("click", () => {
      dom.objectExplorer.querySelectorAll(".explorer-item.active").forEach((node) => node.classList.remove("active"));
      button.classList.add("active");
      selectedTemplate = decodeURIComponent(button.dataset.template || "");
      dom.explorerHint.textContent = selectedTemplate || "Select a table, view, or procedure to insert a SQL template.";
      updateButtons();
    });
  });
}

function buildExplorerMarkup(nextExplorer) {
  if (!nextExplorer.schemas.length) {
    return `<div class="empty-state">No user objects found in ${escapeHtml(nextExplorer.database)}.</div>`;
  }

  const schemas = nextExplorer.schemas.map((schema) => {
    return `
      <details open>
        <summary>${escapeHtml(schema.name)}</summary>
        <div class="explorer-group">
          ${renderObjectGroup("Tables", schema.tables)}
          ${renderObjectGroup("Views", schema.views)}
          ${renderObjectGroup("Procedures", schema.procedures)}
        </div>
      </details>
    `;
  }).join("");

  return `
    <details open>
      <summary>${escapeHtml(nextExplorer.database)}</summary>
      <div class="explorer-group">${schemas}</div>
    </details>
  `;
}

function renderObjectGroup(label, items) {
  if (!items || !items.length) {
    return "";
  }

  const buttons = items.map((item) => {
    const template = encodeURIComponent(templateForObject(item));
    return `
      <button type="button" class="explorer-item" data-template="${template}">
        ${escapeHtml(item.name)}
        <span class="object-kind">${escapeHtml(item.type)}</span>
      </button>
    `;
  }).join("");

  return `
    <div class="explorer-folder">${escapeHtml(label)}</div>
    <div class="explorer-list">${buttons}</div>
  `;
}

function templateForObject(item) {
  const fullName = `[${escapeSqlName(item.schema)}].[${escapeSqlName(item.name)}]`;
  return item.type === "procedure"
    ? `EXEC ${fullName}`
    : `SELECT TOP 100 *\nFROM ${fullName}`;
}

function escapeSqlName(value) {
  return String(value || "").replaceAll("]", "]]");
}

function insertSelectedTemplate() {
  if (!selectedTemplate) {
    return;
  }

  if (dom.queryEditor.value.trim()) {
    dom.queryEditor.value = `${dom.queryEditor.value.replace(/\s+$/, "")}\n\n${selectedTemplate}`;
  } else {
    dom.queryEditor.value = selectedTemplate;
  }
  setStatus("Inserted template into the query window.");
}

async function runQuery() {
  const profile = selectedProfile();
  if (!profile) {
    return showError("Create or select a connection first.");
  }
  if (!dom.queryEditor.value.trim()) {
    return showError("Write SQL in the query window before executing.");
  }

  await withBusy(`Running ${dom.modeSelect.value} on ${profile.name}...`, async () => {
    const response = await api("/api/query", {
      method: "POST",
      body: {
        name: profile.name,
        sql: dom.queryEditor.value,
        mode: dom.modeSelect.value,
        timeout_seconds: currentTimeout(),
      },
    });
    applyState(response.state);
    renderQueryResult(response.result);
    setStatus(`Finished running SQL on ${profile.name}.`);
  });
}

function renderQueryResult(result) {
  resultTabs = [];
  result.result_sets.forEach((resultSet, index) => {
    resultTabs.push({
      id: `set-${index}`,
      label: resultSet.name || `Result ${index + 1}`,
      html: renderResultSet(resultSet),
    });
  });

  resultTabs.push({
    id: "summary",
    label: "Summary",
    html: renderSummary(result),
  });

  resultTabs.push({
    id: "messages",
    label: "Messages",
    html: renderMessages(result.messages || []),
  });

  renderTabs("summary");
}

function renderResultSet(resultSet) {
  if (!resultSet.rows.length) {
    return `<div class="empty-state">This result set returned no rows.</div>`;
  }

  const headerCells = resultSet.columns
    .map((column) => `<th>${escapeHtml(column)}</th>`)
    .join("");

  const rows = resultSet.rows.map((row, rowIndex) => {
    const cells = row.map((value) => `<td>${escapeHtml(value)}</td>`).join("");
    return `<tr><td>${rowIndex + 1}</td>${cells}</tr>`;
  }).join("");

  return `
    <table class="result-table">
      <thead>
        <tr>
          <th>#</th>
          ${headerCells}
        </tr>
      </thead>
      <tbody>${rows}</tbody>
    </table>
  `;
}

function renderSummary(result) {
  const summaryCards = [
    { label: "Mode", value: result.mode },
    { label: "Duration", value: formatDuration(result.duration) },
    { label: "Result Sets", value: String(result.result_sets.length) },
    { label: "Rows Affected", value: String(result.rows_affected) },
  ];

  return `
    <div class="summary-grid">
      ${summaryCards.map((card) => `
        <div class="summary-card">
          <span class="summary-label">${escapeHtml(card.label)}</span>
          <strong>${escapeHtml(card.value)}</strong>
        </div>
      `).join("")}
    </div>
  `;
}

function renderMessages(messages) {
  if (!messages.length) {
    return `<div class="empty-state">No messages returned.</div>`;
  }

  return `
    <div class="messages-list">
      ${messages.map((message) => `<div class="message-item">${escapeHtml(message)}</div>`).join("")}
    </div>
  `;
}

function renderTabs(preferredId) {
  const targetId = resultTabs.some((tab) => tab.id === preferredId) ? preferredId : resultTabs[0]?.id;
  dom.resultTabs.innerHTML = "";

  for (const tab of resultTabs) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = `tab${tab.id === targetId ? " active" : ""}`;
    button.dataset.tabId = tab.id;
    button.textContent = tab.label;
    button.addEventListener("click", () => showTab(tab.id));
    dom.resultTabs.appendChild(button);
  }

  showTab(targetId);
}

function showTab(id) {
  const tab = resultTabs.find((entry) => entry.id === id);
  if (!tab) {
    renderEmptyResults("Run a query to see results.");
    return;
  }

  dom.resultTabs.querySelectorAll(".tab").forEach((button) => {
    button.classList.toggle("active", button.dataset.tabId === tab.id);
  });
  dom.resultContent.className = "result-content";
  dom.resultContent.innerHTML = tab.html;
}

function renderEmptyResults(message) {
  dom.resultTabs.innerHTML = "";
  dom.resultContent.className = "result-content empty-state";
  dom.resultContent.textContent = message;
}

function openConfigModal() {
  dom.configModal.classList.remove("hidden");
  dom.configModal.setAttribute("aria-hidden", "false");

  if (!editingProfileName) {
    const preferred = state.active_profile || state.profiles[0]?.name || "";
    if (preferred) {
      selectProfileForEdit(preferred);
    } else {
      clearProfileForm();
    }
  } else {
    renderProfileList();
  }
}

function closeConfigModal() {
  dom.configModal.classList.add("hidden");
  dom.configModal.setAttribute("aria-hidden", "true");
}

function selectProfileForEdit(name) {
  const profile = state.profiles.find((entry) => entry.name === name);
  if (!profile) {
    return;
  }

  editingProfileName = profile.name;
  populateProfileForm(profile);
  renderProfileList();
}

function populateProfileForm(profile) {
  dom.profileName.value = profile.name || "";
  dom.envPath.value = profile.env_path || "";
  dom.server.value = profile.server || "";
  dom.port.value = profile.port || 1433;
  dom.database.value = profile.database || "";
  dom.user.value = profile.user || "";
  dom.password.value = profile.password || "";
  setEncryptValue(profile.encrypt);
  dom.profileTimeout.value = profile.connection_timeout || 30;
}

function clearProfileForm() {
  editingProfileName = "";
  dom.profileName.value = "";
  dom.envPath.value = "C:\\Project BRI\\BRIVA API\\ms-briva-snap-7\\ms-briva-snap\\.env.dev";
  dom.server.value = "";
  dom.port.value = 1433;
  dom.database.value = "";
  dom.user.value = "";
  dom.password.value = "";
  setEncryptValue("disable");
  dom.profileTimeout.value = 30;
  renderProfileList();
}

function setEncryptValue(value) {
  const nextValue = String(value || "disable").trim().toLowerCase();
  const allowed = Array.from(dom.encrypt.options).map((option) => option.value);
  dom.encrypt.value = allowed.includes(nextValue) ? nextValue : "disable";
}

async function importEnvProfile() {
  await withBusy("Importing .env profile...", async () => {
    const profile = await api("/api/profiles/import-env", {
      method: "POST",
      body: { path: dom.envPath.value },
    });
    editingProfileName = "";
    populateProfileForm(profile);
    renderProfileList();
    setStatus(`Imported ${profile.name} from .env.`);
  });
}

async function saveProfile() {
  await withBusy("Saving connection profile...", async () => {
    const nextState = await api("/api/profiles/save", {
      method: "POST",
      body: {
        previous_name: editingProfileName,
        profile: collectProfileForm(),
      },
    });
    applyState(nextState);
    editingProfileName = nextState.active_profile || "";
    if (editingProfileName) {
      selectProfileForEdit(editingProfileName);
    }
    setStatus(`Saved connection profile ${editingProfileName}.`);
  });
}

async function saveAndConnectProfile() {
  await saveProfile();
  closeConfigModal();
  await connectCurrentProfile();
}

async function deleteProfile() {
  const target = editingProfileName || dom.profileName.value.trim();
  if (!target) {
    return showError("Select a saved profile first.");
  }
  if (!window.confirm(`Delete connection profile ${target}?`)) {
    return;
  }

  await withBusy(`Deleting ${target}...`, async () => {
    const nextState = await api("/api/profiles/delete", {
      method: "POST",
      body: { name: target },
    });
    applyState(nextState);
    editingProfileName = "";
    clearProfileForm();
    renderExplorer(null);
    renderEmptyResults("Run a query to see results.");
    setStatus(`Deleted connection profile ${target}.`);
  });
}

function collectProfileForm() {
  const port = Number.parseInt(dom.port.value, 10);
  const timeout = Number.parseInt(dom.profileTimeout.value, 10);

  if (!Number.isInteger(port) || port <= 0) {
    throw new Error("Port must be a positive integer.");
  }
  if (!Number.isInteger(timeout) || timeout <= 0) {
    throw new Error("Timeout must be a positive integer.");
  }

  return {
    name: dom.profileName.value.trim(),
    env_path: dom.envPath.value.trim(),
    server: dom.server.value.trim(),
    port,
    database: dom.database.value.trim(),
    user: dom.user.value.trim(),
    password: dom.password.value,
    encrypt: dom.encrypt.value.trim(),
    connection_timeout: timeout,
  };
}

function currentProfileName() {
  return dom.connectionSelect.value || state.active_profile || "";
}

function selectedProfile() {
  return state.profiles.find((profile) => profile.name === currentProfileName()) || null;
}

function currentTimeout() {
  const value = Number.parseInt(dom.timeoutInput.value, 10);
  if (!Number.isInteger(value) || value <= 0) {
    throw new Error("Timeout must be a positive integer.");
  }
  return value;
}

async function withBusy(label, fn, silent = false) {
  setBusy(true, label);
  try {
    await fn();
  } catch (error) {
    if (!silent) {
      showError(error.message || String(error));
    }
    throw error;
  } finally {
    setBusy(false, dom.statusLine.textContent);
  }
}

function setBusy(busy, label) {
  const controls = [
    dom.connectionSelect,
    dom.connectButton,
    dom.disconnectButton,
    dom.refreshExplorerButton,
    dom.manageButton,
    dom.insertTemplateButton,
    dom.runButton,
    dom.importEnvButton,
    dom.saveProfileButton,
    dom.deleteProfileButton,
    dom.connectProfileButton,
  ];

  controls.forEach((control) => {
    if (!control) {
      return;
    }
    control.disabled = busy;
  });

  if (!busy) {
    updateButtons();
  }

  if (label) {
    setStatus(label);
  }
}

function setStatus(text) {
  dom.statusBadge.textContent = text;
  dom.statusLine.textContent = text.endsWith(".") ? text : `${text}.`;
}

function showError(message) {
  console.error(message);
  setStatus(message);
  window.alert(message);
}

async function api(path, options = {}) {
  const request = { method: "GET", ...options, headers: { ...(options.headers || {}) } };
  if (options.body !== undefined) {
    request.headers["Content-Type"] = "application/json";
    request.body = JSON.stringify(options.body);
  }

  const response = await fetch(path, request);
  const contentType = response.headers.get("content-type") || "";
  const payload = contentType.includes("application/json") ? await response.json() : await response.text();

  if (!response.ok) {
    const message = typeof payload === "string" ? payload : payload.error || "Request failed";
    throw new Error(message);
  }

  return payload;
}

function escapeHtml(value) {
  return String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

function formatDuration(ns) {
  const value = Number(ns || 0);
  if (value >= 1_000_000_000) {
    return `${(value / 1_000_000_000).toFixed(2)}s`;
  }
  if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(1)}ms`;
  }
  if (value >= 1_000) {
    return `${(value / 1_000).toFixed(1)}µs`;
  }
  return `${value}ns`;
}
