# CC Switch 一键导入

## 管理配置

1. 超级管理员进入「系统设置 → 计费与支付 → CC Switch 配置」，新建一套 Codex 配置。填写配置名称、默认模型和思考等级，按需设置上下文长度、自动压缩阈值与 WebSocket。
2. 长度以 token 为单位。留空时沿用模型默认值。两项都填写时，自动压缩阈值最多为上下文长度的 90%。例如上下文为 1,000,000 时，可填 800,000。
3. 首次新建时默认勾选「设为默认配置」，保存前可以关闭。编辑其他配置并开启该选项即可更换默认配置。
4. 进入「分组定价」，选中分组，在「CC Switch 配置」中选择具体配置，保存分组设置。「使用默认配置」会解除该分组的显式绑定，之后跟随默认配置变化。

配置改名不影响绑定。已绑定的配置需要先在分组定价中解绑才能删除。修改只影响之后的导入，不会改写用户已保存的本机配置。

## 导入与匹配

在 API Key 列表中打开对应行的菜单，选择「CC Switch 一键导入」。服务端按 Key 保存的分组查找绑定。Key 未指定分组时使用所属用户的分组。未绑定的分组使用默认配置。没有可用配置时，弹窗展开手动填写区。

命中配置时自动选择 Codex。用户只需确认或选择接口地址，也可以展开「高级」临时修改应用、显示名称、模型和参数。关闭弹窗后丢弃本次修改。Claude 和 Gemini 仍按原有模型字段导入。

## 接入细节

- 管理端使用 `CCSwitchProfiles` 保存配置列表和默认配置 ID，使用 `CCSwitchBindings` 保存分组名到配置 ID 的映射。用户接口 `GET /api/token/:id/cc-switch` 校验 Key 归属，仅返回匹配的 Codex 参数，未匹配时返回 `null`。
- [CC Switch 深链接](https://github.com/farion1231/cc-switch/blob/v4.0.61/docs/guides/deeplink-site-integration-guide-zh.md) 的 `model` 参数提供默认模型。额外配置使用 `configFormat=toml` 和 Base64 编码的 `config`。为支持远程压缩，`[model_providers.custom]` 中固定写入 `name = "OpenAI"` 和 `wire_api = "responses"`，与用户可改的显示名称相互独立。实际使用远程压缩还需上游支持。
- `supports_websockets` 控制 Codex 直连网关的 WebSocket 选项。CC Switch 的本地代理模式可能重写连接配置。网关到上游的传输由[渠道设置](responses-websocket.md)单独控制。
- 导入链接包含 API Key 和用量查询凭据，请勿复制到日志、工单或公开页面。
