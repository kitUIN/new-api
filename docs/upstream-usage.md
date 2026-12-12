# 上游账号与用量同步

管理员在「管理员 → 上游账号」（`/upstream-accounts`）添加上游。每个上游一个标签，名称留空时使用 Base URL。

1. 填写 Base URL、access_token、refresh_token 和采集间隔（1–1440 分钟，默认 5 分钟）。
2. 保存会触发主节点自动同步，不需要逐个填写账号 ID。也可点击「立即同步」。
3. 在当前上游下按邮箱、本地 ID 或上游 ID 搜索。点击账号卡片的「绑定分组」，可选择多个本地分组。

后台每 15 秒检查一次到期配置，最多同时采集 4 个上游。同一个上游的请求顺序执行；单次 HTTP 请求超时为 30 秒。

## 同步流程

- 先请求 `GET {base_url}/api/v1/admin/accounts?page=1&page_size=20&platform=&status=&type=&privacy_mode=&group=&search=&lite=1&include_scheduler_score=0&sort_by=name&sort_order=asc&timezone=Asia%2FHong_Kong`，递增 `page` 直到取齐 `data.total` 个账号。无状态过滤。只提取 `id`、`credentials.email`（为空时用 `extra.email`）、`credentials.plan_type`、`credentials.subscription_expires_at` 和 `status`。不把令牌有效期 `credentials.expires_at` 当作订阅到期时间。
- 本地 `id` 为数据库自增主键；以 `(provider_id, account_id)` 匹配上游账号。同一上游重复同步和旧版手动添加的账号沿用原本地 ID、分组和最近成功用量。不同上游的相同 `account_id` 互不影响。
- 全部分页成功后在事务中更新清单，移除该上游已不存在的账号及绑定。分页失败、数量不符或 ID 重复时，保留原清单和快照，标记本次同步失败。仅完整的空列表会清空本上游的全部账号。
- 再逐个请求 `GET {base_url}/api/v1/admin/accounts/{account_id}/usage?timezone=Asia%2FShanghai`。单个账号用量失败不影响后续账号，并保留其最近成功快照。
- 列表和用量请求均使用 Bearer access_token。遇到 HTTP 401 时调用 `POST {base_url}/api/v1/auth/refresh`，请求体为 `{"refresh_token":"..."}`，保存返回的新令牌后重试。每轮同步全程最多刷新一次。

令牌仅保存在服务端，查询配置不会返回令牌。编辑时留空保留已有令牌；更换 Base URL 时须重新填写两个令牌，并清除旧地址的账号、分组绑定及用量快照。

## 分组用量

分组监控中的电池替代 Juice 及其历史图：

- 百分比为绑定账号的平均 **7d 剩余量**，即各账号 `100 - utilization` 的平均值。
- 分组监控中平均 7d 剩余量为 0% 时，隐藏电池图标，改为左侧灰色重置图标搭配右侧粗体重置倒计时；满一天显示 `x d x h`，不足一天显示 `x h x m`，每 30 秒更新。多账号取最早的 7d 重置时间；时间缺失显示“—”，已到重置时间显示 `0 h 0 m`，等待下一次采集确认。
- 剩余量小于 10% 为红色，10%–30% 为黄色，大于 30% 为绿色。
- 右下角圆环为平均 **5h 剩余量**。所有账号 5h 使用量为 0 时隐藏圆环；平均剩余量为 0 时显示警告。
- 未绑定账号、任一绑定账号获取失败或快照超过「两倍采集间隔 + 60 秒」时，直接隐藏电池按钮及百分比。有效的 0% 剩余量仍正常显示。
- 点击电池查看各账号 5h/7d 剩余进度条，以及「请求数、已用金额 / Tokens、预测金额 / Tokens、重置时间」。两个窗口的请求数分别取自各自的 `window_stats.requests`，保留实际的 0 次，缺失时显示“—”。金额使用 cost（USD），Tokens 使用 K/M/B 简写；预测值为已用金额或 Tokens 除以已用比例，表示估算总额度，非按时间推算的消费预测。使用率为 0、数据缺失或异常时预测显示“—”。重置时间使用相对时间，悬停可查看具体时间；不返回或显示 user_cost。失败时可在管理员的上游账号页查看标记为历史数据的最后成功快照。

`/api/upstream-usage` 下的配置、同步和分组绑定接口均要求管理员权限。配置保存成功返回 `data.id`。`PUT /api/upstream-usage/:id/accounts/:accountId/groups` 按上游和**本地账号 ID** 更新绑定，提交 `{"groups":["default"]}`，空数组解除全部绑定。

「5h / 7d 用量详情」按权限读取已绑定账号，并分开缓存：

- 管理员使用 `GET /api/upstream-usage/groups`，额外显示脱敏邮箱（如 `al***@example.com`）、订阅层级、订阅到期时间和账号状态。完整邮箱仅在管理员的上游账号页提供。
- 公开只读接口 `GET /api/perf-metrics/upstream-usage` 仅返回已绑定账号的用量，不返回上游名称、地址、邮箱、订阅资料、账号状态或任何令牌。

配置与快照存储于两个独立的 GORM 表，服务启动时自动迁移；不改变渠道余额查询或原有 Juice 后台任务。
