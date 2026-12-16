import { api, ApiError } from "./api.js";
import { renderConfigForm, readConfigForm, validateUsable, mapFieldErrors } from "./forms.js";
import { configDiff, diffHtml, escapeHtml, formatValue } from "./diff.js";
import { reapplyMine, bothChangedFields } from "./conflict.js";

const app = document.querySelector("#app");
const authorInput = document.querySelector("#author");
authorInput.value = localStorage.getItem("fleet.author") || "";
authorInput.addEventListener("change", () => localStorage.setItem("fleet.author", authorInput.value.trim()));

let state = {
  route:"",
  device:null,
  current:null,
  originalConfig:null,
  historyBefore:null,
  historyItems:[],
};

function author() { return authorInput.value.trim(); }
function requireAuthor() {
  if (!author()) {
    toast("Enter an author before making changes");
    authorInput.focus();
    return false;
  }
  return true;
}
function toast(message) {
  const node = document.querySelector("#toast");
  node.textContent = message;
  node.classList.add("show");
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => node.classList.remove("show"), 3500);
}
function problemText(error) {
  if (!(error instanceof ApiError)) return "Unexpected network error";
  return error.problem?.detail || error.message || `HTTP ${error.status}`;
}
function errorBox(error) {
  return `<div class="error-box">${escapeHtml(problemText(error))}${error.problem?.request_id ? `<div class="meta">Request ID: ${escapeHtml(error.problem.request_id)}</div>`:""}</div>`;
}
function pageHead(title, actions="") {
  return `<div class="page-head"><h1>${escapeHtml(title)}</h1><div class="actions">${actions}</div></div>`;
}

async function route() {
  const hash = location.hash || "#/sites";
  state.route = hash;
  try {
    if (hash === "#/sites") await renderSites();
    else if (hash === "#/sites/new") await renderSiteForm();
    else if (hash.startsWith("#/sites/")) {
      const id = decodeURIComponent(hash.slice("#/sites/".length));
      if (id.includes("/")) await renderDeviceDetail(id);
      else await renderSiteDetail(id);
    } else if (hash.startsWith("#/devices/")) {
      await renderDeviceDetail(decodeURIComponent(hash.slice("#/devices/".length)));
    } else await renderSites();
  } catch (error) {
    app.innerHTML = errorBox(error);
  }
}

async function renderSites() {
  const { items } = await api.listSites();
  app.innerHTML = pageHead("Sites", '<a class="btn primary" href="#/sites/new">Create site</a>');
  app.insertAdjacentHTML("beforeend", `<div class="grid">${items.map(site => `
    <article class="card"><a href="#/sites/${encodeURIComponent(site.id)}">
      <h2>${escapeHtml(site.name)}</h2><div class="meta">${escapeHtml(site.id)} · ${escapeHtml(site.timezone)}</div>
    </a></article>`).join("")}</div>`);
}

async function renderSiteForm(site=null) {
  app.innerHTML = pageHead(site ? "Edit site" : "Create site", '<a class="btn" href="#/sites">Cancel</a>');
  app.insertAdjacentHTML("beforeend", `<form class="card" id="site-form">
    ${site ? "" : `<label class="field">Site ID<input name="id" required pattern="[a-z0-9][a-z0-9-]{0,62}" value=""><span class="field-error" data-error-for="id"></span></label>`}
    <label class="field">Name<input name="name" required maxlength="100" value="${escapeHtml(site?.name||"")}"><span class="field-error" data-error-for="name"></span></label>
    <label class="field">Timezone<input name="timezone" required value="${escapeHtml(site?.timezone||"")}"><span class="field-error" data-error-for="timezone"></span></label>
    <button class="btn primary" type="submit">${site?"Save":"Create"}</button>
  </form>`);
  const form = document.querySelector("#site-form");
  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (!requireAuthor()) return;
    const data = Object.fromEntries(new FormData(form));
    try {
      if (site) await api.updateSite(site.id, { name:data.name, timezone:data.timezone }, author());
      else await api.createSite({ id:data.id, name:data.name, timezone:data.timezone }, author());
      toast(site ? "Site updated" : "Site created");
      location.hash = site ? `#/sites/${encodeURIComponent(site.id)}` : "#/sites";
    } catch (error) {
      mapFieldErrors(form, error.problem?.errors);
      form.insertAdjacentHTML("afterbegin", errorBox(error));
    }
  });
}

