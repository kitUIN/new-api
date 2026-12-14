# Sub2API 交接：共享前缀缓存的并行 WS 不应互相抢占

## 待解决的问题

主任务和独立旁路提问（如 OMP `/btw`）可能使用不同的 WebSocket，却共享 `prompt_cache_key`，有时还共享 `session-id`。需要保留缓存亲和性，但不能仅凭共享标识就认定新连接是旧连接的重连。请在 Sub2API 侧区分**缓存选路**和**执行所有权**。本文仅用于交接，未修改 Sub2API。

## 现场证据与边界

- 2026-12-14 00:00–21:02（UTC+8），入口日志中 166 条 `GET /v1/responses` 均为 `101`。问题发生在升级成功后，不是 Nginx 握手返回 `502`。
- new-api 记录 26 次 `1013 session preempted by a newer connection`，其中 25 次中断生成，另 1 次发生在已完成回合后。逐条按时间和执行作用域指纹匹配到 Sub2API 的 `ingress_ws_session_preempted`；客户端均为 `omp/19.6.0`。20:22:47–20:30:02 的 22 次集中在同一作用域，`thread_id=- lane=main`。新请求先到，旧回合随后中断。
- 当时 new-api 把异常关闭转为 `status: 502` 的 WS 事件。日志未保留原始客户端握手头，也没有 `/btw` 命令标记，不能断言这些请求均由 `/btw` 触发。确认的是共享作用域导致的抢占，而非客户端的具体操作。
- 另有 2 次上游 `1012 StatusServiceRestart` 在 Sub2API 内变为 `1011 upstream websocket proxy failed`，不是同一原因。请单独评估能否保留 `1012`，不要把所有 `1011` 都改成重连信号。

## 两端职责

**new-api 本次改动**：原生 WS 在上游握手之前应用首帧的渠道和亲和性覆盖。默认模板透传 `Thread-Id`、`Session-Id`、`Session_id`、`X-Codex-Window-Id` 和 `X-Codex-Turn-Metadata` 等头，保留原 `prompt_cache_key`。直接收到 `1012` / `1013` 时不再额外发送 `502` 事件。详见 [接入说明](responses-websocket.md)。实际生效取决于客户端、代理和已保存的模板，不能假定每次都有 `thread-id`。

**Sub2API 待核对的路径**（相对 Sub2API 仓库根目录）：

| 文件 / 入口 | 核对事项 |
| --- | --- |
| `backend/internal/service/openai_ws_execution_scope.go` · `resolveOpenAIWSExecutionScope` | 当前优先取线程和执行分道，没有线程时回退到显式会话身份。区分强执行身份和弱缓存、会话信号。 |
| `backend/internal/service/openai_gateway_scheduling.go` · `explicitOpenAIRequestSessionID` | 会话头缺失时可能回退到 `prompt_cache_key`。不要全局删除该回退，账号亲和性仍需要它。 |
| `backend/internal/service/openai_ws_session_preemption.go` · `BeginOpenAIWSIngressSessionPreemptionWithClient` | 检查本地与 Redis 所有权、旧连接取消、连接缓存及 turn state 清理是否只影响同一执行流。 |
| `backend/internal/handler/openai_gateway_handler.go`、`backend/internal/service/openai_ws_forwarder_ingress.go` | 检查入口、重试、池化转发的注册及释放是否一致，特别是 `ctx_pool` 模式。 |

## 建议与验收

在隔离环境使用可控的模拟上游，保持主回合 A 处于 `response.created` 后、`response.completed` 前。另建连接 B，使用相同模型、同一租户和相同 `prompt_cache_key`，不提供 `previous_response_id`。先让 B 完成，再让 A 继续输出并完成。验证上游实际收到的握手头和每条连接的事件，不能只看 `101`。

| A / B 条件 | 预期 |
| --- | --- |
| 同会话、同缓存键、不同 `thread-id` | 两条连接都完成，输出、工具结果、增量上下文互不串用，不触发抢占。 |
| 只有相同 `prompt_cache_key`，没有线程或会话头 | 仍可命中同一账号；不能据此取消活动回合。弱身份下使用连接级状态或其他可靠隔离方式。 |
| 共享 `session-id`，无独立线程标识 | 不能仅凭共享会话头判定为重连；覆盖旁路提问、后台任务与两个普通并发请求。 |
| 同一强线程身份、相同分道，明确重连 | 保留原有接管语义，旧连接只关闭一次；旧所有者迟到的清理不能释放新租约或删除新状态。 |
| 同一线程、不同独立 `request_kind`，或不同租户 / API key | 保持分道和租户隔离，互不抢占。 |

同时覆盖单进程和多副本 Redis 路径。不要用随机缓存键绕过问题，不要取消全部重连保护，不要将每个请求的追踪 ID 当成稳定线程身份。确认每个回合只计费一次、中断时释放并发并退款，不自动重放已有输出的生成。观察抢占次数、活动回合中断率及缓存命中率；仅记录身份来源、脱敏指纹、分道和关闭码，不记录原始会话键、鉴权头或请求正文。
