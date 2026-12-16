# 上游账号与用量同步

管理员在「管理员 → 上游账号」（`/upstream-accounts`）添加上游。每个上游一个标签，名称留空时使用 Base URL。

1. 填写 Base URL、access_token、refresh_token 和采集间隔（1–1440 分钟，默认 5 分钟）。
2. 保存会触发主节点自动同步，不需要逐个填写账号 ID。也可点击「立即同步」。
3. 在当前上游下按昵称、邮箱、本地 ID、上游 ID 或 7d 窗口 ID 搜索。点击账号卡片的「绑定分组」，可选择多个本地分组。

后台每 15 秒检查一次到期配置，最多同时采集 4 个上游。同一个上游的请求顺序执行；单次 HTTP 请求超时为 30 秒。

## 同步流程

- 先请求 `GET {base_url}/api/v1/admin/accounts?page=1&page_size=20&platform=&status=&type=&privacy_mode=&group=&search=&lite=1&include_scheduler_score=0&sort_by=name&sort_order=asc&timezone=Asia%2FHong_Kong`，递增 `page` 直到取齐 `data.total` 个账号。无状态过滤。只提取 `id`、`name`（账号昵称）、`credentials.email`（为空时用 `extra.email`）、`credentials.plan_type`、`credentials.subscription_expires_at` 和 `status`。不把令牌有效期 `credentials.expires_at` 当作订阅到期时间。
- 接口和数据库保留 `credentials.plan_type` 原值。账号卡片将 `prolite`、`pro` 分别显示为 `Pro 100`、`Pro 200`，与 `pro100`、`pro200` 一致。
- 本地 `id` 为数据库自增主键；以 `(provider_id, account_id)` 匹配上游账号。同一上游重复同步和旧版手动添加的账号沿用原本地 ID、分组和最近成功用量。不同上游的相同 `account_id` 互不影响。
- 全部分页成功后在事务中更新清单，移除该上游已不存在的账号及绑定。分页失败、数量不符或 ID 重复时，保留原清单和快照，标记本次同步失败。仅完整的空列表会清空本上游的全部账号。
- 再逐个请求 `GET {base_url}/api/v1/admin/accounts/{account_id}/usage?timezone=Asia%2FShanghai`。单个账号用量失败不影响后续账号，并保留其最近成功快照。
- 列表和用量请求均使用 Bearer access_token。遇到 HTTP 401 时调用 `POST {base_url}/api/v1/auth/refresh`，请求体为 `{"refresh_token":"..."}`，保存返回的新令牌后重试。每轮同步全程最多刷新一次。

令牌仅保存在服务端，查询配置不会返回令牌。编辑时留空保留已有令牌；更换 Base URL 时须重新填写两个令牌，并清除旧地址的账号、分组绑定及用量快照。

## 分组用量

分组监控中的电池替代 Juice 及其历史图：

- 电池百分比显示 **7d 剩余量**，右下角圆环显示 **5h 剩余量**。两个窗口分别汇总绑定账号的已用金额（`window_stats.cost`）和预计总额度，剩余百分比为 `100 × (1 − 已用金额合计 ÷ 预计额度合计)`。例如两个账号分别已用 20 / 100 和 240 / 300 美元，合计剩余 35%，而非 50%。
- 单账号直接使用上游报告的剩余比例。多账号中若有账号尚未使用、缺少金额或无法估算正的总额度，但所有账号的使用率均有效，则该窗口暂按各账号剩余比例的平均值显示，避免漏算账号。
- 分组监控中 7d 剩余量为 0% 时，隐藏电池图标，改为左侧灰色重置图标搭配右侧粗体重置倒计时；满一天显示 `x d x h`，不足一天显示 `x h x m`，每 30 秒更新。多账号取最早的 7d 重置时间；时间缺失显示“—”，已到重置时间显示 `0 h 0 m`，等待下一次采集确认。
- 剩余量小于 10% 为红色，10%–30% 为黄色，大于 30% 为绿色。
- 所有账号 5h 使用量为 0 时隐藏圆环；5h 剩余量为 0 时显示警告。
- 未绑定账号、任一绑定账号获取失败或快照超过「两倍采集间隔 + 60 秒」时，直接隐藏电池按钮及百分比。有效的 0% 剩余量仍正常显示。
- 点击电池查看各账号 5h/7d 剩余进度条，以及「请求数、已用金额 / Tokens、预测金额 / Tokens、重置时间」。两个窗口的请求数分别取自各自的 `window_stats.requests`，保留实际的 0 次，缺失时显示“—”。金额使用 cost（USD），Tokens 使用 K/M/B 简写；预测值为已用金额或 Tokens 除以已用比例，表示估算总额度，非按时间推算的消费预测。使用率为 0、数据缺失或异常时预测显示“—”。重置时间使用相对时间，悬停可查看具体时间；不返回或显示 user_cost。失败时可在管理员的上游账号页查看标记为历史数据的最后成功快照。