async function renderSiteDetail(id) {
  const [site, devicePage] = await Promise.all([api.getSite(id), api.listDevices(id)]);
  app.innerHTML = pageHead(site.name, `
    <a class="btn" href="#/sites">Back</a>
    <button class="btn" id="edit-site">Edit</button>
    <button class="btn danger" id="delete-site">Delete</button>
  `);
  app.insertAdjacentHTML("beforeend", `<div class="card"><div><strong>ID:</strong> ${escapeHtml(site.id)}</div><div><strong>Timezone:</strong> ${escapeHtml(site.timezone)}</div><div class="meta">Updated ${escapeHtml(site.updated_at)} by ${escapeHtml(site.updated_by)}</div></div>
    <div class="page-head"><h2>Devices</h2><button class="btn primary" id="create-device">Create device</button></div>
    <div class="grid">${devicePage.items.map(device => `<article class="card"><a href="#/devices/${encodeURIComponent(device.id)}"><h3>${escapeHtml(device.name)}</h3><div class="meta">${escapeHtml(device.id)} · ${escapeHtml(device.type)} · v${device.current_version}</div></a></article>`).join("")}</div>`);
  document.querySelector("#edit-site").onclick = () => renderSiteForm(site);
  document.querySelector("#delete-site").onclick = async () => {
    if (!confirm(`Delete site "${site.name}"?`)) return;
    if (!requireAuthor()) return;
    try { await api.deleteSite(site.id, author()); toast("Site deleted"); location.hash="#/sites"; }
    catch (error) { app.insertAdjacentHTML("afterbegin", errorBox(error)); }
  };
  document.querySelector("#create-device").onclick = () => renderDeviceForm(site);
}

function renderDeviceForm(site) {
  app.innerHTML = pageHead(`Create device in ${site.name}`, `<button class="btn" id="cancel-device">Cancel</button>`);
  app.insertAdjacentHTML("beforeend", `<form class="card" id="device-form">
    <label class="field">Device ID<input name="id" required pattern="[a-z0-9][a-z0-9-]{0,62}"><span class="field-error" data-error-for="id"></span></label>
    <label class="field">Name<input name="name" required maxlength="100"><span class="field-error" data-error-for="name"></span></label>
    <label class="field">Type<select name="type"><option value="camera">camera</option><option value="sensor">sensor</option></select><span class="field-error" data-error-for="type"></span></label>
    <h3>Initial configuration</h3><div id="create-config-fields"></div>
    <button class="btn primary" type="submit">Create</button>
  </form>`);
  const form = document.querySelector("#device-form");
  const typeSelect = form.elements.type;
  const fields = document.querySelector("#create-config-fields");
  const defaults = {
    camera:{capture_interval_s:30,light_mode:"auto",upload_bandwidth_kbps:512,night_mode:{enabled:true,start:"22:00",end:"05:00"}},
    sensor:{sampling_interval_s:10,temperature_threshold_c:45.5,humidity_threshold_pct:80},
  };
  const renderFields = () => { fields.innerHTML = renderConfigForm(typeSelect.value, defaults[typeSelect.value]); };
  renderFields();
  typeSelect.onchange = renderFields;
  document.querySelector("#cancel-device").onclick = () => { location.hash=`#/sites/${encodeURIComponent(site.id)}`; };
  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (!requireAuthor()) return;
    const type = typeSelect.value;
    const config = readConfigForm(form, type);
    const usable = validateUsable(type, config);
    if (usable.length) { mapFieldErrors(form, usable); return; }
    try {
      const created = await api.createDevice(site.id, { id:form.elements.id.value, name:form.elements.name.value, type, config }, author());
      toast("Device created");
      location.hash=`#/devices/${encodeURIComponent(created.id)}`;
    } catch (error) {
      mapFieldErrors(form, error.problem?.errors);
      form.insertAdjacentHTML("afterbegin", errorBox(error));
    }
  });
}

async function renderDeviceDetail(id) {
  const [device, configResponse] = await Promise.all([api.getDevice(id), api.getConfig(id)]);
  state.device = device;
  state.current = configResponse.value;
  state.originalConfig = structuredClone(configResponse.value.config);

  app.innerHTML = pageHead(device.name, `
    <a class="btn" href="#/sites/${encodeURIComponent(device.site_id)}">Back to site</a>
    <button class="btn" id="edit-device">Edit name</button>
    <button class="btn danger" id="delete-device">Delete</button>
  `);
  app.insertAdjacentHTML("beforeend", `
    <div class="card">
      <div><strong>Type:</strong> ${escapeHtml(device.type)} · <strong>Current version:</strong> ${device.current_version}</div>
      <div class="meta">Updated ${escapeHtml(device.updated_at)} by ${escapeHtml(device.updated_by)}</div>
    </div>
    <div class="tabs"><button class="tab active" data-tab="config-tab">Configuration</button><button class="tab" data-tab="history-tab">History</button></div>
    <section id="config-tab">
      <form class="card" id="config-form">
        ${renderConfigForm(device.type, configResponse.value.config)}
        <label class="field">Change message (optional)<textarea name="message" maxlength="500"></textarea></label>
        <div class="actions"><button class="btn primary" type="submit">Save configuration</button></div>
      </form>
    </section>
    <section id="history-tab" class="hidden">
      <div class="card table-wrap"><table><thead><tr><th>Version</th><th>Author</th><th>Message</th><th>Timestamp</th><th></th></tr></thead><tbody id="history-body"></tbody></table></div>
      <div class="actions" style="margin-top:10px"><button class="btn" id="history-prev">Previous page</button><button class="btn" id="history-next">Next page</button></div>
    </section>
  `);

  document.querySelector("#edit-device").onclick = () => editDeviceName(device);
  document.querySelector("#delete-device").onclick = () => deleteDevice(device);
  document.querySelectorAll("[data-tab]").forEach(button => button.onclick = () => {
    document.querySelectorAll("[data-tab]").forEach(tab => tab.classList.toggle("active", tab === button));
    document.querySelectorAll("#config-tab,#history-tab").forEach(tab => tab.classList.add("hidden"));
    document.querySelector(`#${button.dataset.tab}`).classList.remove("hidden");
    if (button.dataset.tab === "history-tab") loadHistory(id, null);
  });
  wireConfigSubmit(device);
  await loadHistory(id, null);
}

