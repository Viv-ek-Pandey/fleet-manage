import test from "node:test";
import assert from "node:assert/strict";
import { renderConfigForm, fieldErrorMap, validateUsable } from "../js/forms.js";

test("camera form renders camera fields", () => {
  const html = renderConfigForm("camera",{capture_interval_s:30,light_mode:"auto",upload_bandwidth_kbps:512,night_mode:{enabled:true,start:"22:00",end:"05:00"}});
  assert.match(html,/capture_interval_s/);
  assert.match(html,/night_mode\.start/);
  assert.doesNotMatch(html,/sampling_interval_s/);
});

test("sensor form renders sensor fields", () => {
  const html = renderConfigForm("sensor",{sampling_interval_s:10,temperature_threshold_c:45.5,humidity_threshold_pct:80});
  assert.match(html,/sampling_interval_s/);
  assert.match(html,/temperature_threshold_c/);
  assert.doesNotMatch(html,/capture_interval_s/);
});

test("field errors are grouped by dotted API path", () => {
  assert.deepEqual(fieldErrorMap([
    {field:"night_mode.start",message:"must be HH:MM"},
    {field:"night_mode.start",message:"invalid hour"},
  ]), {"night_mode.start":["must be HH:MM","invalid hour"]});
});

test("client usability validation is basic and does not encode server ranges", () => {
  assert.deepEqual(validateUsable("sensor",{
    sampling_interval_s:NaN,
    temperature_threshold_c:NaN,
    humidity_threshold_pct:NaN,
  }).map(error=>error.field).sort(), ["humidity_threshold_pct","sampling_interval_s","temperature_threshold_c"]);
});
