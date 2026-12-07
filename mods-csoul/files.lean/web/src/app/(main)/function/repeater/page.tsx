"use client";

import * as React from "react";

import { DownloadIcon, Loader2Icon, PlusIcon, SendIcon, ShieldOffIcon, UploadIcon, XIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { type MitmReplayResponse, type MitmTab, mitmApi } from "@/lib/mitm";
import { cn } from "@/lib/utils";

function statusTone(status: number) {
  if (status >= 500) return "text-red-500";
  if (status >= 400) return "text-amber-500";
  if (status >= 300) return "text-blue-500";
  if (status >= 200) return "text-emerald-500";
  return "text-muted-foreground";
}

// 从 raw 报文里尽力提取 Host 头（仅用于回填目标栏提示）。
function hostFromRaw(raw: string): string {
  const lines = raw.split(/\r?\n/);
  for (const line of lines) {
    const m = line.match(/^host\s*:\s*(.+)$/i);
    if (m) return m[1].trim();
  }
  return "";
}

export default function RepeaterPage() {
  const [tabs, setTabs] = React.useState<MitmTab[]>([]);
  const [activeId, setActiveId] = React.useState<string | null>(null);
  const [raw, setRaw] = React.useState("");
  const [scheme, setScheme] = React.useState("https");
  const [host, setHost] = React.useState("");
  const [insecure, setInsecure] = React.useState(true);
  const [sending, setSending] = React.useState(false);
  const [response, setResponse] = React.useState<MitmReplayResponse | null>(null);
  const [importOpen, setImportOpen] = React.useState(false);
  const [importText, setImportText] = React.useState("");
  const [importFormat, setImportFormat] = React.useState<"curl" | "har">("curl");

  const saveTimer = React.useRef<ReturnType<typeof setTimeout> | null>(null);

  // 加载标签页
  React.useEffect(() => {
    mitmApi
      .listTabs()
      .then((items) => {
        setTabs(items);
        if (items.length > 0) setActiveId(items[0].id);
      })
      .catch(() => {
        // 首次进入无标签，忽略
      });
  }, []);

  // 切换激活标签页：先保存当前 draft，再加载新标签页
  const switchTab = (id: string) => {
    if (activeId === id) return;
    persistDraft(activeId);
    setActiveId(id);
    const t = tabs.find((x) => x.id === id);
    if (t) {
      setRaw(t.rawRequest ?? "");
      setResponse(null);
      const h = hostFromRaw(t.rawRequest ?? "");
      if (h) setHost(h);
    }
  };

  const persistDraft = (id: string | null) => {
    if (!id) return;
    const t = tabs.find((x) => x.id === id);
    if (t && t.rawRequest !== raw) {
      mitmApi.patchTab(id, { rawRequest: raw }).catch(() => undefined);
    }
  };

  const scheduleSave = () => {
    if (saveTimer.current) clearTimeout(saveTimer.current);
    saveTimer.current = setTimeout(() => persistDraft(activeId), 500);
  };

  const createTab = async () => {
    const tab = await mitmApi.createTab({ name: "请求", rawRequest: "" });
    setTabs((prev) => [...prev, tab]);
    setActiveId(tab.id);
    setRaw("");
    setResponse(null);
  };

  const closeTab = async (id: string) => {
    await mitmApi.deleteTab(id).catch(() => undefined);
    const next = tabs.filter((t) => t.id !== id);
    setTabs(next);
    if (activeId === id) {
      const n = next[0] ?? null;
      setActiveId(n?.id ?? null);
      setRaw(n?.rawRequest ?? "");
      setResponse(null);
    }
  };

  const send = async () => {
    if (!raw.trim()) {
      toast.error("请求报文为空");
      return;
    }
    persistDraft(activeId);
    setSending(true);
    setResponse(null);
    try {
      const res = await mitmApi.replay({
        raw,
        target: host ? { scheme, host, port: 0 } : undefined,
        insecureTLS: insecure,
      });
      setResponse(res);
    } catch (e) {
      toast.error((e as Error).message ?? "发送失败");
    } finally {
      setSending(false);
    }
  };

  const doImport = async () => {
    if (!importText.trim()) return;
    try {
      const res = await mitmApi.import({ format: importFormat, content: importText, createTabs: true });
      setTabs((prev) => [...prev, ...res.tabs]);
      if (res.tabs.length > 0) {
        setActiveId(res.tabs[0].id);
        setRaw(res.tabs[0].rawRequest ?? "");
        setResponse(null);
      }
      if (res.warnings?.length) {
        toast.warning(res.warnings.join("；"));
      } else {
        toast.success(`导入 ${res.requests.length} 条请求`);
      }
      setImportOpen(false);
      setImportText("");
    } catch (e) {
      toast.error((e as Error).message ?? "导入失败");
    }
  };

  const resp = response;
  const status = resp?.status;

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      {/* Header */}
      <div className="flex items-center justify-between gap-4">
        <div className="flex items-center gap-2">
          <SendIcon className="h-5 w-5 text-muted-foreground" />
          <h1 className="font-semibold text-xl tracking-tight">请求重放</h1>
          <Badge variant="secondary">Repeater</Badge>
        </div>
        <Button variant="outline" size="sm" className="h-8" onClick={() => setImportOpen(true)}>
          <UploadIcon className="size-4" />
          导入
        </Button>
      </div>

      {/* 标签页栏 */}
      <div className="flex flex-wrap items-center gap-1">
        {tabs.map((t) => (
          <div
            key={t.id}
            className={cn(
              "group flex items-center gap-1 rounded-t-md border border-b-0 px-2 py-1 text-sm",
              t.id === activeId
                ? "bg-background font-medium text-foreground"
                : "bg-muted/50 text-muted-foreground hover:text-foreground",
            )}
          >
            <button type="button" className="max-w-40 truncate" onClick={() => switchTab(t.id)}>
              {t.name || "未命名"}
            </button>
            <button
              type="button"
              className="opacity-0 group-hover:opacity-100"
              title="关闭"
              onClick={() => closeTab(t.id)}
            >
              <XIcon className="size-3" />
            </button>
          </div>
        ))}
        <Button variant="ghost" size="sm" className="h-7 px-2" onClick={createTab}>
          <PlusIcon className="size-4" />
        </Button>
      </div>

      {/* 目标栏 */}
      <div className="flex flex-wrap items-center gap-2">
        <Select value={scheme} onValueChange={setScheme}>
          <SelectTrigger size="sm" className="w-24">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="https">https</SelectItem>
            <SelectItem value="http">http</SelectItem>
          </SelectContent>
        </Select>
        <Input
          className="h-8 flex-1 font-mono text-xs"
          placeholder="目标 host[:port]（留空则从请求行 / Host 头推断）"
          value={host}
          onChange={(e) => setHost(e.target.value)}
        />
        <div className="flex items-center gap-1.5 text-muted-foreground text-xs">
          <ShieldOffIcon className="size-4" />
          忽略证书
          <Switch checked={insecure} onCheckedChange={setInsecure} />
        </div>
        <Button size="sm" className="h-8" disabled={sending} onClick={send}>
          {sending ? <Loader2Icon className="size-4 animate-spin" /> : <SendIcon className="size-4" />}
          发送
        </Button>
      </div>

      {/* 请求 / 响应 */}
      <div className="grid min-h-0 flex-1 grid-cols-1 gap-3 lg:grid-cols-2">
        <Card className="flex min-h-0 flex-col overflow-hidden">
          <div className="flex items-center justify-between border-b px-3 py-2 font-medium text-muted-foreground text-xs">
            <span>请求</span>
            <span className="font-mono">{raw.length} 字节</span>
          </div>
          <Textarea
            className="min-h-0 flex-1 resize-none rounded-none border-0 font-mono text-xs leading-relaxed"
            placeholder={"GET / HTTP/1.1\nHost: example.com\n\n"}
            value={raw}
            onChange={(e) => {
              setRaw(e.target.value);
              scheduleSave();
            }}
            spellCheck={false}
          />
        </Card>

        <Card className="flex min-h-0 flex-col overflow-hidden">
          <div className="flex items-center gap-2 border-b px-3 py-2 text-xs">
            {resp ? (
              <>
                <span className={cn("font-mono font-semibold", status != null && statusTone(status))}>
                  {resp.status != null ? `${resp.status} ${resp.reason ?? ""}`.trim() : "错误"}
                </span>
                {resp.timings?.totalMs != null && (
                  <span className="text-muted-foreground">{resp.timings.totalMs} ms</span>
                )}
                {resp.error && <span className="text-red-500">· {resp.error.message}</span>}
              </>
            ) : (
              <span className="text-muted-foreground">尚未发送请求</span>
            )}
          </div>
          <ScrollArea className="min-h-0 flex-1">
            <div className="p-3 font-mono text-xs leading-relaxed">
              {resp?.error ? (
                <div className="space-y-1">
                  <div className="font-semibold text-red-400">{resp.error.code}</div>
                  <div>{resp.error.message}</div>
                  {resp.error.detail && <div className="text-muted-foreground">{resp.error.detail}</div>}
                </div>
              ) : (
                <>
                  {resp?.headers?.map((h) => (
                    <div key={`${h.name}:${h.value}`} className="break-all">
                      <span className="text-blue-400">{h.name}: </span>
                      <span>{h.value}</span>
                    </div>
                  ))}
                  {resp?.headers?.length ? <div className="my-2" /> : null}
                  <pre className="whitespace-pre-wrap break-all text-foreground">
                    {resp?.bodyText ?? (resp?.bodyBase64 ? `[base64] ${resp.bodyBase64}` : "")}
                  </pre>
                </>
              )}
            </div>
          </ScrollArea>
        </Card>
      </div>

      {/* 导入对话框 */}
      <Dialog open={importOpen} onOpenChange={setImportOpen}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>导入请求</DialogTitle>
            <DialogDescription>粘贴 curl 命令或 HAR JSON，转换为 Repeater 标签页。</DialogDescription>
          </DialogHeader>
          <div className="flex items-center gap-2">
            <Select value={importFormat} onValueChange={(v) => setImportFormat(v as "curl" | "har")}>
              <SelectTrigger size="sm" className="w-28">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="curl">curl</SelectItem>
                <SelectItem value="har">HAR</SelectItem>
              </SelectContent>
            </Select>
            <span className="text-muted-foreground text-xs">导入后自动创建为标签页</span>
          </div>
          <Textarea
            className="min-h-40 font-mono text-xs"
            placeholder={
              importFormat === "curl" ? 'curl "https://example.com/" -H "X-Token: abc"' : '{"log":{"entries":[...]}}'
            }
            value={importText}
            onChange={(e) => setImportText(e.target.value)}
          />
          <DialogFooter>
            <Button variant="outline" onClick={() => setImportOpen(false)}>
              取消
            </Button>
            <Button onClick={doImport}>
              <DownloadIcon className="size-4" />
              导入
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