function editDeviceName(device) {
  openModal("Edit device name", `<form id="device-name-form" class="card">
    <label class="field">Name<input name="name" maxlength="100" required value="${escapeHtml(device.name)}"><span class="field-error" data-error-for="name"></span></label>
    <div class="actions"><button class="btn primary" type="submit">Save</button><button class="btn" type="button" data-close>Cancel</button></div>
  </form>`);
  const form = document.querySelector("#device-name-form");
  form.onsubmit = async event => {
    event.preventDefault();
    if (!requireAuthor()) return;
    try {
      await api.updateDevice(device.id, { name:form.elements.name.value }, author());
      closeModal();
      toast("Device updated");
      await route();
    } catch (error) {
      mapFieldErrors(form, error.problem?.errors);
      form.insertAdjacentHTML("afterbegin", errorBox(error));
    }
  };
}

async function deleteDevice(device) {
  if (!confirm(`Soft-delete "${device.name}"? Its history will be kept.`)) return;
  if (!requireAuthor()) return;
  try {
    await api.deleteDevice(device.id, author());
    toast("Device deleted");
    location.hash=`#/sites/${encodeURIComponent(device.site_id)}`;
  } catch (error) {
    app.insertAdjacentHTML("afterbegin", errorBox(error));
  }
}

function wireConfigSubmit(device) {
  const form = document.querySelector("#config-form");
  form.onsubmit = async event => {
    event.preventDefault();
    if (!requireAuthor()) return;
    const unsaved = readConfigForm(form, device.type);
    const usable = validateUsable(device.type, unsaved);
    if (usable.length) { mapFieldErrors(form, usable); return; }
    const message = form.elements.message.value.trim();
    try {
      const saved = await api.updateConfig(device.id, state.current.version, { config:unsaved, message }, author());
      state.current = saved;
      state.originalConfig = structuredClone(saved.config);
      toast("Configuration saved");
      await route();
    } catch (error) {
      if (error instanceof ApiError && error.status === 409 && error.problem?.current) {
        mapFieldErrors(form, error.problem.errors);
        await showConflict(device, state.originalConfig, unsaved, error.problem.current);
      } else {
        mapFieldErrors(form, error.problem?.errors);
        form.insertAdjacentHTML("afterbegin", errorBox(error));
      }
    }
  };
}

async function showConflict(device, original, unsaved, conflictVersion) {
  let latestResponse = await api.getConfig(device.id);
  const latest = latestResponse.value || conflictVersion;
  const both = bothChangedFields(original, latest.config, unsaved);
  openModal("Configuration conflict", `
    <div class="error-box">The configuration changed while you were editing.</div>
    <div class="conflict-grid">
      <section><h3>Originally edited · v${state.current.version}</h3><pre>${escapeHtml(JSON.stringify(original,null,2))}</pre></section>
      <section><h3>Latest server · v${latest.version}</h3><pre>${escapeHtml(JSON.stringify(latest.config,null,2))}</pre></section>
      <section><h3>Your unsaved edits</h3><pre>${escapeHtml(JSON.stringify(unsaved,null,2))}</pre></section>
    </div>
    ${both.length ? `<div class="error-box"><strong>Changed by both operators:</strong> ${both.map(escapeHtml).join(", ")}</div>` : ""}
    <div class="actions">
      <button class="btn danger" id="reload-theirs">Reload theirs</button>
      <button class="btn primary" id="reapply-mine">Reapply mine</button>
      <button class="btn" data-close>Cancel</button>
    </div>
  `);
  document.querySelector("#reload-theirs").onclick = async () => {
    closeModal();
    state.current = latest;
    state.originalConfig = structuredClone(latest.config);
    await route();
  };
  document.querySelector("#reapply-mine").onclick = async () => {
    const merged = reapplyMine(original, latest.config, unsaved);
    closeModal();
    state.current = latest;
    state.originalConfig = structuredClone(latest.config);
    await route();
    const form = document.querySelector("#config-form");
    form.innerHTML = `${renderConfigForm(device.type, merged)}
      <label class="field">Change message (optional)<textarea name="message" maxlength="500"></textarea></label>
      <div class="actions"><button class="btn primary" type="submit">Save configuration</button></div>`;
    wireConfigSubmit(device);
  };
}

