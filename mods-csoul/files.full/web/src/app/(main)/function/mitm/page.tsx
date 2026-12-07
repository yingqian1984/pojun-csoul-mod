"use client";

import * as React from "react";

import {
  DownloadIcon,
  PlayIcon,
  RefreshCwIcon,
  SearchIcon,
  SquareIcon,
  Trash2Icon,
  WifiIcon,
  XIcon,
} from "lucide-react";
import { toast } from "sonner";

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { type MitmFlow, type MitmFlowDetail, type MitmProxyStatus, mitmApi } from "@/lib/mitm";
import { cn } from "@/lib/utils";

function fmtTime(ts: number) {
  return new Date(ts).toLocaleString("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

function fmtBytes(n: number) {
  if (n <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  const i = Math.min(Math.floor(Math.log(n) / Math.log(1024)), units.length - 1);
  return `${(n / 1024 ** i).toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

function statusTone(status?: number) {
  if (status == null) return "text-muted-foreground";
  if (status >= 500) return "text-red-500";
  if (status >= 400) return "text-amber-500";
  if (status >= 300) return "text-blue-500";
  if (status >= 200) return "text-emerald-500";
  return "text-muted-foreground";
}

// hostLabel 在非默认端口时显示 host:port（80/443 省略）。
function hostLabel(f: { scheme: string; host: string; port: number }) {
  const isDefault = (f.scheme === "http" && f.port === 80) || (f.scheme === "https" && f.port === 443);
  return isDefault ? f.host : `${f.host}:${f.port}`;
}

async function downloadCa(path: string, filename: string) {
  const token = typeof window !== "undefined" ? localStorage.getItem("pojun_token") : null;
  const r = await fetch(`/api${path}`, { headers: token ? { Authorization: `Bearer ${token}` } : {} });
  if (!r.ok) throw new Error(`下载失败: ${r.status}`);
  const blob = await r.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

export default function MitmPage() {
  const [status, setStatus] = React.useState<MitmProxyStatus | null>(null);
  const [flows, setFlows] = React.useState<MitmFlow[]>([]);
  const [busy, setBusy] = React.useState(false);
  const [hostFilter, setHostFilter] = React.useState("");
  const [methodFilter, setMethodFilter] = React.useState("all");
  const [search, setSearch] = React.useState("");
  const [selected, setSelected] = React.useState<MitmFlowDetail | null>(null);
  const [detailLoading, setDetailLoading] = React.useState(false);
  const [portInput, setPortInput] = React.useState(":8888");
  const [bypassInput, setBypassInput] = React.useState("");
  const [clearOpen, setClearOpen] = React.useState(false);

  const load = React.useCallback(async () => {
    try {
      const [st, page] = await Promise.all([
        mitmApi.proxyStatus(),
        mitmApi.listFlows({
          host: hostFilter || undefined,
          method: methodFilter !== "all" ? methodFilter : undefined,
          search: search || undefined,
          limit: 200,
        }),
      ]);
      setStatus(st);
      setFlows(page.items);
    } catch {
      /* 轮询失败静默 */
    }
  }, [hostFilter, methodFilter, search]);

  React.useEffect(() => {
    void load();
    const t = setInterval(load, 3000);
    return () => clearInterval(t);
  }, [load]);

  const start = async () => {
    setBusy(true);
    try {
      const st = await mitmApi.proxyStart(portInput || undefined);
      setStatus(st);
      toast.success("代理已启动");
    } catch (e) {
      toast.error((e as Error).message ?? "启动失败");
    } finally {
      setBusy(false);
    }
  };

  const stop = async () => {
    setBusy(true);
    try {
      const st = await mitmApi.proxyStop();
      setStatus(st);
      toast.success("代理已停止");
    } catch (e) {
      toast.error((e as Error).message ?? "停止失败");
    } finally {
      setBusy(false);
    }
  };

  const toggleInsecure = async (on: boolean) => {
    try {
      setStatus(await mitmApi.proxyInsecure(on));
    } catch (e) {
      toast.error((e as Error).message ?? "设置失败");
    }
  };

  const toggleSkipStatic = async (on: boolean) => {
    try {
      setStatus(await mitmApi.proxyCapturePolicy(on));
    } catch (e) {
      toast.error((e as Error).message ?? "设置失败");
    }
  };

  const addBypass = async () => {
    const host = bypassInput.trim();
    if (!host) return;
    try {
      setStatus(await mitmApi.proxyBypass(host, true));
      setBypassInput("");
    } catch (e) {
      toast.error((e as Error).message ?? "设置失败");
    }
  };

  const removeBypass = async (host: string) => {
    try {
      setStatus(await mitmApi.proxyBypass(host, false));
    } catch (e) {
      toast.error((e as Error).message ?? "设置失败");
    }
  };

  const clearAll = async () => {
    try {
      const r = await mitmApi.clearFlows();
      toast.success(`已清空 ${r.deleted} 条`);
      setClearOpen(false);
      setSelected(null);
      void load();
    } catch (e) {
      toast.error((e as Error).message ?? "清空失败");
    }
  };

  const openDetail = async (id: string) => {
    setDetailLoading(true);
    try {
      setSelected(await mitmApi.getFlow(id, true));
    } catch (e) {
      toast.error((e as Error).message ?? "读取详情失败");
    } finally {
      setDetailLoading(false);
    }
  };

  const running = status?.running ?? false;
  const listen = status?.listen || status?.defaultListen || ":8888";
  const bypass = status?.bypass ?? [];

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      {/* Header */}
      <div className="flex items-center justify-between gap-4">
        <div className="flex items-center gap-2">
          <WifiIcon className="h-5 w-5 text-muted-foreground" />
          <h1 className="font-semibold text-xl tracking-tight">MITM 中心</h1>
          <Badge variant={running ? "default" : "secondary"}>{running ? "监听中" : "已停止"}</Badge>
          {status && <span className="text-muted-foreground text-xs">已捕获 {status.captured} 条</span>}
        </div>
      </div>

      {/* 代理控制 + 设置 */}
      <Card className="flex flex-col gap-3 p-3">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-muted-foreground text-sm">监听端口</span>
          <Input
            className="h-8 w-24 font-mono text-xs"
            value={portInput}
            onChange={(e) => setPortInput(e.target.value)}
            placeholder=":8888"
          />
          <code className="rounded bg-muted px-2 py-1 font-mono text-xs">{running ? listen : "未启动"}</code>
          <span className="text-muted-foreground text-xs">可用 8888 / 10000–10099</span>
          {running ? (
            <Button size="sm" variant="destructive" disabled={busy} onClick={stop}>
              <SquareIcon className="size-4" />
              停止代理
            </Button>
          ) : (
            <Button size="sm" disabled={busy} onClick={start}>
              <PlayIcon className="size-4" />
              启动代理
            </Button>
          )}
          <Button
            size="sm"
            variant="outline"
            onClick={() =>
              downloadCa("/mitm/ca.pem", "pojun-mitm-ca.pem").catch((e) => toast.error((e as Error).message))
            }
          >
            <DownloadIcon className="size-4" />
            下载 CA
          </Button>
        </div>

        <div className="flex flex-wrap items-center gap-4 border-t pt-2">
          <div className="flex items-center gap-1.5 text-muted-foreground text-xs">
            <Switch checked={status?.insecure ?? false} onCheckedChange={toggleInsecure} />
            忽略上游证书错误（自签靶场）
          </div>
          <div className="flex items-center gap-1.5 text-muted-foreground text-xs">
            <Switch checked={status?.skipStatic ?? false} onCheckedChange={toggleSkipStatic} />
            过滤常见静态资源（可选）
          </div>
        </div>
        <p className="text-muted-foreground text-xs">
          过滤规则：图片 / 音视频 / 字体 / CSS 不入库，保留
          JS、SVG、接口、提交请求与错误响应。代理指向监听端口即可抓包，HTTPS 需先装 CA。
        </p>

        {/* 绕过域名 */}
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-muted-foreground text-sm">绕过域名（直连不做 MITM）</span>
          <Input
            className="h-8 w-48 text-xs"
            value={bypassInput}
            onChange={(e) => setBypassInput(e.target.value)}
            placeholder="example.com"
            onKeyDown={(e) => {
              if (e.key === "Enter") void addBypass();
            }}
          />
          <Button size="sm" variant="outline" className="h-8" onClick={addBypass}>
            添加
          </Button>
          {bypass.map((h) => (
            <Badge key={h} variant="secondary" className="gap-1 font-mono text-[11px]">
              {h}
              <button type="button" onClick={() => removeBypass(h)} title="移除">
                <XIcon className="size-3" />
              </button>
            </Badge>
          ))}
        </div>
      </Card>

      {/* 筛选 */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative max-w-sm flex-1">
          <SearchIcon className="absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            placeholder="搜索 host / path"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="h-8 pl-8"
          />
        </div>
        <Input
          placeholder="host 精确"
          value={hostFilter}
          onChange={(e) => setHostFilter(e.target.value)}
          className="h-8 w-40"
        />
        <Select value={methodFilter} onValueChange={setMethodFilter}>
          <SelectTrigger size="sm" className="w-28">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">全部方法</SelectItem>
            <SelectItem value="GET">GET</SelectItem>
            <SelectItem value="POST">POST</SelectItem>
            <SelectItem value="PUT">PUT</SelectItem>
            <SelectItem value="DELETE">DELETE</SelectItem>
          </SelectContent>
        </Select>
        <Button size="sm" variant="outline" className="h-8" onClick={load}>
          <RefreshCwIcon className="size-4" />
          刷新
        </Button>
        <Button size="sm" variant="destructive" className="h-8" onClick={() => setClearOpen(true)}>
          <Trash2Icon className="size-4" />
          清空数据
        </Button>
      </div>

      {/* 抓包列表 */}
      <Card className="flex min-h-0 flex-1 flex-col overflow-hidden py-0">
        <ScrollArea className="min-h-0 flex-1">
          <Table>
            <TableHeader className="sticky top-0 z-10 bg-card">
              <TableRow>
                <TableHead className="w-12">#</TableHead>
                <TableHead className="w-36">时间</TableHead>
                <TableHead className="w-16">方法</TableHead>
                <TableHead>Host / Path</TableHead>
                <TableHead className="w-16">状态</TableHead>
                <TableHead className="w-24">大小</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {flows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className="h-32 text-center text-muted-foreground">
                    {running
                      ? "暂无抓包。把浏览器/工具代理指向监听端口，访问任意网站即可看到流量。"
                      : "代理未启动。点「启动代理」后配置代理指向监听端口。"}
                  </TableCell>
                </TableRow>
              ) : (
                flows.map((f) => (
                  <TableRow key={f.id} className="cursor-pointer" onClick={() => openDetail(f.id)}>
                    <TableCell className="font-mono text-muted-foreground text-xs">{f.seq}</TableCell>
                    <TableCell className="font-mono text-muted-foreground text-xs">{fmtTime(f.ts)}</TableCell>
                    <TableCell>
                      <Badge variant="outline" className="font-mono text-[11px]">
                        {f.method}
                      </Badge>
                    </TableCell>
                    <TableCell className="max-w-0 truncate font-mono text-xs">
                      <span className="text-muted-foreground">{hostLabel(f)}</span>
                      <span>{f.path}</span>
                    </TableCell>
                    <TableCell className={cn("font-mono text-xs", statusTone(f.status))}>{f.status ?? "-"}</TableCell>
                    <TableCell className="font-mono text-muted-foreground text-xs">{fmtBytes(f.respSize)}</TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </ScrollArea>
      </Card>

      {/* 详情抽屉 */}
      <Sheet open={!!selected} onOpenChange={(o) => !o && setSelected(null)}>
        <SheetContent className="w-full sm:max-w-3xl">
          <SheetHeader>
            <SheetTitle className="font-mono text-sm">
              {selected ? `${selected.method} ${selected.scheme}://${hostLabel(selected)}${selected.path}` : ""}
            </SheetTitle>
            <SheetDescription>
              {selected?.status != null ? `状态 ${selected.status}` : ""}
              {selected?.durationMs != null ? ` · ${selected.durationMs} ms` : ""}
            </SheetDescription>
          </SheetHeader>
          {detailLoading && <div className="p-4 text-muted-foreground text-sm">加载中…</div>}
          {!detailLoading && selected && (
            <ScrollArea className="h-[calc(100vh-8rem)] px-4">
              <div className="space-y-4 pb-8">
                <section>
                  <div className="mb-1 font-medium text-muted-foreground text-xs">请求</div>
                  <pre className="whitespace-pre-wrap break-all rounded bg-muted p-2 font-mono text-xs">
                    {selected.bodies?.reqRaw || selected.bodies?.reqBody || "(无请求体)"}
                  </pre>
                </section>
                <section>
                  <div className="mb-1 font-medium text-muted-foreground text-xs">响应</div>
                  <pre className="whitespace-pre-wrap break-all rounded bg-muted p-2 font-mono text-xs">
                    {selected.bodies?.respRaw || selected.bodies?.respBody || "(无响应体)"}
                  </pre>
                </section>
              </div>
            </ScrollArea>
          )}
        </SheetContent>
      </Sheet>

      {/* 清空确认 */}
      <AlertDialog open={clearOpen} onOpenChange={setClearOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>清空全部数据？</AlertDialogTitle>
            <AlertDialogDescription>将删除全部抓包与重放记录（含请求/响应原文），不可恢复。</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction onClick={clearAll}>确认清空</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
