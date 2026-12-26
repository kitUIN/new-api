# ChatGPT 配置助手签名与发布

默认由 new-api 在内存中用 Ed25519 签署每份下载的配置。Linux 和 Windows 节点都能直接签发，用户无需安装证书。助手在发出授权请求前验证签名。**这只保护签名覆盖的配置，无法证明整个 EXE 的发布者身份。** 请通过受信任的 HTTPS 站点分发。没有 Authenticode 时，Windows 仍可能提示未知发布者或阻止运行。

## 1. 生成部署专用密钥

在安全的管理环境中，从 new-api 仓库根目录运行一次。输出文件应位于仓库外，仅允许部署账号访问。在 Windows 上请事先限制目录的访问权限。

```powershell
go run ./scripts/codex-helper-keygen.go "$HOME/codex-helper-signing.env"
```

- 终端只显示 `CODEX_HELPER_PUBLIC_KEY`。将等号后的完整值填入 codex-helper 仓库的 GitHub Actions **Variables**，变量名为 `CODEX_HELPER_PUBLIC_KEY`。本地构建时把它设为同名环境变量。
- 输出文件仅包含 `CODEX_HELPER_SIGNING_SEED`。通过密钥管理系统将它注入每台 new-api 节点，保留 Base64 末尾的 `=`。工具拒绝覆盖已有文件。私钥禁止进入仓库、模板、构建环境或可读的管理设置。
- `CODEX_HELPER_KEYS` 继续用于 AES-GCM 授权加密。每项使用独立随机的 32 字节，格式为 `k2:<标准 Base64>,k1:<标准 Base64>`。首项签发，后续项可解密未过期授权。勿复用签名种子。

## 2. 构建并固定模板

1. 在 codex-helper 中更新 Cargo 版本和锁文件，使用对应的 `vX.Y.Z` 标签触发发布。标签构建必须提供公钥，PR 的测试公钥及其产物禁止用于生产。流水线检查 x64 和 Arm64 模板中编入的公钥，并将其记录在 `manifest.json` 的 `ed25519_public_key` 中。
2. 按 [环境变量示例](../.env.example) 配置仓库、版本号（不带 `v`）、配置服务 HTTPS 源、允许的推理地址和缓存路径。将受信 CI 运行摘要中的 `CODEX_HELPER_MANIFEST_SHA256` 固定在所有节点。不要从同一下载渠道同时信任文件和摘要。
3. 无 Windows 证书时留空 `CODEX_HELPER_SIGNER`。重启节点，进入「系统设置 → 运维 → ChatGPT 配置助手」启用 Windows 助手下载。启用时检查两套模板和密钥配对。下载时只修改已经验证的内存副本，签发成功后才创建授权记录。

同一签名方可以为多个配置源复用模板。独立运营方应各自生成密钥并构建模板。升级到资源格式 3 或轮换签名密钥时，先准备新模板，再同步切换所有节点的版本、清单摘要和签名种子。旧版资源不能用于新下载。保留旧授权加密密钥和原配置源，可让已下载的合法助手在有效期内继续兑换。

## 3. 设置引导中的一键傻瓜包

在 `/system-settings/operations/codex-helper` 配置推理地址、默认模型和推理强度，再设置「一键傻瓜包」的开关、密钥名称、分组、消费上限和有效期。已启用 Windows 下载的旧配置默认显示该入口。默认密钥名为 `Codex Helper`，分组跟随用户账号，消费上限留空表示不单独限制密钥额度，密钥有效期为 0 表示永不过期。助手短期授权到期不会撤销已创建的密钥。

用户在控制台设置引导中点击「一键傻瓜包」即可下载。浏览器优先读取 CPU 架构提示，其次检查平台及用户代理，无法识别时使用 x64。API 密钥列表用于管理和撤销密钥，不再显示下载按钮。

每次点击都会发起一次登录态 `POST /api/user/codex-helper/download`，请求体包含 `quick_setup: true`、`arch` 和当前展示配置对应的 `url`。一键请求不接受已有密钥 ID 或完全访问授权。服务端按管理员配置和用户权限检查分组、模型和密钥数量上限，签发成功后在同一事务中写入新密钥和短期授权。提交后即使浏览器取消保存或传输中断，密钥仍会出现在列表中，可手动撤销。专属 EXE 不应转发。

## 4. 可选的 Windows 代码签名

有正式证书时，将 `CODEX_HELPER_SIGNER` 设为签名适配器的绝对路径。Windows 可使用 codex-helper 的 `scripts/sign.ps1`、`scripts/resource.ps1` 和由 `scripts/signer.example.psd1` 创建的 `signer.psd1`。将它们放入限制写入的目录，配置 SignTool、签名账号证书指纹、时间戳服务、受限工作目录、可信清单、清单摘要及 `AllowedOrigins`。Linux 可使用连接隔离签名机的客户端。

适配器依次支持 `check <manifest-sha256> <origin>`、`sign <file> <arch>`、`verify <file> <arch>`。服务端把双签要求写入 Ed25519 签名内容，签名器校验模板和允许的配置源，再签署 EXE 并验签。任一步失败都终止下载。助手还会调用 Windows 的 WinVerifyTrust，移除代码签名将导致验证失败。
