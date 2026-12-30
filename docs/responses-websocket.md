# Responses WebSocket 接入

`GET /v1/responses` 提供 Responses API 的 WebSocket 传输，原有 `POST /v1/responses` HTTP/SSE 接口保持不变。该协议与 `GET /v1/realtime` 的 Realtime 协议相互独立。

## Codex Responses Lite

使用 Sub2API 时，选择 OpenAI 渠道，将 Base URL 设为 Sub2API 的站点地址，填入该站点发放的 API Key。实际能否使用 Lite 还取决于 Sub2API 路由到的账号和模型。部分 API Key 账号的模型清单会将 `use_responses_lite` 设为 `false`。网关不会强制普通请求启用 Lite。

| 客户端入口 | 选择 Lite 的方式 |
| --- | --- |
| `POST /v1/responses`（JSON 或 SSE） | 发送 `X-OpenAI-Internal-Codex-Responses-Lite: true` |
| `GET /v1/responses`（WebSocket） | 在每个需要 Lite 的 `response.create` 中设置 `client_metadata.ws_request_header_x_openai_internal_codex_responses_lite` 为字符串 `"true"`。也可通过上述握手头为整条连接启用。 |
| `POST /v1/responses/lite` 或 `GET /v1/responses/lite` | 本地兼容入口，自动添加上述请求头。上游仍使用普通 Responses 路径。 |

OpenAI 和 Codex 渠道默认转发 Lite 标识，渠道请求头覆盖设置优先。使用 WebSocket 上游时，网关会将有效的 Lite 请求头转成每轮元数据，保留已有的线程、回合等字段。请求体可携带 `reasoning.context`、`parallel_tool_calls: false` 及 `input` 中的 `additional_tools`。如需转换工具声明，由 Sub2API 根据实际账号处理。主请求沿用 Responses 的用量结算。

本地 OAuth 账号直连时由网关转换 Lite 请求，使用 `reasoning.context=all_turns` 和 `parallel_tool_calls=false`，将命名空间声明移到 `input` 的 `additional_tools` 中。普通 OpenAI 渠道和手填密钥的 Codex 渠道仍按原规则透传。

### 独立网页搜索

Codex 的 `web.run` 通过 `POST /v1/alpha/search` 发送独立 JSON 请求。该请求必须指定 `model`，仅支持非流式 HTTP。OpenAI 渠道转发至 `/v1/alpha/search`，Codex 渠道转发至 `/backend-api/codex/alpha/search`。关闭渠道的「启用 Responses 网络搜索工具」后也会拒绝独立搜索。

每次成功的请求按现有 Web Search（`web_search_preview`）价格计一次，单个请求中的多条命令合计一次。费用为每千次价格除以 1000，再乘以实际分组倍率。不会另计模型输入输出 token 或模型按次价。日志记录 `web_search_call_count` 和 `web_search_price`。失败时退还预扣额度。

```sh
curl "$BASE_URL/v1/alpha/search" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"YOUR_MODEL","commands":{"search_query":[{"q":"OpenAI API"}]}}'
```

## 客户端 WebSocket 自动选择上游

客户端可以直接连接 `GET /v1/responses` 或 `GET /v1/responses/lite`，无需为渠道开启 WS。鉴权、模型访问和并发限制照常生效。渠道须能处理 Responses 请求。

| 客户端 | 渠道设置 | 上游传输 |
| --- | --- | --- |
| WebSocket | `supports_responses_websocket` 未设置或为 `true` | OpenAI、Azure 和 Codex 渠道优先尝试 WS。其他支持 Responses 流式转换的渠道走 SSE |
| WebSocket | `supports_responses_websocket: false` | 跳过上游 WS 握手，直接走 SSE |
| HTTP/SSE | `use_responses_websocket: false` 或未设置 | 保持各渠道原有 HTTP 传输 |
| HTTP/SSE | `use_responses_websocket: true` | 适用的请求仍使用上游 WS，连接复用设置照常生效 |

原「启用 Responses WebSocket」改为「客户端 WS 优先使用上游 WebSocket」。旧渠道保留配置。网关仅在连接时将 `https/http` 转为 `wss/ws`，不会改写 Base URL。

客户端使用 WebSocket 时，上游握手返回 200、204、400、404、405、426 或 501 会让本次连接改用同一渠道的 SSE。401、429、网络故障和其他握手错误沿用原有错误处理和渠道重试规则。403 按下方规则处理。

### 上游握手 403 时按渠道回退 5 分钟

