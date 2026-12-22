# API 说明

NetDoctor 提供两类本地 HTTP 接口：

1. **本地 Web 服务**（`net-doctor serve`，默认 `http://127.0.0.1:7788`）：供内置 Vue 前端与本地脚本使用。
2. **自建测速节点**（`net-doctor server`，默认 `http://0.0.0.0:7789`）：提供延迟/下载/上传端点。

两者都只提供只读诊断或测速能力，不会修改任何系统网络设置。Web API 默认仅监听 `127.0.0.1`，无鉴权，**不要直接暴露到公网或不可信局域网**。

## 1. 本地 Web API

基础路径：`/api`。错误响应统一为 `{"error": "中文错误信息"}`，HTTP 状态码为 4xx/5xx。

### 1.1 版本与健康检查

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/version` | 返回版本、提交、构建时间、Go 版本与 OS/ARCH |
| GET | `/api/healthz` | 返回 `{"ok": true}` |

`/api/version` 响应示例：

```json
{
  "version": "0.1.0",
  "commit": "abc1234",
  "build_date": "2026-12-23T01:00:00Z",
  "go_version": "go1.22.x",
  "os": "linux",
  "arch": "amd64"
}
```

### 1.2 设置

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/settings` | 读取当前 Web 设置 |
| PUT / POST | `/api/settings` | 保存设置（校验失败返回 400） |

设置仅保存在本机用户配置目录的 `net-doctor/web-settings.json`，只影响 NetDoctor 自身行为：

```json
{
  "nodes": [
    {
      "name": "cloudflare",
      "latency_url": "https://speed.cloudflare.com/__down?bytes=0",
      "download_url": "https://speed.cloudflare.com/__down?bytes={bytes}",
      "upload_url": "https://speed.cloudflare.com/__up"
    }
  ],
  "upload_enabled": false,
  "show_sensitive": false
}
```

- `nodes` 按顺序作为主节点与备选节点，至少需要一个合法节点。
- `upload_enabled` 控制默认是否测上传（默认关闭）。
- `show_sensitive` 控制结果页与导出是否显示 MAC / 公网 IP 原始值（默认脱敏）。

### 1.3 一键体检任务与 SSE

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/check` | 创建后台体检任务，立即返回 `{"id": "<报告ID>"}` |
| GET | `/api/check/{id}/events` | SSE 订阅任务进度与最终结果 |
| POST | `/api/check/{id}/cancel` | 取消任务，保留已测得的部分结果 |

`POST /api/check` 请求体（所有字段均可选）：

```json
{
  "upload": false,
  "duration_seconds": 10,
  "connections": 4,
  "public_info": false
}
```

SSE 事件格式为 `event: <名称>\ndata: <JSON>\n\n`：

- `event: progress`：`{"stage":"dns","status":"done","message":"..."}`
  - `stage`：`connectivity` | `dns` | `proxy` | `latency` | `download` | `upload` | `bufferbloat` | `infer` | `done`
  - `status`：`start` | `info` | `done` | `failed` | `cancelled`
- `event: done`：`{"report": {...}, "cancelled": false, "save_warning": "可选", "error": "可选"}`
- `event: error`：`{"message": "..."}`（未生成任何报告时）

说明：

- 客户端可随时断开 SSE，任务仍在服务端继续；重新连接会回放已产生的事件。
- 报告默认按设置脱敏后返回；`masked` 字段表示当前是否已脱敏。
- 任务与结果保存在内存 + 本地历史中；服务重启后无法再订阅旧任务，但历史报告仍可读取。

### 1.4 历史与对比

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/history` | 返回 `{"items": [Summary...]}`，按开始时间倒序 |
| GET | `/api/history/latest` | 返回最新一份完整报告 |
| GET | `/api/history/{id}` | 返回指定报告；`?show_sensitive=1` 可显示原始信息 |
| DELETE | `/api/history/{id}` | 删除指定历史报告 |
| GET | `/api/compare?a={id}&b={id}` | 对比两份报告 |

`GET /api/history` 的 `Summary` 字段：

```json
{
  "id": "20261223-013035-b82a54",
  "started_at": "2026-12-23T01:30:35+08:00",
  "generated_at": "2026-12-23T01:30:53+08:00",
  "score": 47,
  "grade": "D（较差）",
  "download_mbps": 66.43,
  "upload_mbps": 0,
  "public_latency_avg_ms": 573,
  "critical": 1,
  "warn": 2,
  "info": 1,
  "cancelled": false,
  "masked": true
}
```

`GET /api/compare` 响应（`Comparison`）：

```json
{
  "from_id": "...",
  "to_id": "...",
  "from_time": "...",
  "to_time": "...",
  "score_delta": 12,
  "sub_score_deltas": {"download": 5, "dns": 20},
  "download_mbps": {"from": 66.43, "to": 78.5, "delta": 12.07},
  "upload_mbps": {"from": 0, "to": 0, "delta": 0},
  "public_latency_ms": {"from": 573, "to": 420, "delta": -153},
  "new_findings": ["dns_slow"],
  "resolved_findings": ["bufferbloat"],
  "persisted_findings": ["proxy_vpn"],
  "summary": "分数提升 12 分；..."
}
```

### 1.5 报告导出

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/report/{id}?format=json\|md\|html` | 下载报告文件（`{id}` 可为 `latest`） |
| GET | `/api/report/{id}?show_sensitive=1` | 导出时显示 MAC / 公网 IP 原始值 |

响应带 `Content-Disposition: attachment; filename="netdoctor-report-{id}.{ext}"`。HTML 报告为自包含单文件，无外部资源依赖。

### 1.6 静态资源

- `/` 返回嵌入的 `index.html`。
- `/assets/*` 返回前端构建资源（长期缓存）。
- 非 `/api` 且无扩展名的路径回退到 `index.html`，支持前端 History 路由（`/result/:id`、`/history`、`/settings`）。

## 2. 自建测速节点 API

启动方式：`net-doctor server --port 7789`（默认监听 `0.0.0.0`，仅建议在可信网络使用）。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/` | 返回节点名称、版本、端点与上限说明 |
| GET/HEAD | `/latency` | 返回 `204 No Content`，用于延迟探测 |
| GET/HEAD | `/download?bytes=N` | 流式返回 `N` 字节（默认 10 MB，最大 100 MiB，超出按上限截断） |
| POST | `/upload` | 丢弃请求体并返回 `{"received": <字节数>}`（默认上限 256 MiB，超出返回 413） |
| GET | `/healthz` | 返回健康状态 |

使用示例：把节点加入配置 `speed.nodes` 或 Web 设置页：

```yaml
speed:
  nodes:
    - name: self-hosted
      latency_url: http://192.168.1.10:7789/latency
      download_url: http://192.168.1.10:7789/download?bytes={bytes}
      upload_url: http://192.168.1.10:7789/upload
```

`bytes` 非数字或为负数返回 400。
