"use strict";
var __defProp = Object.defineProperty;
var __getOwnPropDesc = Object.getOwnPropertyDescriptor;
var __getOwnPropNames = Object.getOwnPropertyNames;
var __hasOwnProp = Object.prototype.hasOwnProperty;
var __export = (target, all) => {
  for (var name in all)
    __defProp(target, name, { get: all[name], enumerable: true });
};
var __copyProps = (to, from, except, desc) => {
  if (from && typeof from === "object" || typeof from === "function") {
    for (let key of __getOwnPropNames(from))
      if (!__hasOwnProp.call(to, key) && key !== except)
        __defProp(to, key, { get: () => from[key], enumerable: !(desc = __getOwnPropDesc(from, key)) || desc.enumerable });
  }
  return to;
};
var __toCommonJS = (mod) => __copyProps(__defProp({}, "__esModule", { value: true }), mod);

// src/index.ts
var index_exports = {};
__export(index_exports, {
  SimpleBaseError: () => SimpleBaseError,
  createClient: () => createClient
});
module.exports = __toCommonJS(index_exports);

// src/errors.ts
var SimpleBaseError = class extends Error {
  constructor(opts) {
    super(opts.message);
    this.name = "SimpleBaseError";
    this.status = opts.status;
    this.code = opts.code;
    this.requestId = opts.requestId;
    this.details = opts.details;
  }
};
function errorFromResponse(status, body, requestId) {
  const b = body && typeof body === "object" ? body : {};
  const errObj = b.error && typeof b.error === "object" ? b.error : b;
  const code = String(errObj.code || b.code || "http_error");
  const message = String(errObj.message || b.message || `HTTP ${status}`);
  const bodyRequestId = typeof b.request_id === "string" ? b.request_id : typeof errObj.request_id === "string" ? errObj.request_id : void 0;
  const rid = requestId || bodyRequestId;
  return new SimpleBaseError({ message, status, code, requestId: rid, details: body });
}

// src/http.ts
function joinUrl(base, path) {
  const b = base.replace(/\/+$/, "");
  const p = path.startsWith("/") ? path : `/${path}`;
  return `${b}${p}`;
}
function buildQuery(query) {
  if (!query) return "";
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) {
    if (v === void 0 || v === null) continue;
    sp.set(k, String(v));
  }
  const s = sp.toString();
  return s ? `?${s}` : "";
}
function createHttpClient(opts) {
  const baseUrl = opts.url.replace(/\/+$/, "");
  const f = opts.fetch ?? fetch;
  const credential = opts.endUserToken || opts.apiKey || "";
  return {
    baseUrl,
    projectId: opts.projectId,
    async request(method, path, req = {}) {
      const url = joinUrl(baseUrl, path) + buildQuery(req.query);
      const headers = {
        Authorization: `Bearer ${credential}`,
        Accept: "application/json",
        ...opts.headers || {},
        ...req.headers || {}
      };
      let body;
      if (req.formData) {
        body = req.formData;
      } else if (req.body !== void 0) {
        headers["Content-Type"] = "application/json";
        body = JSON.stringify(req.body);
      }
      let res;
      try {
        res = await f(url, { method, headers, body });
      } catch (e) {
        throw new SimpleBaseError({
          message: e instanceof Error ? e.message : "network error",
          status: 0,
          code: "network_error"
        });
      }
      const requestId = res.headers.get("x-request-id") || void 0;
      const text = await res.text();
      let parsed = void 0;
      if (text) {
        try {
          parsed = JSON.parse(text);
        } catch {
          parsed = { message: text };
        }
      }
      if (!res.ok) {
        throw errorFromResponse(res.status, parsed, requestId);
      }
      if (res.status === 204 || text === "") {
        return void 0;
      }
      return parsed;
    },
    async requestRaw(method, path, req = {}) {
      const url = joinUrl(baseUrl, path) + buildQuery(req.query);
      const headers = {
        Authorization: `Bearer ${credential}`,
        ...opts.headers || {},
        ...req.headers || {}
      };
      let res;
      try {
        res = await f(url, { method, headers, body: req.body });
      } catch (e) {
        throw new SimpleBaseError({
          message: e instanceof Error ? e.message : "network error",
          status: 0,
          code: "network_error"
        });
      }
      if (!res.ok) {
        const requestId = res.headers.get("x-request-id") || void 0;
        const text = await res.text();
        let parsed = { message: text };
        try {
          parsed = text ? JSON.parse(text) : void 0;
        } catch {
        }
        throw errorFromResponse(res.status, parsed, requestId);
      }
      return res;
    }
  };
}
function projectPath(projectId, suffix) {
  const s = suffix.startsWith("/") ? suffix : `/${suffix}`;
  return `/v1/projects/${encodeURIComponent(projectId)}${s}`;
}

