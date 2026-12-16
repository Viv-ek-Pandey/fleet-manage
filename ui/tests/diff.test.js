import test from "node:test";
import assert from "node:assert/strict";
import { configDiff, flatFields } from "../js/diff.js";

test("config diff reports nested field changes", () => {
  const before = {capture_interval_s:30,night_mode:{enabled:true,start:"22:00"}};
  const after = {capture_interval_s:30,night_mode:{enabled:false,start:"23:00"}};
  assert.deepEqual(configDiff(before,after), [
    {field:"night_mode.enabled",before:true,after:false},
    {field:"night_mode.start",before:"22:00",after:"23:00"},
  ]);
});

test("flatFields leaves scalar and nested paths", () => {
  assert.deepEqual(flatFields({sampling_interval_s:10,temperature_threshold_c:45.5}), {
    sampling_interval_s:10,
    temperature_threshold_c:45.5,
  });
});
