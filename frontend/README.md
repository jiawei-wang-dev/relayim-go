# RelayIM Web

在仓库根目录运行 `node frontend/server.mjs`，打开 http://localhost:3000。使用 Node.js 22 或更新版本，无需安装依赖。首屏是独立登录页，不展示会话。点击「免登录体验演示」才会加载示例数据，可搜索、切换会话并发送演示消息。刷新会回到登录页，并清空本次演示中的修改。

本地后端启动后，可以直接在首屏使用已有 RelayIM 账号登录。界面从网关加载好友、群聊及离线摘要，经 WebSocket 收发文本和回执。历史消息通过复合游标分页。消息及本地同步位置先提交 IndexedDB 事务，再发送 Offline ACK。刷新后重新登录同一账号，打开会话会先恢复本地消息。浏览器清除站点数据会清除本地记录，可以通过 History 重新获取。

| 环境变量 | 默认值 |
| --- | --- |
| `RELAYIM_FRONTEND_PORT` | `3000` |
| `RELAYIM_FRONTEND_GATEWAY` | `http://127.0.0.1:8080` |
| `RELAYIM_FRONTEND_REALTIME` | `ws://127.0.0.1:8083/ws/chat` |
| `RELAYIM_FRONTEND_WS_ORIGIN` | `http://localhost:<前端端口>` |
| `RELAYIM_FRONTEND_AVATAR_ENDPOINT` | `http://minio:9000`，必须与签名 URL 的源完全一致 |
| `RELAYIM_FRONTEND_AVATAR_CONNECT` | 默认同上一项；宿主机开发通常设为 `http://127.0.0.1:19000`，按实际映射端口调整 |
| `RELAYIM_FRONTEND_AVATAR_BUCKET` | `relayim` |

开发代理只监听本机。WebSocket 上游固定由环境变量指定，浏览器的握手凭据会转成上游的 Authorization Bearer 请求头。Realtime 的 Origin 白名单需要包含上表中的 Origin。登录态保存在页面内存中，刷新后需要重新登录。

演示消息流程：进入任意会话，展开「消息流程演示」。先发一条文字或表情，消息显示「已送达」，再点「模拟对方已读」触发阅读回执。要演示离线拉补，请留在产品协作组，依次点「模拟离线」「模拟对方发消息」「恢复连接并拉补」，然后打开陈知夏的会话。未读数会在打开时清零，补回的消息带有「离线补回」标记。

真实接口中，离线拉补确认推进同步游标。页面有焦点时，根据可见消息提交阅读位置，对端 ReadAck 累计更新该位置之前自己发送的消息。群聊维护本人的阅读位置。演示使用页面内数据。表情包使用 Unicode 表情作为文本发送，由前端渲染成大图标。

在仓库根目录运行 `node --test frontend/*.test.js`，验证复合排序、累计已读、可见消息选择、持久化失败以及 ACK 响应丢失后的幂等恢复。

## 使用闭环

### 账号、通知、会话与关系管理

「连接账号」支持密码登录、验证码登录、验证码注册。验证码由后端配置的邮件/短信发送渠道投递，开发 FileSender 只供专用测试；网页不显示测试后门验证码。登录后「账号中心」展示服务端脱敏资料，支持上传 5 MiB 以内的 PNG/JPEG/WebP 头像、修改密码和退出。修改密码后原会话被服务端撤销，必须重新登录；不保存登录令牌。当前无昵称编辑 API，因此不提供假保存按钮。

私有头像通过授权资料接口新增的可选 `avatarPreviewUrl` 短时签名预览。开发服务器 `/avatar-object` 只中继配置端点下的头像命名空间和 GET/PUT，不转发应用 Bearer、不跟随重定向、限制体积。`AVATAR_CONNECT` 只改变连接地址，保留签名 Host；无需公开桶或让宿主浏览器解析 Compose 内部 DNS。签名 URL 是临时能力，不应写日志或持久保存。历史外部头像不能生成自有对象预览，但不会阻断账号资料查询。

「通知中心」展示未读系统通知，支持刷新、分页、跳转相关会话、单条/所选/全部标记已读；好友申请入口及徽标复用申请计数。系统通知已读调用独立 HTTP 接口，不提交聊天 ReadAck 或 Offline ACK，也不自动同意好友申请。计数在登录/重连/页面回到前台及前台每 30 秒刷新；当前不是通知实时 Push，也没有已读通知历史接口。偏移分页期间有外部修改时，刷新可重新对账，不承诺快照分页。

「会话管理」提供置顶、免打扰、隐藏/恢复及手动未读。IndexedDB v5 新增账号/会话隔离的 preferences store，旧消息、草稿、outbox、receipt、sync 不变；「已隐藏」页可恢复会话。免打扰只隐藏本地数字徽标，消息接收、同步和回执照常；手动未读是本地书签，在再次选择会话时清除，永不回退服务端 Read Cursor；隐藏不删除消息或待发工作。这些偏好不跨浏览器同步。

通讯录增加好友资料卡、拉黑/解除拉黑。成员列表仅给群主/管理员展示其权限范围内的移出操作，普通成员无入口；同级/更高角色不可移出，邀请也按角色展示。最终权限仍由服务端验证，不信任前端角色；所有破坏性操作需要确认。

