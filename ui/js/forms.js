import { escapeHtml } from "./diff.js";

export function fieldErrorMap(errors) {
  const map = {};
  for (const error of errors || []) {
    if (!map[error.field]) map[error.field] = [];
    map[error.field].push(error.message);
  }
  return map;
}

export function renderConfigForm(type, config, prefix="config") {
  if (type === "camera") return cameraForm(config, prefix);
  if (type === "sensor") return sensorForm(config, prefix);
  throw new Error(`Unsupported device type: ${type}`);
}

function textField(path, label, value="", type="text", options={}) {
  const required = options.required === false ? "" : "required";
  return `<label class="field">${escapeHtml(label)}
    <input name="${escapeHtml(path)}" type="${type}" value="${escapeHtml(value)}" ${required} ${options.step ? `step="${options.step}"` : ""} ${options.min !== undefined ? `min="${options.min}"` : ""} ${options.max !== undefined ? `max="${options.max}"` : ""}>
    <span class="field-error" data-error-for="${escapeHtml(path)}"></span>
  </label>`;
}

function cameraForm(config={}, prefix) {
  const night = config.night_mode || {};
  return `${textField(`${prefix}.capture_interval_s`, "Capture interval (seconds)", config.capture_interval_s ?? "", "number", {min:5,max:3600,step:"1"})}
    <label class="field">Light mode
      <select name="${prefix}.light_mode" required>
        ${["on","off","auto"].map(value => `<option value="${value}" ${config.light_mode===value?"selected":""}>${value}</option>`).join("")}
      </select><span class="field-error" data-error-for="${prefix}.light_mode"></span>
    </label>
    ${textField(`${prefix}.upload_bandwidth_kbps`, "Upload bandwidth (kbps)", config.upload_bandwidth_kbps ?? "", "number", {min:1,max:100000,step:"1"})}
    <label class="field">Night mode enabled
      <select name="${prefix}.night_mode.enabled" required>
        <option value="true" ${night.enabled===true?"selected":""}>true</option>
        <option value="false" ${night.enabled===false?"selected":""}>false</option>
      </select><span class="field-error" data-error-for="${prefix}.night_mode.enabled"></span>
    </label>
    <div class="field-row">
      ${textField(`${prefix}.night_mode.start`, "Night start (HH:MM)", night.start ?? "", "text")}
      ${textField(`${prefix}.night_mode.end`, "Night end (HH:MM)", night.end ?? "", "text")}
    </div>
    <span class="field-error" data-error-for="${prefix}.night_mode.start"></span>
    <span class="field-error" data-error-for="${prefix}.night_mode.end"></span>`;
}

function sensorForm(config={}, prefix) {
  return `${textField(`${prefix}.sampling_interval_s`, "Sampling interval (seconds)", config.sampling_interval_s ?? "", "number", {min:5,max:3600,step:"1"})}
    ${textField(`${prefix}.temperature_threshold_c`, "Temperature threshold (C)", config.temperature_threshold_c ?? "", "number", {step:"any"})}
    ${textField(`${prefix}.humidity_threshold_pct`, "Humidity threshold (%)", config.humidity_threshold_pct ?? "", "number", {step:"any",min:0,max:100})}`;
}

export function readConfigForm(form, type) {
  const value = name => form.elements.namedItem(name)?.value;
  if (type === "camera") {
    return {
      capture_interval_s:Number(value("config.capture_interval_s")),
      light_mode:value("config.light_mode"),
      upload_bandwidth_kbps:Number(value("config.upload_bandwidth_kbps")),
      night_mode:{
        enabled:value("config.night_mode.enabled") === "true",
        start:value("config.night_mode.start"),
        end:value("config.night_mode.end"),
      },
    };
  }
  return {
    sampling_interval_s:Number(value("config.sampling_interval_s")),
    temperature_threshold_c:Number(value("config.temperature_threshold_c")),
    humidity_threshold_pct:Number(value("config.humidity_threshold_pct")),
  };
}

export function validateUsable(type, config) {
  const errors = [];
  const requiredNumber = (path, number) => {
    if (!Number.isFinite(number)) errors.push({field:path,message:"must be a number"});
  };
  if (type === "camera") {
    requiredNumber("capture_interval_s", config.capture_interval_s);
    requiredNumber("upload_bandwidth_kbps", config.upload_bandwidth_kbps);
    if (!/^\d{2}:\d{2}$/.test(config.night_mode.start)) errors.push({field:"night_mode.start",message:"must be HH:MM"});
    if (!/^\d{2}:\d{2}$/.test(config.night_mode.end)) errors.push({field:"night_mode.end",message:"must be HH:MM"});
  } else {
    requiredNumber("sampling_interval_s", config.sampling_interval_s);
    requiredNumber("temperature_threshold_c", config.temperature_threshold_c);
    requiredNumber("humidity_threshold_pct", config.humidity_threshold_pct);
  }
  return errors;
}

export function mapFieldErrors(form, errors) {
  form.querySelectorAll("[data-error-for]").forEach(node => { node.textContent = ""; });
  const map = fieldErrorMap(errors);
  for (const [path,texts] of Object.entries(map)) {
    const nodes = [...form.querySelectorAll("[data-error-for]")].filter(node => node.dataset.errorFor === path);
    const text = texts.join("; ");
    nodes.forEach(node => { node.textContent = text; });
  }
}
