import { flatFields } from "./diff.js";

export function reapplyMine(original, latest, unsaved) {
  const originalFlat = flatFields(original || {});
  const unsavedFlat = flatFields(unsaved || {});
  const result = structuredClone(latest || {});

  for (const [path, value] of Object.entries(unsavedFlat)) {
    if (!Object.prototype.hasOwnProperty.call(originalFlat, path) || JSON.stringify(originalFlat[path]) !== JSON.stringify(value)) {
      setAtPath(result, path, value);
    }
  }
  return result;
}

export function bothChangedFields(original, latest, unsaved) {
  const a = flatFields(original || {});
  const b = flatFields(latest || {});
  const c = flatFields(unsaved || {});
  return Object.keys(c).filter(path =>
    Object.prototype.hasOwnProperty.call(a,path) &&
    Object.prototype.hasOwnProperty.call(b,path) &&
    JSON.stringify(a[path]) !== JSON.stringify(c[path]) &&
    JSON.stringify(a[path]) !== JSON.stringify(b[path])
  );
}

export function setAtPath(object, path, value) {
  const parts = path.split(".");
  let cursor = object;
  for (let i=0;i<parts.length-1;i++) {
    if (!cursor[parts[i]] || typeof cursor[parts[i]] !== "object") cursor[parts[i]] = {};
    cursor = cursor[parts[i]];
  }
  cursor[parts[parts.length-1]] = value;
}
