# 渠道而外设置说明

该配置用于设置一些额外的渠道参数，可以通过 JSON 对象进行配置。主要包含以下两个设置项：

1. force_format
    - 用于标识是否对数据进行强制格式化为 OpenAI 格式
    - 类型为布尔值，设置为 true 时启用强制格式化

2. proxy
    - 用于配置网络代理
    - 类型为字符串，填写代理地址（例如 socks5 协议的代理地址）

3. thinking_to_content
   - 用于标识是否将思考内容`reasoning_content`转换为`<think>`标签拼接到内容中返回
   - 类型为布尔值，设置为 true 时启用思考内容转换

4. supports_responses_websocket
   - 声明渠道上游支持 Responses WebSocket 协议
   - 类型为布尔值，默认 true；只有显式设为 false 时才禁止处理 `GET /v1/responses`

5. use_responses_websocket
   - 仅将 HTTP/SSE 客户端的 Responses 和转为 Responses 的 Chat 请求通过 WebSocket 发送至上游，默认 false，独立于客户端 WebSocket 开关。

6. reuse_responses_websocket
   - 启用上游 WebSocket 时，允许复用已完成的连接，并在完整历史匹配时通过 `previous_response_id` 增量转发。默认 true，只有显式设为 false 时才关闭复用，不会自动开启上游 WebSocket。详见 [Responses WebSocket](../responses-websocket.md)。

--------------------------------------------------------------

## JSON 格式示例

以下是一个示例配置，启用强制格式化并设置了代理地址：

```json
{
    "force_format": true,
   "thinking_to_content": true,
    "proxy": "socks5://xxxxxxx",
    "supports_responses_websocket": false
}
```

--------------------------------------------------------------

通过调整上述 JSON 配置中的值，可以灵活控制渠道的额外行为，比如是否进行格式化以及使用特定的网络代理。
