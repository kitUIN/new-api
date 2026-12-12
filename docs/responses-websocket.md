# Responses WebSocket 接入

`GET /v1/responses` 提供 Responses API 的 WebSocket 传输，原有 `POST /v1/responses` HTTP/SSE 接口保持不变。该协议与 `GET /v1/realtime` 的 Realtime 协议相互独立。

## 启用渠道

在 OpenAI、Azure 或 Codex 渠道的设置中启用“Responses WebSocket”，或在渠道 `settings` JSON 中设置：

```json
{
  "supports_responses_websocket": true
}
```

该能力默认开启；旧渠道未保存该字段时也视为开启，只有显式设为 `false` 才会关闭。上游地址会按连接临时从 `https/http` 转换为 `wss/ws`，不会修改渠道保存的 Base URL。

## HTTP/SSE 客户端使用 WebSocket 上游

OpenAI、Azure、Codex 渠道新增“上游使用 WebSocket 连接”开关，默认关闭。开启后：

- `POST /v1/responses` 通过 WebSocket 向上游发送 `response.create`。
- `POST /v1/chat/completions` 自动转换为 Responses 请求并使用 WebSocket，上游结果转换回 Chat Completions 格式；该开关优先于全局转换策略以及 Chat Completions 的请求体透传设置。
- 客户端 `stream: true` 仍接收 SSE，非流式请求仍接收 JSON；沿用原有用量结算流程。
- 复用渠道的 Base URL、鉴权、代理和请求头覆盖设置，不需要填写 `ws://` 或 `wss://` 地址。
- `response.completed`、`response.incomplete` 结束当前请求并按 usage 结算；流开始后的错误和非正常断连不会重试生成。
- `background: true` 不支持；`background: false`、`stream` 和 `stream_options` 在发送 WebSocket 请求前移除，其余参数保留显式零值和 `false`。
- `/v1/responses/compact` 和其他 API 保持原有连接方式。上游不支持 WebSocket 时返回错误，不自动回退 HTTP。

渠道 `settings` JSON 对应字段：

```json
{
  "use_responses_websocket": true
}
```

该开关与控制客户端 `GET /v1/responses` 的 `supports_responses_websocket` 独立。消费日志附加 `upstream_ws: true`，客户端 HTTP 请求不会被标记为客户端 WebSocket。

对于 HTTP/SSE 客户端，直接使用 Responses 或经 Responses 转换的 Chat Completions 都按首个语义事件记录通用日志的首字耗时（`frt`）。上游走 SSE 或 WebSocket 时，`response.created`、`response.queued`、`response.in_progress` 等前置事件不计入；`response.output_item.added` 即使内容为空也计入。若上游省略该事件，首个内容分块或增量也能触发计时。WebSocket 上游还会跳过 `codex.*` 带外事件和终止帧。此规则不改变上游首字节计时，也不适用于客户端直接连接的 WebSocket。

每个 HTTP 请求建立独立的上游 WebSocket，完成或客户端断开后关闭。不会跨 HTTP 请求复用连接，因此 `previous_response_id` 能否续接取决于上游是否持久化该响应，不能依赖上一连接的临时缓存。

