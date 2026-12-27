# 持续集成与发布验收

[验证工作流](../.github/workflows/backend.yml) 保留 `backend` 汇总检查。PR 新提交会取消同一 PR 的旧验证。发布任务等待目标提交的验证完成，手工 Docker 构建先把输入标签解析为提交，再检出同一个提交构建。

| 触发条件 | 运行内容 |
| --- | --- |
| PR | 前端测试、类型检查与构建，变更前端源码的 ESLint 和 Prettier 检查，工作流静态检查，Go 模块测试、架构依赖检查、Vet、全量测试、三库与 Redis、Race、Linux 启动与重启 |
| `nacho` 和 `alpha` 推送 | 核心验证、兼容版切换、双实例准入、Redis 重连和 SSE 中断 |
| 发布标签 | 额外运行性能基准和重复故障测试。各平台原生检查二进制文件后汇总发布 |
| 手动运行验证 | 启动完整验收和性能测试，额外报告前端全仓样式问题 |
| 每日 UTC 19:17 | 完整验收、600 秒双实例并发测试、性能基线和前端全仓样式报告 |

全仓样式检查暂时只报告存量问题。PR 对新增、修改、复制或改名的前端源码执行阻断检查。前端构建使用 [Bun 版本](../web/.bun-version) 和已提交的 [锁文件](../web/bun.lock)。[Go 版本](../.go-version) 指定 CI 工具链，模块支持的最低版本见 [go.mod](../go.mod)。

## 验证构建

```sh
(cd web && bun install --frozen-lockfile && bun run test && bun run build:check)
go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.9 -shellcheck= -pyflakes=
python3 scripts/check-backend-imports.py
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./internal/... ./controller/... ./service/... ./model/... ./relay/... ./middleware/... ./pkg/updatemaint
go build ./...
```

Go 全量回归在 CI 中额外收集跨包覆盖率。下载 `go-tests` 产物，在解压目录执行 `python3 /path/to/scripts/ci-report.py tests tests.jsonl` 可查看含子测试的结果和 `coverage.txt`。缺少三库资金、支付或 Redis 必测用例会导致报告步骤失败。进程外的二进制验收不计入 Go 单测覆盖率。

## 集成环境

只给 `PLAN_TEST_MYSQL` 和 `PLAN_TEST_POSTGRES` 提供可丢弃的数据库。测试会迁移表、创建用户、改动钱包和订阅。未设置连接串时，本地仅使用 SQLite。MySQL、PostgreSQL 使用两个连接并发争用同一资源，SQLite 内存库使用一个连接。CI 的 MySQL 5.7 和 PostgreSQL 12 并不覆盖所有支持的数据库版本。

`RELAY_TEST_REDIS_ADDR` 只能指向专用空 Redis，测试使用 DB 0 和 DB 2。每轮重新创建实例。未设置时使用 miniredis。双实例验收使用另一台专用容器，主动断开普通客户端连接，不可与其他任务共享。

```sh
go test -count=1 -v ./model -run '^Test(LedgerDialects|RedisRelayBatchWriter|RedisIndependentAdmissionClients)$'
```

## 进程和升级验收

在仓库根目录构建原生可执行文件。脚本为每次验收创建临时 SQLite 库和回环模拟上游，子进程使用独立工作目录和环境。测试库关闭主机资源阈值拦截，以免共享 Runner 的负载影响计费断言。Unix 检查 SIGTERM 正常退出，Windows 仅验证终止后重启和持久化数据。

```sh
bin=$(mktemp -d)/new-api
go build -ldflags "-X github.com/QuantumNous/new-api/common.Version=ci-local" -o "$bin" .
bash scripts/check-version.sh "$bin" ci-local
python3 scripts/gateway-smoke.py "$bin"
```

扩展验收需要已编译的兼容版和独立的 Redis 7 容器。以下命令只清理本次创建的容器。

```sh
(
  set -eu
  redis=$(docker run -d --rm -p 127.0.0.1::6379 redis:7-alpine)
  trap 'docker stop "$redis" >/dev/null' EXIT
  python3 scripts/gateway-smoke.py "$bin" --compat /path/to/compat --redis-container "$redis" --soak 60
)
```

[验证工作流](../.github/workflows/backend.yml) 固定兼容提交 `e3c8e9f7da40845abf2eca3266a6d562f12086b0`。先用兼容版初始化，再依次用候选版、兼容版、候选版处理同一个数据库里的请求。更新基线前应验证新旧版本都能读取升级后的余额、令牌和日志。该演练只证明指定版本之间的 SQLite 兼容性。

双实例共享主库和 Redis。上游阻塞时另一个实例应返回 429，限流请求不得到达上游或扣款。断开 Redis 客户端后再次请求，核对钱包、令牌、日志与成功次数。重启并打开一个排队名额，再断开正在输出的 SSE，在模拟上游结束前检查另一个实例能否继续处理排队请求。结束后确认队列、活动租约和事件流清空。

## 发布和性能报告

- `nacho` 分支的[持续发布](../.github/workflows/continuous-release.yml)使用 `continuous-r00000103-abcdef0` 格式。按标签字符串降序排列时，`r` 让新标签排在旧数字标签之前，构建号补齐到八位以保持数字顺序。系统更新兼容 `continuous-99-ee877e1` 等旧标签，在连续构建之间按构建号判断是否有更新，避免误降级。
- 同一次运行通过 `web-dist` 传递已验证的前端。普通 Docker 构建默认从源码生成前端，发布任务显式选择 `FRONTEND_SOURCE=verified`。
- Linux、macOS、Windows 和适用的 Electron 安装包分别上传产物。Linux arm64 在原生 Runner 上验证。Docker 按架构验证镜像摘要和启动结果，签名后使用这两个摘要生成多架构清单。只有符合 `v1.2.3` 或 `1.2.3` 格式的标签更新 `latest`。
- [基准测试](backend-modular-monolith-plan.md#71-可复用的验证命令) 每项运行三次。报告使用中位数，记录请求准备和首字节 P95、每请求 SQL 次数、分配量及耗时。夜间任务保存基线，仅在 CPU 型号匹配时展示变化，暂不按波动百分比阻断发布。对比前检查环境和负载，排队时间见 `lifecycle` 产物。
- `performance` 产物保留 30 天，包含原始输出、当次中位数和故障重试记录。恢复测试随机排序执行五轮，覆盖任务存储故障、重复领取、日志重领、重绑中断、WebSocket 取消与重试边界。
