# RelayIM-Go 本地冻结记录

2026 年 12 月 14 日，墨尔本。本轮功能范围已封版。保留现有项目名、代码历史和修改，未打 Git 标签、推送或部署。

## 验收路径

1. 运行 `node frontend/server.mjs`，打开 [本机演示](http://localhost:3000/#demo)。在照片下评论、收藏、引用回复，再打开双端演示，试断线补收。退出演示可切换到账号登录。演示内容仅在页面内有效。
2. 使用 [Web 配置](../frontend/README.md) 连接真实服务。登录两个不同用户，发送图片和普通文件。让接收端离线，再登录核对文件、收藏和原文。尝试编辑、撤回、@ 提醒、发布或清除群公告。检查群成员权限和旧版本冲突。
3. 从桌面和窄屏查看外观与背景，点击收藏或引用回看旧消息。观察阅读回执与离线同步进度分别变化。完整约定见 [聊天功能与数据边界](CHAT_TOOLS.md)。

## 本次运行证据

| 范围 | 实际结果 |
| --- | --- |
| 本地 Go | `go test -count=1 -mod=readonly ./...` 与 `go test -race -count=1 -mod=readonly ./...` 通过。40 个有测试的包，另 36 个包无测试文件。未配外部依赖的条件用例会跳过。`go vet`、`go mod verify`、API 重生成一致性、仓库凭据检查通过 |
| 接口契约 | 49 条路由经真实 HTTP 进入生成的处理器和运行时适配器。修复测试退出时的竞争后，`go test -race -shuffle=on -count=8 ./tests/contracts` 通过 |
| 本地前端 | `node --test frontend/*.test.js` 28 项通过。Chrome 固定响应的 smoke 9 组、management 5 组和内存演示 6 组通过。Chrome 与 Playwright WebKit 分别通过聊天演示 6 组、IndexedDB v5 到 v6 升级 1 组及布局 22 种 |
| 真实依赖 | 本机隔离运行 MySQL 8、Redis、Kafka、etcd、MinIO、Canal 和两个 Realtime 进程。`TestChatToolsRealServices`、Phase6 的 5 个集成用例、登出拒绝旧连接、真实 MySQL 迁移与恢复测试通过 |
| 真实浏览器 | `scripts/browser-backend-e2e.mjs` 在 Chrome 通过 13 组。`scripts/browser-chat.mjs` 在 Chrome 和 WebKit 各通过 6 组，涵盖离线附件、重试、字节比对、评论、收藏与定位、变更、群权限和重复同步。另在两个浏览器检查超过 200 条消息的历史与 65 条收藏和评论 |
| 边界 | 本机 10 MiB 文件往返摘要一致，多 1 字节返回 413，外人和撤回后下载返回 404。保留 7 个既有附件关系完成 000011 升级并重复执行。空库及各中断点测试使用一次性 MySQL 库 |

本次使用本机原生依赖，Docker 守护进程不可用，未运行完整 Compose 故障演练 `make e2e`，未执行远端 CI。浏览器视口未覆盖实体设备键盘与系统手势。macOS 的 Go race 链接器有 LC_DYSYMTAB 警告，最终命令成功退出。Staticcheck 的全仓扫描仍有历史提示与两处新增 goctl 可选字段兼容提示。多节点只涉及 Realtime，单实例基础设施、容量与生产安全边界见 [Limitations](LIMITATIONS.md)。

## 保留边界

红包 HTTP 路由、进程与 Compose 服务已经移除。旧消息、账本查询和历史迁移继续保留。处理旧部署须先核实历史任务和备份，本轮不做清算、退款或数据清理。后续仅处理影响使用、演示、数据正确性和安全的问题。