// src/databases.ts
function createDatabasesApi(http) {
  const base = (s) => projectPath(http.projectId, s);
  return {
    list(opts) {
      return http.request("GET", base("/databases"), {
        query: { limit: opts?.limit, cursor: opts?.cursor }
      });
    },
    get(databaseId) {
      return http.request("GET", base(`/databases/${encodeURIComponent(databaseId)}`));
    },
    create(input) {
      return http.request("POST", base("/databases"), { body: input });
    },
    remove(databaseId) {
      return http.request("DELETE", base(`/databases/${encodeURIComponent(databaseId)}`));
    },
    schema(databaseId) {
      return http.request("GET", base(`/databases/${encodeURIComponent(databaseId)}/schema`));
    },
    createTable(databaseId, table) {
      return http.request("POST", base(`/databases/${encodeURIComponent(databaseId)}/schema/tables`), { body: table });
    },
    addColumn(databaseId, column) {
      return http.request("POST", base(`/databases/${encodeURIComponent(databaseId)}/schema/columns`), { body: column });
    }
  };
}

// src/sql.ts
function createSqlApi(http, databaseId) {
  const db = encodeURIComponent(databaseId);
  const p = (suffix) => projectPath(http.projectId, `/databases/${db}${suffix}`);
  return {
    query(sql, args = [], opts) {
      if (!sql?.trim()) throw new Error("sql is required");
      return http.request("POST", p("/query"), {
        body: { sql, args, max_rows: opts?.maxRows }
      });
    },
    execute(sql, args = []) {
      if (!sql?.trim()) throw new Error("sql is required");
      return http.request("POST", p("/execute"), { body: { sql, args } });
    },
    batch(statements, opts) {
      return http.request("POST", p("/batch"), {
        body: {
          statements: statements.map((s) => ({ sql: s.sql, args: s.args ?? [] })),
          transactional: opts?.transactional ?? true
        }
      });
    }
  };
}