协议参考：[OpenAI Responses WebSocket mode](https://developers.openai.com/api/docs/guides/websocket-mode)。

## Codex 配置

```toml
[model_providers.newapi]
name = "new-api"
base_url = "https://example.com/v1"
env_key = "NEW_API_KEY"
wire_api = "responses"
supports_websockets = true
```

## GPT-6.3 Astra 持久推理（Persistent）

Persistent 是推理模式，不是长连接开关。HTTP、SSE 和 WebSocket 都可以使用。上游需支持该模式，模型按渠道映射后的 `gpt-6.3-astra` 或其日期快照识别。

公开 Responses API 示例（WebSocket 的 `response.create` 在同一对象中增加 `"type":"response.create"`）：

```json
{
  "model": "gpt-6.3-astra",
  "input": "检查项目中的测试失败并修复。",
  "tools": [{"type": "clock"}],
  "reasoning": {"experimental": {"persistent": {"deadline": "24h"}}}
}
```

Codex CLI 选择 Persistent 时发送 `reasoning.effort: "disabled"`，会话中途切换时也可能在 `input` 末尾追加 `{"type":"configuration_update","reasoning":{"effort":"disabled"}}`。网关保留顶层设置和历史输入，按最后一条可识别的更新记录本回合的推理档位。Chat Completions 的 `reasoning_effort: "disabled"` 在转为 Responses 时也会保留。不要使用 `-persistent` 模型后缀或把界面名称 `persistent` 当作 API 档位。

持久推理不会自动补入 `high`。正常转换时会移除不兼容的采样和 logprobs 参数；请求体透传不做这项清理。使用日志显示 `persistent`，计费规则和 WebSocket 连接时限不变，`deadline` 不会延长连接寿命。

## 客户端事件

连接建立后的第一条文本消息必须包含模型：

```json
{
  "type": "response.create",
  "model": "gpt-5.2-codex",
  "input": []
}
```

后续回合可以省略模型并通过 `previous_response_id` 续接：

```json
{
  "type": "response.create",
  "previous_response_id": "resp_123",
  "input": []
}
```

- `stream` 会被移除，WebSocket 传输本身即为流式。
- `background` 不受支持；只要传入该字段就会返回参数错误。
- `generate: false` 用于预热，并保留显式 `false`。
- `stream_id` 及未识别的 WebSocket 信封字段会原样保留。
- 单连接同一时刻只允许一个活动回合；生成期间允许 `response.steer` 插话，独立并行请求需建立多个连接。
- 单连接最长保持 60 分钟。连接满 55 分钟后，网关会在当前回合结束、没有待处理插话且不等待工具结果时，以 WebSocket 关闭码 `1012` 通知客户端重新连接；已开始的回合仍可运行至 60 分钟硬上限。
- 上游返回 `websocket_connection_limit_reached`（或同义的 60 分钟到期消息）时，网关会关闭两端连接，向客户端发送 `1012` 重连信号，不再将该错误作为普通 `400` 转发并保留失效连接。未结算回合沿用原有退款流程；原始上游错误保留在请求日志中。
- 客户端应在收到 `1012` 后新建连接。网关不自动重放生成请求或已接受的插话；跨连接的 `previous_response_id` 依赖上游持久化能力，若不可用，客户端需使用 `previous_response_id: null` 和必要的完整上下文重建请求。

握手后的错误使用 Responses WebSocket 事件返回：

```json
{
  "type": "error",
  "status": 400,
  "error": {
    "code": "invalid_request",
    "message": "..."
  }
}
```

一个连接可以顺序执行多个回合。`response.completed` 和 `response.incomplete` 会按实际 usage 结算，`response.failed`、终止 `error` 或连接中断会退回尚未结算的预扣额度。每个生成回合单独记录消费日志；零 usage 的 `generate: false` 预热回合不生成消费结算记录。

使用日志详情中的上游时间按回合记录：发送 `response.create` 前记录开始时间，收到该回合首个上游事件时记录“上游返回首字”，收到终止事件时记录结束时间，不复用连接握手时间。“返回给用户首字”仍以首个非空内容增量计时，生命周期事件不计入该首字耗时。插话自动续接没有新的 `response.create`，其上游计时从网关接纳续接的 `response.created` 开始。旧日志缺失的时间无法回填，更新后生成的新日志才包含这些时间点。

非零 usage 的预热回合仍按实际用量结算，消费日志附加 `ws_warmup: true`，使用日志及导出中的“WS”显示为“预热”。该标记按每条请求的 `generate: false` 设置，不影响同一连接后续的正式生成回合；历史记录没有该标记时继续显示“WS”。

## 执行中插话（Mid-turn steering）

收到 `response.created` 后，可以在同一连接上向最近一次响应发送补充指令：

```json
{
  "type": "response.steer",
  "previous_response_id": "resp_123",
  "input": "请同时补充错误处理和测试。"
}
```

- 首条消息仍必须是包含模型的 `response.create`。`response.steer` 只接受 `type`、`previous_response_id` 和 `input`，不会添加模型、`stream_id` 或渠道参数覆盖。
- `input` 可以是字符串或非空的 user 消息数组，内容支持 `input_text`、`input_image`、`input_file`；沿用敏感词检查。网关最多保留 128 条未处理插话，合计 input 不超过 16 MiB。
- `response.steer.accepted` 只表示上游接受并排队。继续读取原响应及后续响应，不要重复提交已接受的指令。
- 原响应可能以 `response.incomplete`（reason 为 `steered`）或 `response.completed` 结束。上游自动发出的续接 `response.created` 会使用原请求设置建立独立计费回合；网关不会再向上游发送一次 create。
- 自动续接在收到 `response.created` 时进行价格和额度检查，通过后才向客户端转发。检查失败会返回相应错误并关闭连接，停止上游生成；已经完成的原回合仍按实际 usage 结算。
- 如果需要客户端工具结果或审批，上游通过 `response.steer.pending` 通知。按正常流程发送带相同 `previous_response_id` 的 `response.create`，由上游加入已排队的插话；该显式请求使用自己的参数。工具结果可以在 pending 通知到达之前提交。
- `response.steer.failed` 原样转发，只表示该条插话失败，不会退回或结束仍在生成的原回合。断开连接时，尚未结算的活动回合按原有规则退款。

实际插话能力由上游及模型决定；不支持时会返回上游的 `steering_not_supported` 等错误。协议参考：[OpenAI Mid-turn steering](https://developers.openai.com/api/docs/guides/steering)。