`/api/upstream-usage` 下的配置、同步和分组绑定接口均要求管理员权限。配置保存成功返回 `data.id`。`PUT /api/upstream-usage/:id/accounts/:accountId/groups` 按上游和**本地账号 ID** 更新绑定，提交 `{"groups":["default"]}`，空数组解除全部绑定。

「5h / 7d 用量详情」按权限读取已绑定账号，并分开缓存：

- 公开只读接口 `GET /api/perf-metrics/upstream-usage` 仅返回已绑定账号的用量，不返回上游名称、地址、账号昵称、邮箱、订阅资料、账号状态或任何令牌。
- 已登录的普通用户使用 `GET /api/user/group-upstream-usage`，可额外查看账号昵称和订阅等级。昵称为邮箱时脱敏显示（如 `al***@example.com`），不返回独立的邮箱字段。
- 管理员使用 `GET /api/upstream-usage/groups`，除昵称和订阅等级外，还可查看脱敏邮箱、订阅到期时间和账号状态。完整邮箱仅在管理员的上游账号页提供。

## 日志中的上游账号

- 管理员在使用日志详情中可看到请求实际命中的账号昵称、上游 ID 及匹配到的本地 ID。「上游账号」列默认隐藏，可在列设置中开启。列和 Excel 导出优先显示昵称，未匹配或昵称为空时显示上游 ID。个人日志和令牌查询不返回这些字段。
- 日志按请求当时的渠道 Base URL 和上游账号 ID 匹配当前账号清单，不用分组绑定猜测，重试只看最终尝试。已有这两个字段的历史日志也能显示最近同步的昵称。昵称使用邮箱时，除管理员账号清单外按邮箱脱敏显示。
- 只有账号 ID、没有有效 7d 窗口 ID 时，日志仍保存规范化地址和账号 ID，但不生成窗口统计或快照。

## 7d 额度周期对账

管理员进入「数据看板 → 7d 额度周期对账」（`/dashboard/seven-day-windows`），无需加载模型图表。默认查看含今天在内的近 30 个自然日，可自选日期、按本站用户名筛选，或搜索上游、账号昵称、脱敏邮箱、账号 ID 和窗口 ID。上游账号卡片显示最近一次成功采集的 `seven_day.window_id`。窗口标识只用于相等性比较，不按自然周、请求时间或重置时间推算。