// src/collections.ts
var NAME_RE = /^[A-Za-z][A-Za-z0-9_]{0,62}$/;
function assertCollectionName(name) {
  if (!NAME_RE.test(name)) throw new Error(`invalid collection name: ${name}`);
}
function createCollectionsApi(http, databaseId) {
  const db = encodeURIComponent(databaseId);
  const root = () => projectPath(http.projectId, `/databases/${db}/data/collections`);
  function collection(name) {
    assertCollectionName(name);
    const base = `${root()}/${encodeURIComponent(name)}`;
    const document = (id) => `${base}/documents/${encodeURIComponent(id)}`;
    return {
      list(options = {}) {
        return http.request("GET", base, { query: { ...options, fields: options.fields?.join(","), count: options.count ? 1 : void 0 } });
      },
      async import(options) {
        const response = await http.requestRaw("POST", `${base}/import`, {
          query: { dry_run: options.dryRun ? 1 : void 0 },
          headers: { "Content-Type": options.format === "csv" ? "text/csv" : "application/x-ndjson" },
          body: options.body
        });
        return await response.json();
      },
      export(options) {
        return http.requestRaw("GET", `${base}/export`, {
          query: { format: options.format, filter: options.filter, sort: options.sort, fields: options.fields?.join(",") },
          headers: { Accept: options.format === "csv" ? "text/csv" : "application/x-ndjson" }
        });
      },
      get(id) {
        return http.request("GET", document(id));
      },
      insert(doc) {
        return http.request("POST", `${base}/documents`, { body: doc });
      },
      update(id, doc) {
        return http.request("PUT", document(id), { body: doc });
      },
      patch(id, doc) {
        return http.request("PATCH", document(id), { body: doc });
      },
      batch(documents) {
        return http.request("POST", `${base}/documents/batch`, { body: { documents } });
      },
      async remove(id) {
        await http.request("DELETE", document(id));
      },
      async truncate() {
        await http.request("DELETE", base);
      },
      getSchema() {
        return http.request("GET", `${base}/meta`);
      },
      putSchema(schema) {
        return http.request("PUT", `${base}/meta`, { body: schema });
      },
      dryRunSchema(schema) {
        return http.request("PUT", `${base}/meta`, { query: { dry_run: 1 }, body: schema });
      },
      dryRunView(query) {
        return http.request("POST", `${root()}/meta/dry-run-view`, { body: { name, query } });
      },
      async deleteSchema() {
        await http.request("DELETE", `${base}/meta`);
      }
    };
  }
  return {
    list() {
      return http.request("GET", root());
    },
    async create(name) {
      assertCollectionName(name);
      await http.request("POST", root(), { body: { name } });
    },
    collection
  };
}

// src/storage.ts
function toBlob(body, contentType) {
  if (typeof Blob !== "undefined" && body instanceof Blob) return body;
  if (typeof body === "string") {
    return new Blob([body], { type: contentType || "text/plain" });
  }
  if (body instanceof ArrayBuffer) {
    return new Blob([body], { type: contentType || "application/octet-stream" });
  }
  if (ArrayBuffer.isView(body)) {
    const view = body;
    const copy = new Uint8Array(view.byteLength);
    copy.set(new Uint8Array(view.buffer, view.byteOffset, view.byteLength));
    return new Blob([copy], { type: contentType || "application/octet-stream" });
  }
  return new Blob([body], { type: contentType });
}
function createStorageApi(http) {
  const objects = () => projectPath(http.projectId, "/s3/objects");
  const presignPath = () => projectPath(http.projectId, "/s3/presign");
  return {
    list(opts) {
      return http.request("GET", objects(), {
        query: {
          prefix: opts?.prefix,
          refresh: opts?.refresh ? 1 : void 0
        }
      });
    },
    upload(key, body, opts) {
      const fd = new FormData();
      fd.set("key", key);
      const blob = toBlob(body, opts?.contentType);
      const filename = opts?.filename || key.split("/").pop() || "file";
      fd.set("file", blob, filename);
      return http.request("POST", objects(), { formData: fd });
    },
    remove(key) {
      return http.request("DELETE", objects(), { query: { key } });
    },
    presign(key) {
      return http.request("GET", presignPath(), { query: { key } });
    },
    getSite() {
      return http.request("GET", projectPath(http.projectId, "/s3/site"));
    },
    listPublic() {
      return http.request("GET", projectPath(http.projectId, "/s3/public"));
    },
    setPublic(input) {
      return http.request("PUT", projectPath(http.projectId, "/s3/public"), { body: input });
    }
  };
}