`node scripts/browser-management.mjs` 使用真实 Chromium/IndexedDB 和固定 API 响应补充细粒度回归。`make e2e` 中的真实后端浏览器测试另行覆盖真实验证码注册/登录、私有 MinIO 上传/预览、改密重登录、通知导航/已读、偏好刷新恢复、拉黑/解封与群主移出成员。两类证据分开记录。红包继续冻结。

登录后点击左栏「通讯录」：用邮箱/手机号搜索并发送好友申请，在「好友申请」同意或拒绝；好友可直接发消息或删除。在「创建群聊」选择好友；聊天顶部的「群成员」可查看昵称与角色、邀请好友、退出群聊（群主受原有后端退出规则限制）。这些功能复用原有社交 API，不包含红包。

未读会话首次打开会从服务端本人的阅读位置加载首条入站未读上下文。阅读历史时新消息不抢滚动位置，点击「有新消息」或「返回最新消息」才跳转；页面无焦点或有弹窗时不提交阅读确认。Offline 拉补仍先持久保存，再确认同步位置，与阅读确认分开。

当前可见且已连接的会话每 5 秒再检查一次 Offline Pull，补偿重连时消息尚未落库、首次 Pull 提前返回空页的窗口。只同步当前会话，不是所有会话的后台 Inbox；同步检查本身不推进已读，也不把历史阅读者拉回底部。

未发送草稿按账号/会话持久化，刷新后重新登录同一账号可恢复。IndexedDB v4 保留旧消息、outbox、receipt 和同步位置，仅增加 drafts store。写入发送意图失败不会清空草稿，旧发送完成也不能覆盖新输入。退出不自动删除本地历史/待发工作；清除站点数据才会删除这些数据，令牌始终不落盘。

左栏「待发送消息」集中管理未知结果、暂态失败与明确拒绝。明确拒绝不会随重连/刷新自动重发，用户可手动重试或取消重试。取消只删除本地待发项，不撤回服务端可能已经接受的消息。

前端通过 `/api/offline/sessions` 逐页恢复全部会话阅读摘要；旧 `/api/offline/data` 仍为兼容客户端保留。`/api/offline/read-window` 只读取阅读上下文，不写 Read Cursor 或 Offline ACK。

## 真实后端联合浏览器测试

`make e2e` 除协议与故障回归外，还执行 `scripts/browser-backend-e2e.mjs`。先按下方方式准备 Playwright，设置 `RELAYIM_PLAYWRIGHT_MODULE` 后运行；macOS 可另外设置 `RELAYIM_CHROME_PATH` 指向已有 Chrome。已有开发栈占用默认端口时，设置 `RELAYIM_E2E_PORT_OFFSET=10000`，测试不会关停已有项目。

该测试使用三个独立临时账号、真实 Gateway/User RPC/Kafka/MySQL/Redis 和两个 Realtime 节点，不使用固定业务响应。覆盖好友申请/同意、跨节点 DeliverAck/ReadAck、滚动锚点、延迟 SendAck 本地保存、草稿刷新恢复、离线恢复、群创建/邀请/退出、永久拒绝不重放与取消。固定响应的 `browser-smoke.mjs` 继续承担细粒度浏览器回归，两者不能混为同一种证据。

浏览器检查使用 Playwright 1.56.1。安装到临时目录后运行

```sh
npm install --prefix /tmp/relayim-browser playwright@1.56.1 --no-audit --no-fund
/tmp/relayim-browser/node_modules/.bin/playwright install chromium
RELAYIM_PLAYWRIGHT_MODULE=/tmp/relayim-browser/node_modules/playwright/index.mjs node scripts/browser-smoke.mjs
```

该检查使用实际 Chromium 和 IndexedDB，覆盖刷新恢复、账号隔离及事务失败。页面交互使用固定 API 与 WebSocket 帧，真实后端链路由 Compose E2E 验证。

## 待发送消息、回执与长会话

真实发送先在 IndexedDB 保存消息意图与原 `clientMessageId`，事务完成后才发 WebSocket。SendAck 到达后，在同一事务内保存正式消息并删除待发送项。刷新后重新登录原账号，只有结果未知/暂态失败项按原身份逐条重发，明确拒绝项等待用户处理；每个账号最多保留 500 个待发送项，存储失败时不发送。登录令牌不写入 IndexedDB。

DeliverAck 与 ReadAck 使用独立持久化队列，不能与 Offline ACK 混用。`*_ack` 只确认回执已 Publish，`*_result` 才确认业务处理完成。队列处理发布失败、限流及确认超时，以 2～30 秒退避重试；ReadAck 按会话合并到最大合法阅读位置，永久业务拒绝终止重试。刷新后同账号恢复待确认回执。结果通知丢失时允许重复请求，依靠服务端幂等收敛。

IndexedDB 升级到 v3 时保留旧消息，并补建 `(账号, 会话, 毫秒时间, 精确 ID)` 排序索引。每次本地读取最多 200 条，页面最多渲染 200 条消息；「加载更早消息」依次浏览已加载窗口、本地旧页和服务端 History，「返回最新消息」回到当前最新窗口。该方案不是无限列表虚拟化，也不自动删除本地历史。清除浏览器站点数据会丢失尚未发送到服务端的本地工作。
