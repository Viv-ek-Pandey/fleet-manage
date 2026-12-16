export function flatFields(config) {
  const out = {};
  function walk(value, prefix) {
    if (value !== null && typeof value === "object" && !Array.isArray(value)) {
      for (const [key, child] of Object.entries(value)) walk(child, prefix ? `${prefix}.${key}` : key);
    } else {
      out[prefix] = value;
    }
  }
  if (config && typeof config === "object") walk(config, "");
  return out;
}

export function configDiff(before, after) {
  const a = flatFields(before || {});
  const b = flatFields(after || {});
  const keys = [...new Set([...Object.keys(a), ...Object.keys(b)])].sort();
  return keys.filter(key => JSON.stringify(a[key]) !== JSON.stringify(b[key])).map(key => ({
    field:key,
    before:Object.prototype.hasOwnProperty.call(a,key) ? a[key] : undefined,
    after:Object.prototype.hasOwnProperty.call(b,key) ? b[key] : undefined,
  }));
}

export function formatValue(value) {
  return value === undefined ? "(missing)" : typeof value === "string" ? JSON.stringify(value) : JSON.stringify(value);
}

export function diffHtml(diff) {
  if (!diff.length) return '<div class="meta">No configuration changes</div>';
  return diff.map(change =>
    `<div class="diff-line diff-removed">- ${escapeHtml(change.field)}: ${escapeHtml(formatValue(change.before))}</div>` +
    `<div class="diff-line diff-added">+ ${escapeHtml(change.field)}: ${escapeHtml(formatValue(change.after))}</div>`
  ).join("");
}

export function escapeHtml(value) {
  return String(value).replace(/[&<>"']/g, char => ({ "&":"&amp;", "<":"&lt;", ">":"&gt;", '"':"&quot;", "'":"&#39;" }[char]));
}