// src/sandboxes.ts
function createSandboxesApi(http) {
  const base = projectPath(http.projectId, "/sandboxes");
  const resource = (id) => `${base}/${encodeURIComponent(id)}`;
  const content = (id) => `${resource(id)}/files/content`;
  const listPage = (opts = {}) => http.request("GET", base, {
    query: { status: opts.status, source: opts.source, limit: opts.limit, cursor: opts.cursor }
  });
  return {
    capabilities: () => http.request("GET", `${base}/capabilities`),
    async list(opts = {}) {
      return (await listPage(opts)).sandboxes;
    },
    listPage,
    create: (input, key) => http.request("POST", base, { body: input, headers: key ? { "Idempotency-Key": key } : void 0 }),
    get: (id, refresh = false) => http.request("GET", resource(id), { query: refresh ? { refresh: 1 } : void 0 }),
    update: (id, input) => http.request("PATCH", resource(id), { body: input }),
    delete: (id) => http.request("DELETE", resource(id)),
    start: (id) => http.request("POST", `${resource(id)}/start`),
    stop: (id) => http.request("POST", `${resource(id)}/stop`),
    exec: (id, input) => http.request("POST", `${resource(id)}/exec`, { body: input }),
    run: (input) => http.request("POST", `${base}/run`, { body: input }),
    files: {
      async list(id, path = "/workspace") {
        const res = await http.request("GET", `${resource(id)}/files`, { query: { path } });
        return res.entries;
      },
      read: (id, path) => http.request("GET", content(id), { query: { path } }),
      write: (id, path, text) => http.request("PUT", content(id), { query: { path }, body: { content: text } }),
      remove: (id, path) => http.request("DELETE", content(id), { query: { path } })
    }
  };
}

// src/kv.ts
function createKvApi(http) {
  return {
    exec(argv) {
      if (argv.length === 0) throw new Error("kv command is required");
      return http.request("POST", projectPath(http.projectId, "/kv"), {
        body: { type: "cmd", argvs: argv }
      });
    }
  };
}

// src/functions.ts
function createFunctionsApi(http) {
  const base = (name = "") => projectPath(http.projectId, `/gofunctions${name ? `/${encodeURIComponent(name)}` : ""}`);
  const versionPath = (name, version, suffix = "") => `${base(name)}/versions/${encodeURIComponent(String(version))}${suffix}`;
  return {
    list: () => http.request("GET", base()),
    get: (name) => http.request("GET", base(name)),
    create(name, source, description, opts) {
      return http.request("POST", base(), {
        body: { name, source, description, activate: opts?.activate ?? true }
      });
    },
    update: (name, description) => http.request("PATCH", base(name), { body: { description } }),
    async remove(name) {
      await http.request("DELETE", base(name));
    },
    versions: {
      list: (name) => http.request("GET", `${base(name)}/versions`),
      get: (name, version) => http.request("GET", versionPath(name, version)),
      create(name, source, note, opts) {
        return http.request("POST", `${base(name)}/versions`, {
          body: { source, note, activate: opts?.activate ?? false }
        });
      },
      activate: (name, version) => http.request("POST", versionPath(name, version, "/activate"), { body: {} })
    },
    test(name, version, exportName, body = {}) {
      return http.request("POST", versionPath(name, version, "/test"), {
        body: { function_name: exportName, body }
      });
    },
    invoke(name, exportName, body = {}) {
      const path = `/go/${encodeURIComponent(http.projectId)}/${encodeURIComponent(name)}/${encodeURIComponent(exportName)}`;
      return http.request("POST", path, { body });
    }
  };
}

// src/cronJobs.ts
function createCronJobsApi(http) {
  const base = (id = "") => projectPath(http.projectId, `/cron-jobs${id ? `/${encodeURIComponent(id)}` : ""}`);
  return {
    list: () => http.request("GET", base()),
    get: (id) => http.request("GET", base(id)),
    create: (input) => http.request("POST", base(), { body: input }),
    update: (id, input) => http.request("PATCH", base(id), { body: input }),
    async remove(id) {
      await http.request("DELETE", base(id));
    },
    runs: (id) => http.request("GET", `${base(id)}/runs`),
    trigger: (id) => http.request("POST", `${base(id)}/trigger`, { body: {} })
  };
}

// src/triggers.ts
function createTriggersApi(http) {
  const base = (id = "") => projectPath(http.projectId, `/function-triggers${id ? `/${encodeURIComponent(id)}` : ""}`);
  return {
    list: () => http.request("GET", base()),
    create: (input) => http.request("POST", base(), { body: input }),
    update: (id, patch) => http.request("PATCH", base(id), { body: patch }),
    async remove(id) {
      await http.request("DELETE", base(id));
    },
    async invoke(id, body) {
      await http.request("POST", `${base(id)}/invoke`, { body });
    }
  };
}