原生 WebSocket 和 HTTP/SSE 桥接共用同一个渠道计时器。上游 Responses WebSocket 握手返回 403 时，网关用同一渠道、账号和代理改发流式 POST。客户端仍收到原来请求的 WS、SSE 或 JSON 格式。回退沿用本次请求的并发名额和计费流程。

- 从首次 403 开始计时，5 分钟内该渠道的新请求和新连接直接走 SSE，跳过 WS 握手和空闲连接复用。并发返回的 403 不延长计时。到期后新请求按原配置使用 WS，再遇到握手 403 就重新计时。已建立的客户端 WS 会话继续使用原先选定的上游传输。
- 仅管理员能在通用日志列表和详情里看到触发计时的那条记录上的「WS → SSE · 5 分钟」标记（`other.ws_sse_fallback_started: true`）。个人日志、令牌日志及个人日志刷新接口均不返回此字段。客户端的请求模式仍按实际接入方式显示。握手 403 不单独生成错误记录。若 SSE 也失败，按实际失败原因处理。
- 已经写入 `response.create` 的回合不会因 403 或断线改走 SSE 重发。普通 HTTP 403 和 WS 帧内的错误不会启动回退。托管 Codex 账号走 SSE 时，只有 `previous_response_id` 和增量输入的请求仍需补全历史。
- 启用 Redis 时各节点共享计时。未启用或 Redis 不可用时，在本进程内计时。回退不会修改渠道设置。

### WebSocket 客户端连接 SSE 上游

