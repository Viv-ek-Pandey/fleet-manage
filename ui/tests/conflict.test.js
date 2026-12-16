import test from "node:test";
import assert from "node:assert/strict";
import { reapplyMine, bothChangedFields } from "../js/conflict.js";

test("reapply mine overlays only fields changed locally", () => {
  const original = {capture_interval_s:30,light_mode:"auto",night_mode:{enabled:true,start:"22:00"}};
  const latest = {capture_interval_s:30,light_mode:"off",night_mode:{enabled:true,start:"22:00"}};
  const mine = {capture_interval_s:60,light_mode:"auto",night_mode:{enabled:true,start:"23:00"}};
  assert.deepEqual(reapplyMine(original,latest,mine), {
    capture_interval_s:60,
    light_mode:"off",
    night_mode:{enabled:true,start:"23:00"},
  });
});

test("both-changed fields include server and operator edits", () => {
  const original = {capture_interval_s:30,light_mode:"auto"};
  const latest = {capture_interval_s:45,light_mode:"off"};
  const mine = {capture_interval_s:60,light_mode:"on"};
  assert.deepEqual(bothChangedFields(original,latest,mine), ["capture_interval_s","light_mode"]);
});
