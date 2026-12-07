// MITM 中心（Repeater）前端 API 封装。独立于 api.ts 以避免膨胀——
// 复用 api.ts 的 http 传输层（自动带 JWT、统一 401/错误处理）。
import { http } from "@/lib/api";

// ---------------------------------------------------------------- 类型

export interface MitmHeader {
  n: string;
  v: string;
}

export interface MitmFlow {
  id: string;
  seq: number; // Burp 式自增编号（删除不回收，清空后从 1 重新开始）
  source: string;
  ts: number;
  durationMs?: number;
  method: string;
  scheme: string;
  host: string;
  port: number;
  path: string;
  query?: string;
  httpVersion: string;
  reqHeaders?: MitmHeader[];
  reqSize: number;
  status?: number;
  respHeaders?: MitmHeader[];
  respSize: number;
  tls?: unknown;
  timings?: unknown;
  error?: unknown;
  tags?: string[];
  note?: string;
  createdAt: number;
}

export interface MitmFlowBodies {
  reqRaw?: string;
  respRaw?: string;
  reqBody?: string;
  respBody?: string;
  reqRawBase64?: string;
  respRawBase64?: string;
  reqBodyBase64?: string;
  respBodyBase64?: string;
}

export interface MitmFlowDetail extends MitmFlow {
  bodies?: MitmFlowBodies;
}

export interface MitmFlowPage {
  items: MitmFlow[];
  nextCursor?: string;
  total: number;
  hasMore: boolean;
}

export interface MitmTab {
  id: string;
  name: string;
  rawRequest: string;
  scriptId?: string;
  highlights?: unknown;
  sortOrder: number;
  createdAt: number;
  updatedAt: number;
}

export interface MitmReplayHeader {
  name: string;
  value: string;
}

export interface MitmReplayResponse {
  flowId?: string;
  proto?: string;
  status?: number;
  reason?: string;
  headers?: MitmReplayHeader[];
  bodyText?: string;
  bodyBase64?: string;
  truncated: boolean;
  timings: { connectMs: number; tlsMs: number; ttfbMs: number; totalMs: number };
  error?: { code: string; message: string; detail?: string; retryable: boolean };
  warnings?: { code: string; message: string }[];
  durationMs: number;
}

export interface MitmEvidenceSource {
  key: string;
  label: string;
  url: string;
  note?: string;
}

export interface MitmProxyStatus {
  running: boolean;
  listen: string;
  caReady: boolean;
  captured: number;
  insecure: boolean;
  bypass: string[];
  skipStatic: boolean;
  defaultListen?: string;
}

export interface MitmEvidenceResponse {
  mode: string;
  url: string;
  reason?: string;
  status?: number;
  contentType?: string;
  fetchedAt: string;
  localTime: string;
  localZone: string;
  flowId?: string;
  snapshotId?: string;
  snapshotUrl?: string;
  timings: { connectMs: number; tlsMs: number; ttfbMs: number; totalMs: number };
  error?: { code: string; message: string; detail?: string; retryable: boolean };
}

// ---------------------------------------------------------------- API

const get = <T>(p: string) => http<T>(p);
const post = <T>(p: string, body?: unknown) =>
  http<T>(p, { method: "POST", body: body ? JSON.stringify(body) : undefined });
const patch = <T>(p: string, body?: unknown) =>
  http<T>(p, { method: "PATCH", body: body ? JSON.stringify(body) : undefined });
const del = <T>(p: string) => http<T>(p, { method: "DELETE" });

export const mitmApi = {
  // ---- 抓包代理控制（监听端口 → MITM 解密 → 抓包落 flows）----
  proxyStatus: () => get<MitmProxyStatus>("/mitm/proxy"),
  proxyStart: (listen?: string) => post<MitmProxyStatus>("/mitm/proxy/start", { listen }),
  proxyStop: () => post<MitmProxyStatus>("/mitm/proxy/stop", {}),
  proxyInsecure: (on: boolean) => post<MitmProxyStatus>("/mitm/proxy/insecure", { on }),
  proxyBypass: (host: string, on: boolean) => post<MitmProxyStatus>("/mitm/proxy/bypass", { host, on }),
  proxyCapturePolicy: (skipStatic: boolean) => post<MitmProxyStatus>("/mitm/proxy/capture-policy", { skipStatic }),

  // ---- flows ----
  listFlows: (
    q: {
      host?: string;
      method?: string;
      source?: string;
      search?: string;
      status?: string;
      cursor?: string;
      limit?: number;
    } = {},
  ) => {
    const p = new URLSearchParams();
    if (q.host) p.set("host", q.host);
    if (q.method) p.set("method", q.method);
    if (q.source) p.set("source", q.source);
    if (q.search) p.set("q", q.search);
    if (q.status) p.set("status", q.status);
    if (q.cursor) p.set("cursor", q.cursor);
    p.set("limit", String(q.limit ?? 50));
    return get<MitmFlowPage>(`/mitm/flows?${p.toString()}`);
  },
  getFlow: (id: string, withBodies = false) =>
    get<MitmFlowDetail>(`/mitm/flows/${encodeURIComponent(id)}${withBodies ? "?body=1" : ""}`),
  deleteFlow: (id: string) => del<void>(`/mitm/flows/${encodeURIComponent(id)}`),
  clearFlows: () =>
    http<{ deleted: number }>("/mitm/flows", { method: "DELETE", body: JSON.stringify({ confirm: true }) }),

  // ---- replay ----
  replay: (body: {
    raw: string;
    target?: { scheme: string; host: string; port: number };
    insecureTLS?: boolean;
    sni?: string;
    upstreamProxy?: string;
    save?: boolean;
  }) => post<MitmReplayResponse>("/mitm/replay", body),

  // ---- import ----
  import: (body: { format: "curl" | "har"; content: string; createTabs?: boolean }) =>
    post<{ tabs: MitmTab[]; requests: { raw: string; method: string; url: string }[]; warnings?: string[] }>(
      "/mitm/import",
      body,
    ),

  // ---- tabs ----
  listTabs: () => get<{ items: MitmTab[] }>("/mitm/tabs").then((r) => r.items ?? []),
  createTab: (body: { name?: string; rawRequest?: string }) => post<MitmTab>("/mitm/tabs", body),
  getTab: (id: string) => get<MitmTab>(`/mitm/tabs/${encodeURIComponent(id)}`),
  patchTab: (id: string, body: { name?: string; rawRequest?: string }) =>
    patch<MitmTab>(`/mitm/tabs/${encodeURIComponent(id)}`, body),
  deleteTab: (id: string) => del<void>(`/mitm/tabs/${encodeURIComponent(id)}`),

  // ---- evidence ----
  evidenceSources: () => get<{ items: MitmEvidenceSource[] }>("/mitm/evidence/sources").then((r) => r.items ?? []),
  evidence: (q: { url: string; mode?: string; allowScripts?: boolean; insecure?: boolean; record?: boolean }) => {
    const p = new URLSearchParams();
    p.set("url", q.url);
    if (q.mode) p.set("mode", q.mode);
    if (q.allowScripts) p.set("allowScripts", "1");
    if (q.insecure) p.set("insecure", "1");
    if (q.record === false) p.set("record", "0");
    return get<MitmEvidenceResponse>(`/mitm/evidence?${p.toString()}`);
  },
};
