export class ApiError extends Error {
  constructor(problem, status) {
    super(problem?.detail || `HTTP ${status}`);
    this.name = "ApiError";
    this.status = status;
    this.problem = problem;
  }
}

export function etagForVersion(version) {
  return `"${version}"`;
}

export function authorHeader(author) {
  return author?.trim() ? { "X-User": author.trim() } : {};
}

async function parseResponse(response) {
  if (response.status === 204) return null;
  const text = await response.text();
  if (!text) return null;
  const value = JSON.parse(text);
  if (!response.ok) throw new ApiError(value, response.status);
  return value;
}

async function request(path, options = {}) {
  const headers = new Headers(options.headers || {});
  if (options.body !== undefined) headers.set("Content-Type", "application/json");
  const response = await fetch(`/api/v1${path}`, { ...options, headers });
  if (!response.ok && response.status !== 304) {
    const text = await response.text();
    let problem = null;
    try { problem = text ? JSON.parse(text) : null; } catch {}
    throw new ApiError(problem, response.status);
  }
  return {
    status: response.status,
    headers: response.headers,
    value: await parseResponse(response),
  };
}

export const api = {
  listSites: () => request("/sites").then(r => r.value),
  getSite: id => request(`/sites/${encodeURIComponent(id)}`).then(r => r.value),
  createSite: (body, author) => request("/sites", { method:"POST", headers:authorHeader(author), body:JSON.stringify(body) }).then(r => r.value),
  updateSite: (id, body, author) => request(`/sites/${encodeURIComponent(id)}`, { method:"PUT", headers:authorHeader(author), body:JSON.stringify(body) }).then(r => r.value),
  deleteSite: (id, author) => request(`/sites/${encodeURIComponent(id)}`, { method:"DELETE", headers:authorHeader(author) }).then(r => r.value),

  listDevices: siteId => request(`/sites/${encodeURIComponent(siteId)}/devices`).then(r => r.value),
  getDevice: id => request(`/devices/${encodeURIComponent(id)}`).then(r => r.value),
  createDevice: (siteId, body, author) => request(`/sites/${encodeURIComponent(siteId)}/devices`, { method:"POST", headers:authorHeader(author), body:JSON.stringify(body) }).then(r => r.value),
  updateDevice: (id, body, author) => request(`/devices/${encodeURIComponent(id)}`, { method:"PUT", headers:authorHeader(author), body:JSON.stringify(body) }).then(r => r.value),
  deleteDevice: (id, author) => request(`/devices/${encodeURIComponent(id)}`, { method:"DELETE", headers:authorHeader(author) }).then(r => r.value),

  getConfig: (id, ifNoneMatch) => {
    const headers = ifNoneMatch ? { "If-None-Match": ifNoneMatch } : {};
    return request(`/devices/${encodeURIComponent(id)}/config`, { headers }).then(r => ({ status:r.status, headers:r.headers, value:r.value }));
  },
  updateConfig: (id, baseVersion, body, author) => request(`/devices/${encodeURIComponent(id)}/config`, {
    method:"PUT",
    headers:{ ...authorHeader(author), "If-Match":etagForVersion(baseVersion) },
    body:JSON.stringify(body),
  }).then(r => r.value),
  listVersions: (id, limit=20, before) => {
    const params = new URLSearchParams({ limit:String(limit) });
    if (before != null) params.set("before", String(before));
    return request(`/devices/${encodeURIComponent(id)}/versions?${params}`).then(r => r.value);
  },
  getVersion: (id, version) => request(`/devices/${encodeURIComponent(id)}/versions/${encodeURIComponent(version)}`).then(r => r.value),
  rollback: (id, baseVersion, toVersion, message, author) => request(`/devices/${encodeURIComponent(id)}/rollback`, {
    method:"POST",
    headers:{ ...authorHeader(author), "If-Match":etagForVersion(baseVersion) },
    body:JSON.stringify({ to_version:toVersion, message }),
  }).then(r => r.value),
};