let historyCursorStack = [null];

async function loadHistory(id, before) {
  if (before == null) historyCursorStack = [null];
  const page = await api.listVersions(id, 20, before);
  state.historyItems = page.items;
  state.historyBefore = page.next_before;
  const body = document.querySelector("#history-body");
  body.innerHTML = page.items.map(version => `<tr class="history-item" data-version="${version.version}">
    <td>v${version.version}${version.restored_from != null ? ` <span class="meta">(rollback from v${version.restored_from})</span>` : ""}</td>
    <td>${escapeHtml(version.author)}</td>
    <td>${escapeHtml(version.message)}</td>
    <td>${escapeHtml(version.created_at)}</td>
    <td><button class="btn" data-view="${version.version}">View</button></td>
  </tr>`).join("");
  body.querySelectorAll("[data-view]").forEach(button => button.onclick = () => viewHistoryVersion(id, button.dataset.view));
  const next = document.querySelector("#history-next");
  next.disabled = page.next_before == null;
  next.onclick = () => {
    historyCursorStack.push(page.next_before);
    loadHistory(id, page.next_before);
  };
  const prev = document.querySelector("#history-prev");
  prev.disabled = historyCursorStack.length <= 1;
  prev.onclick = () => {
    historyCursorStack.pop();
    loadHistory(id, historyCursorStack[historyCursorStack.length - 1]);
  };
}

async function viewHistoryVersion(id, versionNumber) {
  const [older, current] = await Promise.all([
    api.getVersion(id, versionNumber),
    api.getConfig(id),
  ]);
  openModal(`Configuration at v${older.version}`, `
    <div class="field-row">
      <div><h3>Older configuration</h3><pre class="diff">${escapeHtml(JSON.stringify(older.config,null,2))}</pre></div>
      <div><h3>Current configuration · v${current.value.version}</h3><pre class="diff">${escapeHtml(JSON.stringify(current.value.config,null,2))}</pre></div>
    </div>
    <h3>Diff to current</h3><div class="diff">${diffHtml(configDiff(older.config,current.value.config))}</div>
    <div class="actions">
      <button class="btn" id="rollback-selected">Rollback to this version</button>
      <button class="btn" data-close>Close</button>
    </div>
  `);
  document.querySelector("#rollback-selected").onclick = () => confirmRollback(id, older, current.value);
}

function confirmRollback(id, target, current) {
  closeModal();
  openModal(`Confirm rollback to v${target.version}`, `
    <p>This creates a new version with the configuration from v${target.version}. No history is overwritten.</p>
    <h3>Diff: v${current.version} -> v${target.version}</h3>
    <div class="diff">${diffHtml(configDiff(current.config,target.config))}</div>
    <label class="field">Change message (optional)<input id="rollback-message" maxlength="500" value="Rollback to v${target.version}"></label>
    <div class="actions">
      <button class="btn danger" id="execute-rollback">Confirm rollback</button>
      <button class="btn" data-close>Cancel</button>
    </div>
  `);
  document.querySelector("#execute-rollback").onclick = async () => {
    if (!requireAuthor()) return;
    try {
      const saved = await api.rollback(id, current.version, target.version, document.querySelector("#rollback-message").value, author());
      closeModal();
      state.current = saved;
      state.originalConfig = structuredClone(saved.config);
      toast(`Rolled back to v${target.version}; created v${saved.version}`);
      await route();
    } catch (error) {
      if (error instanceof ApiError && error.status === 409 && error.problem?.current) {
        closeModal();
        await showConflict(state.device, state.originalConfig, state.originalConfig, error.problem.current);
      } else {
        document.querySelector(".modal").insertAdjacentHTML("afterbegin", errorBox(error));
      }
    }
  };
}

function openModal(title, body) {
  closeModal();
  document.body.insertAdjacentHTML("beforeend", `<div class="modal-backdrop" role="dialog" aria-modal="true">
    <div class="modal"><div class="page-head"><h2>${escapeHtml(title)}</h2></div>${body}</div>
  </div>`);
  document.querySelectorAll("[data-close]").forEach(button => button.onclick = closeModal);
}
function closeModal() {
  document.querySelector(".modal-backdrop")?.remove();
}

window.addEventListener("hashchange", route);
route();
