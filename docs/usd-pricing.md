# 模型价格与美元结算

## 定价

按量价格保存在 `ModelTokenPrices`。每个模型的输入和输出各有独立的美元单价，单位为每百万 token。管理员可以分别填 0，例如下列模型的输入和缓存读取免费，输出每百万 token 收取 3.75 美元。

```json
{
  "example-model": {
    "input": 0,
    "output": 3.75,
    "cache_read": 0,
    "cache_write": 1.2,
    "cache_write_1h": 1.8,
    "image": 2,
    "audio_input": 5,
    "audio_output": 10
  }
}
```

- `input` 和 `output` 都必须填写。可选价格留空时，缓存读写、图片输入和音频输入沿用输入价，音频输出沿用输出价。长时缓存写入先沿用普通写入价，再回退到输入价。明确填写 0 始终表示免费。
- `ModelPrice` 保存按次价格，单位为美元/次。常规中转优先使用已启用的阶梯表达式，其次是按次价，最后是按量价。切换按次、按量时，管理端通过 `ModelPricing` 一次提交两张表，后端校验后用一条数据库语句保存，成功后一起发布。重置按量价格会读取 `setting/ratio_setting/token_prices.json`，保留按次和阶梯配置。
- `PreConsumedQuota` 是预估用的最低输入 token 数。文本预扣还会用最大输出 token 数乘以输出价。结算用请求保存的价格和实际用量。分组、限时窗口、订阅和服务等级折扣仍按各自规则生效。仅返回总 token 数的异步任务沿用提交时的输入价。
- 费用按互不重叠的 token 数分别乘以单价，求和后除以 1,000,000。上述模型处理 1,000 个普通输入和 200 个输出 token，分组系数为 1 时计费 0.00075 美元。
- `GET /api/pricing` 的按量模型提供 `token_prices`。开放 `GET /api/ratio_config` 后可获取 `token_prices` 和 `model_price` 两张表。上游同步把 OpenRouter 的每 token 价格换成每百万 token 价格，models.dev 直接使用每百万 token 价格。旧网关的倍率仅在导入时解读。

## Responses 图片生成工具

Responses（含 Codex 和经 Responses 转换的 Chat）按本轮实际生成的图片计费。流中的完成事件与最终响应按产物去重，工具声明、预览、失败项和无结果的调用不收费。独立的 `/v1/images/*` 继续使用对应渠道的模型定价。

优先使用上游 [`tool_usage.image_gen`](https://developers.openai.com/api/reference/resources/responses/methods/retrieve) 的整轮用量。它和主模型的 `usage` 分开计费，多张图共用一次汇总。按 [OpenAI 标准价格](https://developers.openai.com/api/docs/pricing#image-generation)，每百万 token 的图片输出为 $30，文本和图片输入分别为 $5 和 $8，缓存命中部分分别为 $1.25 和 $2。只返回输入总数时按文本价计算，只有缓存总数时优先抵扣图片输入。没有报告的输入用量不估算。

缺少有效图片输出用量时，按[官方计算器](https://developers.openai.com/api/docs/guides/image-generation#calculating-costs)逐张估算并求和。默认采用 [Codex 使用的 GPT-Image-2](https://learn.chatgpt.com/docs/image-generation)，上游工具明确返回 GPT-Image-2.5 或 GPT-Image-2.6 时使用相应公式。画质或尺寸缺失、为 `auto` 或无效时，分别按 `medium` 或 `1024x1024` 估算。分组倍率只应用一次。例如，GPT-Image-2 生成一张 `medium`、`1536x1024` 的图片估算为 1,372 个输出 token，原价 $0.04116，倍率 0.17 后为 $0.0069972，另计主模型用量和已报告的生图输入。

消费日志的 `other.image_generation_call_price` 保留倍率前的整轮工具金额，`image_generation_call_count` 为去重后的图片数，`image_generation_usage` 记录计价用量，其中 `estimated_output` 标明是否估算输出。历史账单沿用原金额。

## 金额与升级

钱包、临时额度、令牌余额、订阅用量、退款和日志中的 `quota` 等金额字段均按美元读写，JSON 使用数字。`money.USD` 在账本边界保留 9 位小数。人民币与自定义币种用于展示和支付换算，支付渠道的分币字段仍保持其约定。统计中的 token 数量仍为整数。

1. 升级前停止旧节点写入，等进行中的请求、旧日志队列和统计落库完成，备份主库和独立日志库。如有外部应用直接读取金额或提交余额调整，同步切换到美元字段语义。
2. 先启动一个主节点。首次迁移读取原有 `QuotaPerUnit`，缺省按旧版本的 500,000 处理。原整数余额和历史金额除以旧换算值。旧按量价格按原有效值转换，保留曾经生效的模型特例。已有 `ModelTokenPrices` 时优先保留。旧倍率配置不再参与运行时定价。
3. 迁移会更新金额列和历史 JSON。主数据和日志各自带有迁移标记，可在中断后重试。大表需预留维护时间和磁盘空间。核对余额、限时临时额度、按量和按次样例及历史账单后，再启动其他节点。
4. 旧版和新版对相同金额字段的理解不同。回退旧版本时需要同时恢复升级前的数据库备份。
