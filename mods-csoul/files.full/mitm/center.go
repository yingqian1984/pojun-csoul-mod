// Package mitm 聚合 MITM 中心的全部组件：抓包存储、CA、监听代理、事件总线、
// 证据缓存。上层（server）只依赖这一个 *Center，避免到处散落子包引用。
package mitm

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/chu0119/pojun/mitm/cert"
	"github.com/chu0119/pojun/mitm/eventbus"
	"github.com/chu0119/pojun/mitm/evidence"
	"github.com/chu0119/pojun/mitm/proxy"
	"github.com/chu0119/pojun/mitm/store"
)

// Center 是 MITM 中心的运行时聚合体。
type Center struct {
	Store    *store.Store     // 抓包/重放记录（sidecar SQLite + blob）
	Cert     *cert.Manager    // MITM CA（动态签发 per-host 叶子证书）
	Bus      *eventbus.Broker // flow.new 等事件广播
	Proxy    *proxy.Server    // 监听端口、MITM 解密、抓包落库
	Evidence *evidence.Cache  // 时间取证快照缓存

	dir string
}

// Open 初始化 MITM 中心（打开存储、加载/生成 CA、装配代理），但不启动监听。
// 监听由 Proxy.Start(addr) 控制，便于「按需开关一个端口」。
func Open(ctx context.Context, dir string) (*Center, error) {
	st, err := store.Open(ctx, dir)
	if err != nil {
		return nil, err
	}
	ca, err := cert.Load(filepath.Join(dir, "_ca"))
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("mitm: 加载 CA 失败: %w", err)
	}
	bus := eventbus.New()
	px := proxy.New(st, bus, ca, slog.Default())
	// 恢复持久化的绕过域名列表（重启不丢）。
	if data, err := os.ReadFile(filepath.Join(dir, "bypass.json")); err == nil {
		var hosts []string
		if json.Unmarshal(data, &hosts) == nil {
			for _, h := range hosts {
				px.SetBypass(h, true)
			}
		}
	}
	// 恢复持久化的抓包策略（过滤常见静态资源）。
	if data, err := os.ReadFile(filepath.Join(dir, "capture_policy.json")); err == nil {
		var pol struct {
			SkipStatic bool  `json:"skipStatic"`
			MaxBytes   int64 `json:"maxBytes"`
		}
		if json.Unmarshal(data, &pol) == nil && pol.SkipStatic {
			px.SetCapturePolicy(pol.SkipStatic, pol.MaxBytes)
		}
	}
	return &Center{
		Store:    st,
		Cert:     ca,
		Bus:      bus,
		Proxy:    px,
		Evidence: evidence.NewCache(16, 10*time.Minute),
		dir:      dir,
	}, nil
}

// SaveBypass 把当前绕过域名列表持久化到文件，重启后可恢复。
func (c *Center) SaveBypass() error {
	data, err := json.Marshal(c.Proxy.BypassList())
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(c.dir, "bypass.json"), data, 0o644)
}

// SaveCapturePolicy 持久化抓包策略（过滤静态资源开关），重启后可恢复。
func (c *Center) SaveCapturePolicy(skipStatic bool, maxBytes int64) error {
	data, _ := json.Marshal(map[string]any{"skipStatic": skipStatic, "maxBytes": maxBytes})
	return os.WriteFile(filepath.Join(c.dir, "capture_policy.json"), data, 0o644)
}

// Dir 返回数据目录。
func (c *Center) Dir() string { return c.dir }

// Close 关闭存储（代理监听需由调用方先 Stop）。
func (c *Center) Close() error { return c.Store.Close() }