- HTTP / SSE 从上游响应头 `X-Sub2API-Account-ID` 和 `X-Sub2API-7d-Window-ID` 取值。Responses WebSocket（含 HTTP / SSE 桥接）只取每轮 `response.completed` 或 `response.done` 顶层 `sub2api.account_id` 和 `sub2api.seven_day_window_id`，不使用握手、`response.created` 或上一轮的值。
- 只有两个 ID 都有效时，才随最终消费日志保存 **渠道 Base URL + 上游账号 ID + 7d 窗口 ID**。匹配时统一主机名大小写、默认端口、末尾斜线和 WS/HTTP 协议，保留路径区别，不记录 URL 的认证信息、查询参数或片段。窗口 ID 区分大小写。上游私有响应头、事件元数据不透传给客户端；普通日志和公开分组用量不返回窗口标识。
- 每次采集时更新当前账号快照，并为每个不同窗口单独保留最近一次成功快照。切换窗口不覆盖旧窗口；缺少标识不代表重置，`utilization_unknown: true` 不算已用 0%。同步失败或过期时标为上次快照。尚未采集到相同窗口时仍列出本地统计，上游数据留空。删除上游或更换地址会清理其窗口快照，不改写消费日志。
- **周期时间**：分别记录上游明确提供的 `seven_day.started_at` 和 `seven_day.resets_at`（RFC 3339）。重置时间是上游报告的额度重置点。后续快照缺失时间字段时保留已记录的值。接口顶层 `started_at`、`resets_at` 使用 Unix 秒，未知时省略，绝不按重置时间倒推七天。
- **观测时间**：每个窗口保存首次和最近一次成功采集时间（`first_seen_at`、`fetched_at`），升级前的历史快照仅能追溯到保留下来的采集时间。`first_call` 和 `last_call` 为整个窗口中符合用户筛选的已保留消费日志首末时间。若上游未给出某一端的时间，该端显示调用和采集中最早或最晚的已知观测，标为「首次观测」或「末次观测」，不等于真实起止时间。悬停「本地」可查看本地首末调用。
- `GET /api/data/seven_day_windows?start_timestamp=...&end_timestamp=...&username=...&keyword=...&p=1&page_size=10` 仅管理员可调用。起止时间是含边界的 Unix 秒，选出期间有消费的窗口，然后合计这些窗口的**全部已保留消费日志**；可选 `username` 同时限制选窗和本地合计。上游请求数、Tokens、美元费用、使用率和重置时间是账号整个窗口的最后采集值，不按本站用户过滤。采集延迟、其他来源调用、缺失标识和日志清理均可能导致两侧不同。
- `keyword` 在分页前匹配。传 `p` 或 `page_size` 时返回 `data: {page, page_size, total, items}`，每页最多 100 条；两者均省略时兼容原数组响应。按整个周期的最后调用时间倒序、窗口键升序排列。分页查询先用日志索引筛选活跃窗口，再仅对当前页汇总消费、读取用量快照，不跨库联表。

### 升级与日志索引

主节点启动时迁移主库 `upstream_window_snapshots` 和日志库 `logs.upstream_*`。从 `continuous-67-784062a` 升级时，主库新增 `first_seen_at`、`started_at`、`resets_at` 三个快照字段和 `relay_sessions.last_channel_id`。先让一个主节点完成迁移并验证中继请求，再接入新版从节点。使用 Redis Streams 时需升级所有日志写入节点。该功能沿用消费日志开关和保留策略，不补推上线前的请求归属，不改变计费或退款流程。

新建 `logs` 表时自动建立两个对账索引。已有表只补缺失的列和必要索引，不自动修改已有列类型，也不在启动时扫描历史数据补建对账索引。旧版 `idx_logs_window_key` 会保留；没有新索引仍可对账，但大表查询可能较慢。

如需加速对账，在**实际日志库**（配置 `LOG_SQL_DSN` 时不是主库）检查已有索引和磁盘余量，低峰期只创建缺少的索引。下列为 SQLite 的语句，需安排写入维护窗口：

```sql
CREATE INDEX idx_logs_window_activity ON logs (type, created_at, upstream_window_key);
CREATE INDEX idx_logs_window_totals ON logs (upstream_window_key, type, created_at, quota, prompt_tokens, completion_tokens);
```

- PostgreSQL：把每条语句的 `CREATE INDEX` 换成 `CREATE INDEX CONCURRENTLY`，在事务块外逐条执行，完成后确认 `pg_index.indisvalid` 为真。
- MySQL InnoDB：在每条语句的分号前加 ` ALGORITHM=INPLACE LOCK=NONE`。若数据库不支持，另排维护窗口，不在高峰期降级到阻塞式建索引。
