# 降智检测与模型指纹检测 — 后端增强建议文档

本文档记录前端美化降智检测与模型指纹检测弹窗后，因当前后端数据结构与接口字段限制而无法展示或交互的能力，供后续后端按需排期改造。当前所有字段均为可选扩展，需保持与现有 API 响应向后兼容。

## 现状回顾

涉及代码：

- `model/channel_degradation.go`（`ChannelDegradation`、`DegradationResult`、`DegradationCheck`）
- `model/channel_fingerprint.go`（`ChannelFingerprint`、`FingerprintResult`）
- `service/channel_degradation.go`（`DetectChannelDegradation`）
- `service/channel_fingerprint.go`（`DetectChannelFingerprint`、`scoreChannelFingerprint`）
- `controller/channel_check.go`（`channelDetector.test`、`updateSchedule`、`run`）

相关约束（来自 `docs/channel-fingerprint.md` 与 `AGENTS.md`）：

- 不保存上游回复原文或可能包含密钥/敏感信息的原始错误文本。
- 检测器专属列继续从普通渠道写入与复制中隔离。
- 所有新增数据库列/表必须同时兼容 SQLite、MySQL >= 5.7.8、PostgreSQL >= 9.6（使用 `common.*` JSON 封装，JSON 存储列使用 `TEXT`）。

---

## 1. 运行态元数据（高优先级）

### 问题

前端目前只能通过 `running_until > now` 判断某检测是否处于运行中，无法区分：

- 当前在跑的是**手动检测**还是**定时检测**；
- 正在检测的模型名称；
- 本轮开始时间（用于展示已耗时）。

### 建议调整

在 `ChannelFingerprint` 和 `ChannelDegradation`（返回给 `GET /api/channel/:id`）中增加可选字段：

```json
{
  "running_until": 1798180500,
  "running_mode": "manual",
  "running_model": "gpt-5",
  "running_started_at": 1798180380
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `running_mode` | `string` (`"manual"` \| `"scheduled"` \| `""`) | 空闲时为空或省略 |
| `running_model` | `string` | 本轮实际检测的模型名 |
| `running_started_at` | `int64` | 本轮启动时间（Unix 秒） |

完成后随 `running_until` 一并清零。

---

## 2. 单次结果补充耗时、实际流式模式与脱敏错误分类（高优先级）

### 问题

1. 手动检测可以临时覆盖 `stream` 开关，但结果对象中未保存该轮实际使用了流式还是非流式，事后无法核对。
2. 缺乏总耗时和单题耗时，用户无法判断上游响应是否异常变慢。
3. 当状态为 `request_error` 时，仅返回一个笼统状态，排查时无法区分超时、HTTP 状态码、空响应或 SSE 解析失败。

### 建议调整

扩展 `DegradationResult`、`DegradationCheck` 和 `FingerprintResult`：

```json
// DegradationResult 示例
{
  "model": "gpt-5",
  "tested_at": 1798180400,
  "decision": "request_error",
  "stream": true,
  "duration_ms": 4820,
  "error_code": "timeout",
  "checks": [
    {
      "prompt": "叮咚鸡",
      "expected": "大狗叫",
      "status": "passed",
      "duration_ms": 1650
    },
    {
      "prompt": "ciallo",
      "expected": "(∠・ω< )",
      "status": "request_error",
      "duration_ms": 3170,
      "error_code": "http_502"
    }
  ]
}
```

```json
// FingerprintResult 示例
{
  "model": "gpt-5",
  "tested_at": 1798180420,
  "decision": "scored",
  "stream": true,
  "duration_ms": 6230,
  "prediction": "gpt-5",
  "probability": 0.912,
  "used_outputs": 3
}
```

`error_code` 建议使用受控枚举（避免泄露上游原文）：

- `timeout`：单题/单样本请求超时
- `empty_response`：上游返回空文本或无有效 SSE delta
- `invalid_stream`：SSE JSON 解析失败
- `http_4xx` / `http_5xx`（或具体 `http_401`、`http_429`、`http_502`、`http_503`）
- `no_enabled_key`：多密钥渠道无可用密钥
- `network_error`：连接失败/DNS/TLS 错误

---

## 3. 模型指纹 Top-K 候选分布（中优先级）

### 问题

`FingerprintResult` 目前只返回单一最高候选 `prediction` 和 `probability`。当结果接近两个版本（如 `gpt-5` vs `gpt-5-mini`）或 `partial` 时，前端只能渲染一条进度条，无法展示候选差距。

### 建议调整

在 `service/channel_fingerprint.go` 中检查 `lmfpd.Analysis` 是否已提供候选列表/分数分布（如 `Scores` / `Candidates`）。若 SDK 支持，将 Top 5 归一化结果写入 `FingerprintResult`：

```json
{
  "candidates": [
    { "model": "gpt-5", "probability": 0.64 },
    { "model": "gpt-5-mini", "probability": 0.27 },
    { "model": "gpt-4.1", "probability": 0.06 }
  ]
}
```

前端可在结果卡片内直接渲染 Top-K 横向分布条，无需改动接口路径。

---

## 4. 历史检测记录与趋势（中优先级）

### 问题

当前数据库只在 `channels` 表中保留最近 1 次 `manual` 和最近 1 次 `scheduled` 结果，每次新检测都会覆盖旧值。管理员无法判断降智是偶发抖动还是持续发生，也无法观察指纹漂移。

### 建议调整

新增独立记录表（如 `channel_check_records`），按渠道和检测类型保留最近 N 条或按天数清理：

- 主要字段：`id`, `channel_id`, `kind` (`fingerprint` | `degradation`), `mode` (`manual` | `scheduled`), `model`, `stream`, `decision`, `duration_ms`, `error_code`, `summary_json` (`TEXT`), `tested_at`
- 索引：`(channel_id, kind, tested_at DESC)`
- 新增接口：`GET /api/channel/:id/:kind/history?limit=20&before=<unix_ts>`
- 复制渠道时不复制历史记录；删除渠道时同步清理或级联处理。
- 跨库注意：主键交由 GORM 自动生成，JSON 字段使用 `TEXT`，不要使用 `JSONB` 或数据库特有函数。

---

## 5. 渠道列表页摘要与筛选（低优先级）

### 问题

当前管理员必须在渠道列表中逐个打开「更多 -> 降智检测 / 模型指纹检测」才能得知哪些渠道最近异常。

### 建议调整

在渠道列表接口 `GET /api/channel/`（及搜索接口）中按需返回轻量的检测摘要字段（仅状态、模型与时间，不携带 `checks` 详情），或在前端显式传递参数时才查询：

```json
{
  "detector_summary": {
    "degradation": { "decision": "mismatch", "model": "gpt-5", "tested_at": 1798180400, "scheduled_enabled": true },
    "fingerprint": { "decision": "scored", "prediction": "gpt-5", "tested_at": 1798180420, "scheduled_enabled": false }
  }
}
```

若需要筛选「疑似降智」「指纹异常」渠道，可后续在列表查询参数中补充相应过滤条件（注意 SQLite / MySQL / PostgreSQL 均兼容，避免 JSONB 操作符）。

---

## 建议实施顺序

1. **第一阶段（低成本、高收益）**：补充第 1、2 项字段（`running_mode` / `running_model` / `running_started_at`、`stream`、`duration_ms`、`error_code`），仅扩展 JSON 序列化结构，无需新增表。
2. **第二阶段（体验升级）**：若 Dubias SDK 支持，补充第 3 项 `candidates` Top-K 分布。
3. **第三阶段（可观测性）**：引入第 4 项历史记录表及查询接口，以及第 5 项列表页聚合状态展示。