- 同一条客户端连接可依次发送多轮 `response.create`。每轮单独发起流式 POST。网关把每个 Responses 事件作为一条 WS 文本消息返回，过滤 SSE 注释和 `[DONE]`。并发提交 `response.create` 返回 409。生成期间可发送 `response.steer`，网关立即确认排队，在本轮结束后续接，详见[执行中插话](#执行中插话mid-turn-steering)。
- `generate: false` 由网关本地返回 `response.created` 和 `response.completed`，不请求上游或扣费。下一轮通过预热 ID 续接时，网关合并预热输入与新增输入。没有排队插话时，客户端通过 `response.create` 续接正式生成的响应仍依赖上游 HTTP 续接能力。无状态上游需要客户端发送完整历史。
- 生成回合沿用 WS 的并发、预扣、结算和退款流程。客户端断开会取消正在进行的 POST。

### 原生 WS 握手与并行会话

`GET /v1/responses` 先读取首条 `response.create`，再为选中的渠道转换请求、执行参数覆盖和上游握手。`pass_headers`、`set_header` 等操作可以使用首帧条件。握手成功后使用同一次转换的结果发送首帧，不重复执行覆盖或预扣费；换渠道重试时按新渠道重新计算。后续回合仍执行各自的请求体覆盖，但不能改变已建立连接的握手头。

默认 `codex cli trace` 亲和性规则按 `prompt_cache_key` 选路；命中规则时透传 `Session-Id`、`Session_id`、`Thread-Id`、`X-Codex-Window-Id` 和 `X-Codex-Turn-Metadata` 等白名单头。独立并行任务可共享缓存键，但应使用不同的 `Thread-Id` 和独立连接。网关不会把缓存键当作线程 ID，也不会生成缺失的线程 ID。显式渠道请求头覆盖优先于默认模板。

升级不会改写已保存的自定义规则。若使用旧模板，请在对应规则的 `pass_headers` 列表中补充 `Session-Id`、`Thread-Id`、`X-Codex-Window-Id`，保留已有条目和 `keep_origin: true`。`Session-Id` 和 `Session_id` 是两个不同的头。若客户端或前置代理未发送线程标识，上游仍需正确处理共享缓存键的并发连接，参见 [Sub2API 交接说明](sub2api-ws-preemption-handoff.md)。

原生 WS 的一条客户端连接独占一条上游连接，多个回合按顺序执行。生成中再发 `response.create` 会收到 `409` 错误事件；要同时生成 8 路，需要 8 条客户端连接。下文两个上游 WS 开关只影响 HTTP/SSE 桥接，不会替原生 WS 客户端缩短历史。如需增量续接，原生 WS 客户端应自行发送 `previous_response_id` 和新增输入。

原生 WS 和 SSE 共用[中继并发限制](live-usage-logs.md#并发限制)。默认同一用户 8 路同时请求时，4 路执行、4 路排队。要让 8 路同时执行，用户、分组和渠道都需要有足够的空闲名额。

原生 WS 收到 `response.cancelled`、`response.canceled` 或 `response.error` 后结束当前回合。取消事件附带有效用量时按用量结算，没有用量时退回预扣。后续回合可在原连接上继续发送。

### 消息大小

`RESPONSES_WS_MAX_MESSAGE_MB` 控制 Responses WebSocket 单条消息读取上限（MiB，默认 64，有效范围 1–256，超出范围使用默认值）。客户端原生 WS 首条及后续消息、网关读取上游事件均使用该值。握手响应通过 `x-codex-websocket-max-message-bytes` 公布本地接收上限。它不是对最终上游接收能力的保证。HTTP 请求体仍由 `MAX_REQUEST_BODY_MB` 单独控制；SSE 单行另受 `STREAM_SCANNER_MAX_BUFFER_MB` 限制。

## HTTP/SSE 客户端使用 WebSocket 上游

OpenAI、Azure、Codex 渠道新增“上游使用 WebSocket 连接”开关，默认关闭。开启后：

- `POST /v1/responses` 通过 WebSocket 向上游发送 `response.create`。
- `POST /v1/chat/completions` 自动转换为 Responses 请求并使用 WebSocket，上游结果转换回 Chat Completions 格式；该开关优先于全局转换策略以及 Chat Completions 的请求体透传设置。
- 客户端 `stream: true` 仍接收 SSE，非流式请求仍接收 JSON；沿用原有用量结算流程。
- 复用渠道的 Base URL、鉴权、代理和请求头覆盖设置，不需要填写 `ws://` 或 `wss://` 地址。
- `response.completed`、`response.incomplete` 结束当前请求并按 usage 结算；流开始后的错误和非正常断连不会重试生成。
- 若上游在 `response.completed`（含 `response.done`）或 `response.incomplete` 中返回的 `response.output` 为空数组、`null` 或缺失，网关会按 `output_index` 排序，用本轮 `response.output_item.done` 的原始 `item` 补齐 SSE 终止事件或非流式 JSON。相同索引取最后一项，无索引项按收到的顺序追加。只有本地 OAuth 直连渠道还会用文本增量恢复缺少完成项的内容。本地 OAuth 直连也会修复仅包含部分已完成项的终帧。其他渠道已有非空输出时保留原值。补齐后超出 WS 消息或 SSE 单行限制时保留上游结果。索引缺失、不连续或使用增量重建时，下一轮不会据此自动缩短输入。
- 不支持 `background: true`。发送 WebSocket 请求前移除 `background: false`、`stream` 和 `stream_options`，其余参数保留显式零值和 `false`。本地 OAuth 直连按下文的 Codex 规则单独设置流式参数。
- `/v1/responses/compact` 和其他 API 保持原有连接方式。HTTP/SSE 桥接仅在上游 WS 握手返回 403 或该渠道处于上述 5 分钟回退期时改走 SSE。

渠道 `settings` JSON 对应字段：

```json
{
  "use_responses_websocket": true
}
```

`use_responses_websocket` 与上游能力提示 `supports_responses_websocket` 独立，仅控制 HTTP/SSE 客户端是否使用上游 WS。消费日志附加 `upstream_ws: true`，客户端 HTTP 请求不会被标记为客户端 WebSocket。

对于 HTTP/SSE 客户端，直接使用 Responses 或经 Responses 转换的 Chat Completions 都按首个语义事件记录通用日志的首字耗时（`frt`）。上游走 SSE 或 WebSocket 时，`response.created`、`response.queued`、`response.in_progress` 等前置事件不计入；`response.output_item.added` 即使内容为空也计入。若上游省略该事件，首个内容分块或增量也能触发计时。WebSocket 上游还会跳过 `codex.*` 带外事件和终止帧。此规则不改变上游首字节计时，也不适用于客户端直接连接的 WebSocket。

显式关闭连接复用（`reuse_responses_websocket: false`）时，每个 HTTP 请求建立独立的上游 WebSocket，完成或客户端断开后关闭。此时跨请求的 `previous_response_id` 依赖上游持久化。若上游握手声明了消息大小上限，网关在发送前检查实际 `response.create` 大小，超限返回 413。

### 复用上游连接，增量发送上下文（默认开启）

客户端仍然 `POST /v1/responses`，`stream: true` 仍收到 SSE。打开渠道的“上游使用 WebSocket 连接”后，默认启用“复用上游 WebSocket，增量发送上下文”。已使用上游 WS 的旧渠道未设置复用字段时也默认开启，不用重新保存。该功能不需要图片临时 URL。以下示例中，HTTP/SSE 客户端使用上游 WS，WS 客户端直接使用上游 SSE。

```json
{
  "supports_responses_websocket": false,
  "use_responses_websocket": true
}
```

- 首轮按原样发送。只有 `response.completed` 带响应 ID 的连接才可复用。保留连接、响应 ID 和 SHA-256 摘要，不在连接池中保存图片、输入或输出正文。空闲 2 分钟或连接年龄达到 55 分钟即淘汰（不打断正在生成的请求）；每进程最多 128 条空闲连接、每渠道最多 16 条。多副本部署应让同一会话尽量命中同一进程和渠道。
- 客户端自带 `previous_response_id` 时，按 ID 匹配连接，保留输入和 ID，不自动删除或重放。连接不存在时照常转发；`store: false` 的跨连接续接可能失败，此时客户端需重建完整历史。
- 发送完整数组 `input` 时，仅当用户、令牌、分组、渠道、上游凭证、握手身份、地址、模型、会话头和请求选项一致，且前缀匹配“上次完整输入 + 上次全部输出”时，才自动填入 `previous_response_id` 并只发送剩余项。例如上一轮 `[图片提问]` 返回 `[回答]`，本轮 `[图片提问, 回答, 追问]` 只传 `[追问]`。常规纯文本助手回复、具备 `call_id` 的函数调用和携带非空 `encrypted_content` 的推理项会忽略服务端附加的 ID 和完成标记。推理密文及非空摘要必须匹配。缺失推理项、历史有改动、连接忙或未命中时发送原请求，不靠 `prompt_cache_key` 猜测历史。Chat Completions 在转换为 Responses 之后使用同一规则。
- 托管 Codex 账号按账号 ID 隔离连接。对上轮返回的助手消息、带 `call_id` 的工具调用和带密文的推理项，匹配时允许客户端原样回传或统一省略这些项的顶层 `metadata`。上游的 `internal_chat_message_metadata_passthrough` 按托管账号的输入规则移除后再比较。此前输入的元数据、工具调用 ID、参数、推理密文和消息内容仍须匹配。此处理仅用于计算摘要，不会改写返回给客户端的输出。
- 即使渠道没有透传 `Session-Id`、`Thread-Id` 或 `X-Codex-Window-Id`，网关也会按客户端提供的这些标识隔离连接。并行线程可共享 `prompt_cache_key`，但每个线程应使用独立且跨回合稳定的 `Thread-Id`。
- 空闲时继续处理 ping、pong 和关闭帧，收到关闭帧立即从池中移除。复用前用 ping/pong 确认连接有效。自动合成的 ID 在首个事件被明确拒绝为 `previous_response_not_found` 时，仅新建一次连接重发完整请求。已开始输出、写入后断线、取消或 `response.incomplete` 不入池、不做增量重放。预扣费仍基于客户端请求，结算依据上游 usage，传输减少并不等于计费 Token 减少。
- 消费日志 → 请求体传输可查看本次发送的 JSON 字节数和“上游 WS · 增量发送”或“上游 WS · 连接复用”。对应 `upstream_request_body.ws_delta` 和 `ws_reused`。日志悬浮提示、详情和导出均按 `ws_deflate` 显示帧压缩状态。大小按图片替换后、帧压缩前的 JSON 统计，不含协议开销。客户端发到网关的完整历史没有缩短。
- 上游为 Sub2API 时，确认账号允许 Responses WS V2。若大首包触发上游的 WS → HTTP 桥接，Sub2API 必须能重建包含助手回复的完整历史；上线前分别验证图片追问和对上轮回答的追问。此时 Sub2API 到模型侧仍可能发送完整历史。

### Codex、Chat 复用边界

- `client_metadata` 随请求转发。匹配 Codex 的 `x-codex-turn-metadata` 时，有明确 `thread_id` 才忽略每回合变化的 `turn_id` 和链路跟踪字段。会话、线程、窗口、`request_kind`、子任务、未知选项和认证头仍需匹配。摘要不修改实际发送的字段。
- 握手头不能在连接中途更新。若请求体已携带同一份回合元数据，下一帧保留新值。对于只有握手头的客户端，只有上游在握手响应声明 `X-Responses-WebSocket-Turn-Metadata: client_metadata` 时，复用帧才可把本轮获准转发的 `X-Codex-Turn-Metadata` 放入 `client_metadata.x-codex-turn-metadata`。旧上游仍要求实际头值不变。
- Chat 工具调用按转换器实际生成的空助手占位消息匹配，不忽略其他消息。若本次回放仅缺少上轮推理项，而之前的输入及可见输出均精确匹配，并有线程标识或匹配的 Chat 工具调用 ID，可以只复用连接、完整发送，不添加 `previous_response_id`。变更密文、工具参数或调用 ID 均不能用该路径缩短输入。

### 压缩和图片 URL

渠道额外设置中的 WebSocket 压缩开关对应 `setting.websocket_permessage_deflate`。OpenAI、Azure 和 Codex 的原生及桥接上游 Responses WS 默认协商 `permessage-deflate`，包括未配置此字段的旧渠道和托管 OAuth 账号。设为 `false` 可关闭协商。此开关独立于 HTTP 的 zstd/gzip 选项，不影响客户端连接和上游传输方式的选择。协商成功后，替换图片后仍达到 32 KiB 的消息使用无跨消息字典的压缩。较小消息或未协商成功的连接使用普通 JSON。

开启渠道的临时 URL 替换（`setting.responses_image_urls`，新渠道默认关闭）后，网关会处理 `response.create` 和原生 `response.steer` 中符合条件的图片，包括 `function_call_output` 和 `custom_tool_call_output` 的 `output` 数组中的 `input_image`。解码后不足 64 KiB 的图片保持原样。配置 `RELAY_IMAGE_CDN_URL` 时使用该域名，否则沿用临时图片服务地址。上游需要能访问这些签名 URL。非图片文件在 WS 消息中保持原样。

桥接连接先用原始输入匹配历史，再只改写要发送的内容。自动续接 ID 被明确拒绝时，按原始输入重新构建完整消息并替换图片。上游公布的消息大小限制按替换后、压缩前的 JSON 校验。读取也限制解压后的大小。修改压缩或图片开关后，新请求不会复用不同配置的空闲连接。

### 诊断与操作

在消费日志的“请求体传输”查看 `upstream_request_body`：

| 字段 | 含义 |
| --- | --- |
| `ws_reused` / `ws_delta` | 是否复用连接 / 是否合成续接 ID 并缩短输入。客户端显式 ID 不算自动增量。 |
| `ws_input_saved_bytes` | 少发的 `input` 字节数，不是压缩节省量，也不代表减少了计费 Token。 |
| `ws_dial_ms` / `ws_preflight_ms` | new-api 到直接上游的握手 / 复用探测耗时，缺失与 0 ms 不同。 |
| `ws_deflate` | 本次使用 WS 帧压缩。`size` 为图片替换后、帧压缩前的 JSON 字节数。 |
| `ws_image_urls` | 本次发出的 `response.create` 中实际替换或更新的图片 URL 数，零值省略。该计数不代表 CDN 缓存命中次数。 |
| `ws_miss_reason` | `cold` 无同一用户令牌渠道的空闲连接（含占用或过期），`scope` 身份或路由变化，`headers` 握手头变化，`options` 选项变化，`history` 历史不匹配，`previous_id` 显式 ID 不匹配，`disabled` 复用关闭，`unsupported` 不适用，`stale` 探测失败，`rejected` 自动续接被拒后完整重发，`missing_reasoning` 仅复用传输。 |

`prepare_stages_ms.ws_decode` 和 `ws_plan` 分别记录 WS 请求解析和匹配准备耗时。Sub2API 的 `ingress_ws_upstream_connected.dial_ms` 对应它到模型侧的建连，不要把 `conn_pick_ms` 当作建连耗时。同一连接后续回合不重新拨号，按 `ingress_ws_turn_timing` 统计回合和出站体积。`ingress_ws_idle_replaced`（1000）表示空闲连接正常让位，`ingress_ws_session_preempted`（1013）表示占用中的执行被替换。首字对比须按同一客户端、模型、推理档位、上下文长度及图片量分层，使用同一侧的相同计时字段。

升级建议先更新 Sub2API，再更新 new-api，从单渠道观察命中率、首字和中断率。需要停用桥接时仅关闭 `use_responses_websocket`；不要连带改动 `supports_responses_websocket`。如只想排查复用，设置 `reuse_responses_websocket: false` 保持逐请求 WS。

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

## GPT-6.2 及以后版本的提示词缓存

Chat Completions 转 Responses 时，HTTP 和 WebSocket 上游都保留客户端的 `prompt_cache_key` 和 `prompt_cache_retention`。直连 Codex 的适配器仅保留缓存键，移除不支持的保留时间。渠道参数覆盖仍可修改或删除缓存键。

- 按映射后模型名的最后一段判断版本，支持 `provider/GPT_6.3_ASTRA`、`gpt-6.10-sol` 和 `gpt-7` 等写法，不改写模型 ID。`system` 和 `developer` 消息按原顺序留在 `input` 中，不把中途追加的指令移到开头。
- 对 OpenAI、Azure、Codex 渠道的 Chat 转换请求，如果没有缓存键且能识别首轮用户消息，网关会根据用户、令牌、模型、工具和首轮前缀等生成 HMAC 缓存键。后续回复和追加指令不参与计算。该键在选定渠道后生成，不替代渠道亲和性规则；需要固定渠道时，请从首轮起显式提供同一个键。原生 Responses 不自动补键。
- 直连 Codex 的 OpenCode HTTP/SSE 请求只有在显式设置 `store: false`、提供非空缓存键、以用户消息开始并完整重放历史时，才将项目 `instructions` 放入首条 `developer` 消息。客户端仍收到原指令回显。使用 `previous_response_id`、`conversation`、`prompt`、混合指令、不透明历史、Compact 或任一端 WebSocket 时不做此转换。通过 OpenAI 渠道接入 Sub2API 时，由上游处理这项优化。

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

## GPT-6.3 Astra 音频输入（Sub2API）

将 Sub2API 作为 **OpenAI 渠道**接入：Base URL 填上游根地址（不带 `/v1`），密钥填 Sub2API 分组的 API Key。即使上游账号池使用 Codex OAuth，也不用在本地填 Codex OAuth JSON。启用 `gpt-6.3-astra` 并配置模型价格或倍率；上游分组须支持 Responses 原生音频，不能只支持 Chat Completions。普通 HTTP 请求无需打开 WebSocket 或请求体透传。

推荐直接 `POST /v1/responses`。以下是向网关发送本地 MP3 的示例（`NEW_API_BASE_URL` 不带 `/v1`）。文件内容只出现在请求体，不作为命令行参数：

```bash
python - <<'PY' | curl -sS "$NEW_API_BASE_URL/v1/responses" \
  -H "Authorization: Bearer $NEW_API_KEY" -H 'Content-Type: application/json' --data-binary @-
import base64, json, pathlib
clip = base64.b64encode(pathlib.Path('clip.mp3').read_bytes()).decode('ascii')
print(json.dumps({'model': 'gpt-6.3-astra', 'input': [{'role': 'user', 'content': [
    {'type': 'input_audio', 'audio_url': 'data:audio/mpeg;base64,' + clip},
    {'type': 'input_text', 'text': '请概括这段录音。'}
]}]}))
PY
```

- WAV 使用 `data:audio/wav;base64,...`。原始单声道 16 位小端 PCM 使用 `data:audio/pcm;base64,...`，并在同一个 `input_audio` 对象上设置 `"format":{"type":"audio/pcm","sample_rate":16000}`（按实际采样率填写）。`stream: true` 仍返回 SSE；WebSocket 的 `response.create` 使用相同的 `input`。
- `audio_url` 使用内联数据，不是远程下载地址。`file_id` 仅转发已有的上游文件引用，能否读取取决于对应上游账号；本接口不提供文件上传。多账号池建议直接内联。
- OpenAI、Azure、Codex 渠道映射到 Astra 后，带有 `{"type":"input_audio","input_audio":{"format":"mp3","data":"..."}}` 的 Chat 用户消息会自动转换成 Responses 并将结果转回 Chat 格式。显式请求体透传不做此转换，除非按上面的规则启用了上游 WebSocket。其他模型和纯文本请求沿用原路由策略。
- 预估不把 Base64 当作文本。可识别时长时按每秒 20 个计费输入 token 估算，容器解析遵循 `GET_MEDIA_TOKEN` 和 `GET_MEDIA_TOKEN_NOT_STREAM`；无法读取时长时每段暂估 256 个。结算使用上游 `usage.input_tokens`，不再加一次预估值。若上游提供 `input_tokens_details.audio_tokens`，日志显示音频明细；普通倍率默认按输入价，只有显式配置 `AudioRatio` 才调整音频部分。阶梯表达式使用 `ai` 时从 `p` 中扣除该部分。上游不返回音频明细时，不凭估算拆分实际账单。

## 客户端事件

握手成功后，网关等待客户端完整发送首条 `response.create` 消息，默认 60 秒。环境变量 `RESPONSES_WS_FIRST_FRAME_TIMEOUT` 以秒为单位，可设为 1–300，超出范围时使用默认值。分片上传共用这一时限。超时会返回 `408 request_timeout` 错误事件并关闭连接，客户端可重新连接后重发。此时尚未选择上游或预扣费用。该时限不影响后续回合。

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

- 原生 WS 转发时移除 `stream`，桥接到 Responses HTTP 时强制 `stream: true`。
- `background` 不受支持；只要传入该字段就会返回参数错误。
- `generate: false` 用于预热，原生 WS 保留显式 `false`。
- `stream_id` 等 WS 专用字段仅用于原生 WS 转发。
- 单连接同一时刻只允许一个活动回合。原生 WS 和 SSE 桥接都允许 `response.steer` 插话，独立并行请求需建立多个连接。
- 单连接最长保持 60 分钟。连接满 55 分钟后，网关会在当前回合结束、没有待处理插话且不等待工具结果时，以 WebSocket 关闭码 `1012` 通知客户端重新连接；已开始的回合仍可运行至 60 分钟硬上限。
- 上游返回 `websocket_connection_limit_reached`（或同义的 60 分钟到期消息）时，网关会关闭两端连接，向客户端发送 `1012` 重连信号，不再将该错误作为普通 `400` 转发并保留失效连接。未结算回合沿用原有退款流程；原始上游错误保留在请求日志中。
- 上游直接发送关闭帧 `1012`（服务重启）或 `1013`（稍后重试，包括会话被抢占）时，网关向客户端发送同码关闭帧，不先插入 `502` 错误事件，不自动重放，未结算回合仍退款。收到 `1013` 时应退避，若是会话抢占，先检查并行连接是否误用了相同执行标识。其他异常断连仍走原有错误处理。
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

一个连接可以顺序执行多个回合。`response.completed` 和 `response.incomplete` 会按实际 usage 结算。每个生成回合单独记录消费日志，零 usage 的 `generate: false` 预热回合不生成消费结算记录。连接直接中断且未收到终止事件时，按原有流程退回尚未结算的预扣额度。

### 本地 OpenAI OAuth 账号的续接与结算

- 直连 Codex 的 HTTP 请求和 WebSocket `response.create`（含预热）统一发送 `stream: true`、`store: false`。客户端仍按原请求接收 JSON、SSE 或 WS 事件。Compact 不发送这两个字段。手填密钥的 Codex 渠道沿用原行为。
- 普通 Responses 请求缺省 `instructions` 时不补空字符串。保留客户端提供的 `prompt_cache_options`、`request_country` 和 `access_programs`。流式选项只保留 `stream_options.reasoning_summary_delivery: "sequential_cutoff"`。每轮按开始时间应用[渠道的服务层级和定时切换设置](upstream-usage.md)，固定 `fast` 或 `ultrafast` 时不收取加速费。
- 客户端传入 `previous_response_id` 时，网关会核对本站用户、令牌、实际分组和本地上游账号。归属记录有效期一小时。启用 Redis 时由各节点共享，未启用时仅保存在本进程内。升级前的响应、已过期或无法验证的记录不能续接，网关会返回 400。此时请清空父响应 ID 并发送完整历史。渠道偏好和连接复用仍需分别检查。普通 HTTP 直连依然要求完整历史。
- 对 HTTP、SSE、WebSocket 及其桥接请求，`response.failed`、终止错误和取消事件带有有效用量时按已报告的用量结算一次，保留客户端错误，不再重放。终帧未提供有效计数时使用本轮已报告的累计用量。无用量时退回预扣。其他渠道沿用原有错误退款规则。
- 只有 `total_tokens` 且缺少可核对的输入输出拆分时，结算按输入 token 计，日志标明 `codex_total_only`，保留客户端的原始用量格式。图片工具按实际返回的结果去重，按每张图的质量和尺寸分别计费。失败或没有产物的图片项不加收图片费。
- 流内错误从 `error.code` 或 `error.type` 及对应的 `response.error` 字段识别限流。确认限流时按上游恢复时间冷却账号，已经写出 SSE 的请求仍通过流内错误结束。

使用日志详情中的上游时间按回合记录：发送 `response.create` 前记录开始时间，收到该回合首个上游事件时记录“上游返回首字”，收到终止事件时记录结束时间，不复用连接握手时间。“返回给用户首字”仍以首个非空内容增量计时，生命周期事件不计入该首字耗时。原生 WS 插话自动续接没有新的 `response.create`，其上游计时从网关接纳续接的 `response.created` 开始。SSE 桥接的自动续接按新 POST 计时。旧日志缺失的时间无法回填，更新后生成的新日志才包含这些时间点。

非零 usage 的预热回合仍按实际用量结算，消费日志附加 `ws_warmup: true`，使用日志及导出中的“WS”显示为“预热”。该标记按每条请求的 `generate: false` 设置，不影响同一连接后续的正式生成回合；历史记录没有该标记时继续显示“WS”。

## 中断响应（response.interrupt）

首帧仍须发送带模型的 `response.create`。收到 `response.created` 后，客户端可以在同一连接上用该响应的 ID 请求中断。仅支持以下三个字段和 `discard_partial_items` 模式。

```json
{
  "type": "response.interrupt",
  "response_id": "resp_123",
  "mode": "discard_partial_items"
}
```

- 原生 WS 将当前响应的中断请求发给上游，并转发确认或拒绝事件。收到 `response.interrupt.accepted` 后仍需等本轮终止事件，才能提交下一轮。网关按终止事件结算，不为中断单独计费。托管 Codex 收到原因是 `interrupted` 的 `response.incomplete` 时，只用已完成项补齐输出，不从增量重建被丢弃的内容。
- 如果最近的响应已经结束，网关在本地返回带对应 `response_id` 的 `response.interrupt.accepted`，不会再次结算或向上游重发。响应 ID 不匹配时返回 `response.interrupt.failed`，当前回合继续。
- SSE 上游无法接收中断帧。生成中返回 `response.interrupt.failed`（`interrupt_not_supported`），原请求继续到终止事件。客户端可在本轮结束后继续使用同一连接。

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
- `input` 可以是字符串或非空的 user 消息数组，内容支持 `input_text`、`input_image`、`input_file`。沿用敏感词检查。网关最多保留 128 条未处理插话，合计 input 不超过当前 WS 单条消息上限。
- `response.steer.accepted` 表示插话已排队。继续读取原响应及后续响应，不要重复提交已接受的指令。收到下一条 `response.created` 后，新的插话应使用新响应 ID。

### SSE 桥接

手动关闭上游 WS 和握手不支持升级时，网关都在当前连接上处理插话。正在流式返回的 HTTP 请求无法追加输入，网关会继续转发本轮输出，等上游返回终止事件并按用量结算。客户端可以在生成中或本轮结束后向最近的响应插话。

- 收到 `response.completed`、`response.done` 或 `response.incomplete` 后，网关按接收顺序合并排队的插话，沿用原请求参数自动发起一次新的流式 POST。续接独立检查并发、额度和计费。客户端无需再发 `response.create`。
- 若本轮需要客户端工具结果或审批，网关发送 `response.steer.pending` 和 `required_input`。客户端用相同的 `previous_response_id` 发送带工具结果的 `response.create`。网关把排队的插话放在工具结果前，本次使用客户端新指定的请求参数。
- 默认通过 `previous_response_id` 续接，指定了 `conversation` 时沿用该会话。对于 `store: false`、Codex 和 Gemini，网关在当前连接上用本轮输入、输出及插话组成续接上下文。合并后的输入受 WS 单条消息上限约束。普通客户端主动发起的下一轮仍遵循上文的 HTTP 续接规则。
- 原回合失败、取消，或续接在开始前被拒绝时，网关通过 `response.steer.failed` 返回对应的 `steer.id` 和原输入。断开连接会清空队列。网关不会跨连接重放插话。

### 原生 WS

- 原响应可能以 `response.incomplete`（reason 为 `steered`）或 `response.completed` 结束。上游自动发出的续接 `response.created` 会使用原请求设置建立独立计费回合；网关不会再向上游发送一次 create。
- 自动续接在收到 `response.created` 时进行价格和额度检查，通过后才向客户端转发。检查失败会返回相应错误并关闭连接，停止上游生成；已经完成的原回合仍按实际 usage 结算。
- 如果需要客户端工具结果或审批，上游通过 `response.steer.pending` 通知。按正常流程发送带相同 `previous_response_id` 的 `response.create`，由上游加入已排队的插话；该显式请求使用自己的参数。工具结果可以在 pending 通知到达之前提交。
- `response.steer.failed` 原样转发，只表示该条插话失败，不会退回或结束仍在生成的原回合。断开连接时，尚未结算的活动回合按原有规则退款。

实际插话能力由上游及模型决定；不支持时会返回上游的 `steering_not_supported` 等错误。协议参考：[OpenAI Mid-turn steering](https://developers.openai.com/api/docs/guides/steering)。
