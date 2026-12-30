# 验证记录（2026-12-30）

目标：CLIProxyAPI v8.1.41，Linux amd64；Go 1.26.10 编译，CGO 开启。

通过：
- go test -count=1 ./...：解析乱序窗口、未知/异常返回、两个官方域名的模拟请求、401 回退认证、错误脱敏、并发账号部分失败和旧数据标记、缓存清除、配置验证以及静态资源与管理路由隔离。
- go vet ./...
- go test -race -count=1 ./...
- make build；readelf 确认产物需要 glibc 2.34。
- 实际下载的官方 CPA v8.1.41 Linux amd64 标准二进制（发布 SHA-256 核对一致）在临时隔离配置中加载最终动态库成功。
- 真实 GET /v8/management/plugins 返回 effective_enabled=true，注册 GLM Coding Plan 菜单，supports_quota=false（不进入统一配额表）。
- 真实 v8 plugin-routes 查询返回两张模拟卡片；未认证响应 HTTP 401；匿名动态 resource 路径 404，静态页面 200，包含 CSP，未内嵌测试管理密钥。
- JavaScript 语法检查；jsdom 载入真实 CPA 返回的 HTML 并请求真实插件后端，验证手工输入测试管理密钥及官方同源已记住会话两种入口、两张模拟卡片及百分比显示。

未验证：
- 未接触、请求或保存用户真实 GLM API Key；上游数据格式和错误由模拟 HTTP transport 测试。不能保证所有套餐或未来接口变化。
- 当前环境 Chromium 二进制缺失，Playwright 下载被拒绝，未做真实 Chromium 视觉截图和点击 CPAMC 侧栏的端到端测试；已确认真实主机菜单注册和 DOM 逻辑。
- 未在用户服务器、Docker 镜像或其它架构安装或测试。没有改用户 CPA 配置或公开发布。

建议部署时先用 demo: true 验证环境，再配置两个真实的个人套餐 Key。

## v0.1.1

补充新版 CREDIT_LIMIT 解析与真实查询路径的模拟 HTTP 回归用例；旧版先重现用户报错，新版再修复。

- 新增回归测试在 v0.1.0 解析逻辑下确实失败，v0.1.1 修复后通过。
- make test race build 全部通过；新库在隔离的官方 v8.1.41 实例成功加载（effective_enabled=true，metadata.version=0.1.1）。
- 仍未使用真实账号；用户需要更新后核对实际额度。
