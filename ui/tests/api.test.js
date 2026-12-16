import test from "node:test";
import assert from "node:assert/strict";
import { api, ApiError } from "../js/api.js";

test("update config sends If-Match and X-User", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (url, options) => {
    assert.equal(url, "/api/v1/devices/cam-01/config");
    assert.equal(options.method, "PUT");
    assert.equal(new Headers(options.headers).get("If-Match"), '"7"');
    assert.equal(new Headers(options.headers).get("X-User"), "alice");
    assert.deepEqual(JSON.parse(options.body), {config:{capture_interval_s:30},message:"test"});
    return new Response(JSON.stringify({version:8,config:{capture_interval_s:30}}), {status:201,headers:{"Content-Type":"application/json"}});
  };
  try {
    const result = await api.updateConfig("cam-01", 7, {config:{capture_interval_s:30},message:"test"}, "alice");
    assert.equal(result.version, 8);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("API client parses problem JSON", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => new Response(JSON.stringify({status:409,code:"version_conflict",detail:"stale",current:{version:8}}), {
    status:409, headers:{"Content-Type":"application/problem+json"},
  });
  try {
    await assert.rejects(() => api.getDevice("cam-01"), error => {
      assert.ok(error instanceof ApiError);
      assert.equal(error.status, 409);
      assert.equal(error.problem.code, "version_conflict");
      assert.equal(error.problem.current.version, 8);
      return true;
    });
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("history requests use limit and next_before cursor", async () => {
  const originalFetch = globalThis.fetch;
  const urls = [];
  globalThis.fetch = async url => {
    urls.push(url);
    return new Response(JSON.stringify({items:[{version:3}],next_before:2}), {status:200,headers:{"Content-Type":"application/json"}});
  };
  try {
    await api.listVersions("cam-01",20);
    await api.listVersions("cam-01",20,2);
    assert.equal(urls[0], "/api/v1/devices/cam-01/versions?limit=20");
    assert.equal(urls[1], "/api/v1/devices/cam-01/versions?limit=20&before=2");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("rollback sends target version and If-Match", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (url, options) => {
    assert.equal(url, "/api/v1/devices/cam-01/rollback");
    assert.equal(new Headers(options.headers).get("If-Match"), '"7"');
    assert.equal(new Headers(options.headers).get("X-User"), "bob");
    assert.deepEqual(JSON.parse(options.body), {to_version:3,message:"Rollback"});
    return new Response(JSON.stringify({version:8}), {status:201});
  };
  try {
    await api.rollback("cam-01",7,3,"Rollback","bob");
  } finally {
    globalThis.fetch = originalFetch;
  }
});