// src/logs.ts
function createLogsApi(http) {
  const base = (suffix) => projectPath(http.projectId, `/logs${suffix}`);
  return {
    search: (opts) => http.request("GET", base(""), {
      query: {
        level: opts?.level,
        q: opts?.q,
        limit: opts?.limit,
        from: opts?.from?.toISOString(),
        to: opts?.to?.toISOString()
      }
    }),
    stats: (opts) => http.request("GET", base("/stats"), {
      query: {
        group_by: opts?.groupBy,
        from: opts?.from?.toISOString(),
        to: opts?.to?.toISOString()
      }
    }),
    getRetention: () => http.request("GET", base("/retention")),
    setRetention: (days) => http.request("PUT", base("/retention"), { body: { keep_days: days } })
  };
}

// src/backups.ts
function createBackupsApi(http) {
  const base = (id = "") => projectPath(http.projectId, `/backups${id ? `/${encodeURIComponent(id)}` : ""}`);
  return {
    list: () => http.request("GET", base()),
    create: () => http.request("POST", base(), { body: {} }),
    async remove(id) {
      await http.request("DELETE", base(id));
    },
    async restore(id) {
      await http.request("POST", `${base(id)}/restore`, { body: {} });
    }
  };
}

// src/migrations.ts
function createMigrationsApi(http) {
  return {
    status: () => http.request("GET", projectPath(http.projectId, "/migrations/status")),
    plan: () => http.request("GET", projectPath(http.projectId, "/migrations/plan"))
  };
}

// src/projects.ts
function createProjectsApi(http) {
  return {
    list: () => http.request("GET", "/v1/projects"),
    create: (input) => http.request("POST", "/v1/projects", { body: input })
  };
}

// src/apiKeys.ts
function createAPIKeysApi(http) {
  const base = (id = "") => projectPath(http.projectId, `/api-keys${id ? `/${encodeURIComponent(id)}` : ""}`);
  return {
    list: () => http.request("GET", base()),
    create: (permissions) => http.request("POST", base(), { body: { permissions } }),
    async revoke(id) {
      await http.request("DELETE", base(id));
    }
  };
}

// src/users.ts
function createUsersApi(http) {
  const base = (id = "") => `/v1/users${id ? `/${encodeURIComponent(id)}` : ""}`;
  return {
    list: (opts) => http.request("GET", base(), { query: { limit: opts?.limit, cursor: opts?.cursor } }),
    get: (id) => http.request("GET", base(id)),
    create: (input) => http.request("POST", base(), { body: input }),
    update: (id, input) => http.request("PATCH", base(id), { body: input }),
    async remove(id) {
      await http.request("DELETE", base(id));
    }
  };
}

// src/settings.ts
function createSettingsApi(http) {
  const base = (suffix) => projectPath(http.projectId, suffix);
  return {
    getSettings: () => http.request("GET", base("/settings")),
    putSettings: (settings) => http.request("PUT", base("/settings"), { body: settings }),
    getQuota: () => http.request("GET", base("/quota")),
    listAudit: (opts) => http.request("GET", base("/audit"), { query: { limit: opts?.limit } })
  };
}

// src/endUsers.ts
function oauthError(code, message) {
  return new SimpleBaseError({ code, message, status: 400 });
}
function storage(kind) {
  try {
    return globalThis[kind];
  } catch {
    return void 0;
  }
}
function requireSessionStorage() {
  const value = storage("sessionStorage");
  if (!value) throw oauthError("oauth2_state_storage_unavailable", "sessionStorage is required for OAuth2 login");
  return value;
}
function sessionExpired(session, now) {
  if (!session) return true;
  const stored = session;
  if (typeof stored.expires_at === "number") return stored.expires_at <= now;
  return false;
}
function parseOAuthMessage(value) {
  if (!value || typeof value !== "object") return null;
  const message = value;
  if (message.type !== "simplebase.oauth2") return null;
  return {
    type: "simplebase.oauth2",
    state: typeof message.state === "string" ? message.state : void 0,
    login_code: typeof message.login_code === "string" ? message.login_code : void 0,
    error: typeof message.error === "string" ? message.error : void 0
  };
}
function createEndUsersApi(http) {
  const sessionKey = `simplebase:end-user-session:v1:${http.baseUrl}:${http.projectId}`;
  const stateKey = `simplebase:oauth2-state:v1:${http.baseUrl}:${http.projectId}`;
  const channelName = `simplebase:oauth2:v1:${http.baseUrl}:${http.projectId}`;
  const session = {
    save(value) {
      const stored = { ...value, expires_at: Date.now() + value.expires_in * 1e3 };
      storage("localStorage")?.setItem(sessionKey, JSON.stringify(stored));
    },
    get() {
      const raw = storage("localStorage")?.getItem(sessionKey);
      if (!raw) return null;
      try {
        const value = JSON.parse(raw);
        if (sessionExpired(value, Date.now())) {
          storage("localStorage")?.removeItem(sessionKey);
          return null;
        }
        return value;
      } catch {
        storage("localStorage")?.removeItem(sessionKey);
        return null;
      }
    },
    clear() {
      storage("localStorage")?.removeItem(sessionKey);
    },
    isExpired(value) {
      return sessionExpired(value === void 0 ? session.get() : value, Date.now());
    }
  };
  function rememberState(state) {
    requireSessionStorage().setItem(stateKey, state);
  }
  function assertState(state) {
    const expected = requireSessionStorage().getItem(stateKey);
    if (!expected || expected !== state) {
      throw oauthError("oauth2_state_mismatch", "OAuth2 state does not match the login started by this browser");
    }
  }
  async function exchange(input) {
    assertState(input.state);
    const result = await http.request("POST", projectPath(http.projectId, "/end-users/oauth2/exchange"), {
      body: { login_code: input.loginCode, state: input.state }
    });
    requireSessionStorage().removeItem(stateKey);
    session.save(result);
    return result;
  }
  async function start(provider, options) {
    const result = await http.request("POST", projectPath(http.projectId, "/end-users/oauth2/start"), {
      body: { provider, return_url: options.returnUrl }
    });
    rememberState(result.state);
    return result;
  }
  function broadcastResult(message) {
    if (typeof BroadcastChannel === "undefined") return;
    const channel = new BroadcastChannel(channelName);
    channel.postMessage(message);
    channel.close();
  }
  async function completeRedirect() {
    if (typeof window === "undefined") return null;
    const params = new URLSearchParams(window.location.hash.replace(/^#/, ""));
    const state = params.get("state");
    const loginCode = params.get("login_code");
    const providerError = params.get("error");
    if (!state && !loginCode && !providerError) return null;
    if (providerError) {
      broadcastResult({ type: "simplebase.oauth2", state: state || void 0, error: providerError });
      throw oauthError(providerError, "OAuth2 provider rejected the login");
    }
    if (!state || !loginCode) throw oauthError("oauth2_callback_invalid", "OAuth2 callback fragment is incomplete");
    assertState(state);
    const result = await exchange({ loginCode, state });
    window.history.replaceState(null, "", `${window.location.pathname}${window.location.search}`);
    broadcastResult({ type: "simplebase.oauth2", state, login_code: loginCode });
    return result;
  }
  async function signInWithPopup(provider, options) {
    if (typeof window === "undefined") throw oauthError("oauth2_browser_required", "Popup login requires a browser");
    const started = await start(provider, options);
    const popup = window.open(started.auth_url, "simplebase-oauth2", "popup,width=600,height=700");
    if (!popup) {
      requireSessionStorage().removeItem(stateKey);
      throw oauthError("oauth2_popup_blocked", "The browser blocked the OAuth2 popup");
    }
    const expectedOrigin = new URL(http.baseUrl).origin;
    return await new Promise((resolve, reject) => {
      let channel;
      let settled = false;
      const cleanup = () => {
        window.removeEventListener("message", onMessage);
        channel?.removeEventListener("message", onChannelMessage);
        channel?.close();
      };
      const finish = (action) => {
        if (settled) return;
        settled = true;
        cleanup();
        popup.close();
        action();
      };
      const accept = (message, origin) => {
        if (!message || origin !== void 0 && origin !== expectedOrigin || message.state !== started.state) return;
        if (message.error) {
          finish(() => reject(oauthError(message.error || "oauth2_failed", "OAuth2 login failed")));
          return;
        }
        if (!message.login_code) return;
        const loginCode = message.login_code;
        finish(() => {
          exchange({ loginCode, state: started.state }).then(resolve).catch(reject);
        });
      };
      function onMessage(event) {
        accept(parseOAuthMessage(event.data), event.origin);
      }
      function onChannelMessage(event) {
        accept(parseOAuthMessage(event.data));
      }
      window.addEventListener("message", onMessage);
      if (typeof BroadcastChannel !== "undefined") {
        channel = new BroadcastChannel(channelName);
        channel.addEventListener("message", onChannelMessage);
      }
    });
  }
  return {
    authMethods() {
      return http.request("GET", projectPath(http.projectId, "/end-users/auth-methods"));
    },
    me() {
      return http.request("GET", projectPath(http.projectId, "/end-users/me"));
    },
    oauth2: { start, exchange, signInWithPopup, completeRedirect },
    session
  };
}

// src/client.ts
function requireDbId(id, action) {
  if (!id) {
    throw new SimpleBaseError({
      message: `${action} requires databaseId \u2014 pass createClient({ databaseId }) or use client.database(id)`,
      status: 0,
      code: "database_id_required"
    });
  }
  return id;
}
function createClient(opts) {
  if (!opts?.url) throw new Error("url is required");
  if (!opts?.apiKey && !opts?.endUserToken) throw new Error("apiKey or endUserToken is required");
  if (!opts?.projectId) throw new Error("projectId is required");
  const http = createHttpClient(opts);
  const databases = createDatabasesApi(http);
  const storage2 = createStorageApi(http);
  let defaultDatabaseId = opts.databaseId;
  const database = (id) => {
    const sql = createSqlApi(http, id);
    const collections = createCollectionsApi(http, id);
    return {
      id,
      sql,
      collections,
      collection: (name) => collections.collection(name)
    };
  };
  const client = {
    projectId: opts.projectId,
    url: http.baseUrl,
    databases,
    storage: storage2,
    sandboxes: createSandboxesApi(http),
    kv: createKvApi(http),
    functions: createFunctionsApi(http),
    cronJobs: createCronJobsApi(http),
    triggers: createTriggersApi(http),
    logs: createLogsApi(http),
    backups: createBackupsApi(http),
    migrations: createMigrationsApi(http),
    projects: createProjectsApi(http),
    apiKeys: createAPIKeysApi(http),
    users: createUsersApi(http),
    settings: createSettingsApi(http),
    endUsers: createEndUsersApi(http),
    asEndUser(session) {
      return createClient({ ...opts, apiKey: void 0, endUserToken: session.token });
    },
    get sql() {
      return createSqlApi(http, requireDbId(defaultDatabaseId, "sql"));
    },
    get collections() {
      return createCollectionsApi(http, requireDbId(defaultDatabaseId, "collections"));
    },
    collection(name) {
      return createCollectionsApi(http, requireDbId(defaultDatabaseId, "collection")).collection(name);
    },
    database,
    raw: {
      request: http.request.bind(http)
    }
  };
  return client;
}
// Annotate the CommonJS export names for ESM import in node:
0 && (module.exports = {
  SimpleBaseError,
  createClient
});
//# sourceMappingURL=index.cjs.map