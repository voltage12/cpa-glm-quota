# GLM Coding Plan for CLIProxyAPI (0.1.1)

面向 CLIProxyAPI v8 的独立 **管理页面插件**，不是新的模型 Provider，也不改 Quota Management。使用 Go + 原生 HTML/CSS/JS，单个动态库，无需再启动一个 Web 服务。

- 多账号（最多 20 个），国内/国际分开，独立查询官方 monitor 接口。
- 5 小时 / 本周已用与剩余百分比、重置时间、上次成功更新时间。
- 页面打开时查询，默认 60 秒缓存及自动检查；隐藏页面暂停自动查询。刷新按钮读取当前缓存，缓存过期才请求上游。
- 单账号失败不影响其它账号；保留上一份成功数据并标记为旧数据。未知窗口不显示为 0%。
- 配置 demo: true 即显示两张**明确标记的模拟卡片**，不调用智谱。
- 不发送模型推理请求，不干预 CPA 路由/冷却/账号启停，不需要数据库。

## 从 GitHub 插件源安装

在 CPA 现有配置文件中合并以下内容，保留已有的插件源：

~~~yaml
plugins:
  enabled: true
  store-sources:
    - "https://raw.githubusercontent.com/voltage12/cpa-glm-quota/main/registry.json"
  configs:
    glm-quota:
      enabled: true
      demo: true
~~~

重启或重新加载 CPA，进入插件商店刷新，选择 GLM Coding Plan 安装。当前 v0.1.1 Release 仅提供 Linux amd64 glibc 2.34+；先以演示模式验证，再按后文配置真实 Key。

## 安装（官方 CPA v8.1.41 / Linux amd64）

先确认运行 CPA 的是 **服务端** 系统/CPU 架构，不是浏览器所在机器。官方 Linux 标准构建支持动态库插件，no-plugin 构建不支持。当前预编译 glm-quota.so 为 **Linux x86_64 + glibc >= 2.34**，不是 ARM64 或 Alpine/musl 版本。其他 Linux 平台可在对应 glibc 环境用源码重新编译。

1. 备份现有 CPA 配置。将 dist/glm-quota.so 放入 CPA 实际使用的插件目录下的 linux/amd64/（通常是 plugins/linux/amd64/glm-quota.so，路径以 plugins.dir 为准）。
2. 在现有 YAML 的 plugins 节点**合并**以下字段，勿覆盖其它插件和 API 配置。先使用 demo：

~~~yaml
plugins:
  enabled: true
  configs:
    glm-quota:
      enabled: true
      demo: true
~~~

3. 重启 CPA 服务（Docker 部署请将库文件挂载/复制到容器内的实际插件目录）；在官方 CPA 管理中心重新登录/刷新。插件列表中应显示 GLM Coding Plan，侧栏/插件菜单会有同名独立页面。打开应看到演示模式提示和两张卡片。
4. 修改插件配置为 demo: false 并填写账号（见 config.example.yaml）。推荐给 **CPA 服务进程** 配置环境变量，然后使用 api-key-env 字段。也支持在该账号的 api-key 字段填字面量，或写 ${GLM_PRO_KEY}（插件只展开完整的单一变量引用）。
   - region: cn 查询 open.bigmodel.cn。
   - region: global 查询 api.z.ai。
   - 账号名字需要唯一；两个 Key 同属一个套餐可能共享额度。
   - CPA 通用插件配置可在管理中心编辑；对于不支持嵌套数组编辑的版本，直接改 config.yaml。配置修改后通常会热加载；若没有生效，重启并验证插件列表。

示例（环境变量不可在浏览器里填写，需要由启动 CPA 的 shell/systemd/Docker 提供）：

~~~yaml
plugins:
  enabled: true
  configs:
    glm-quota:
      enabled: true
      demo: false
      refresh-seconds: 60
      accounts:
        - name: 国区 Pro
          region: cn
          api-key-env: GLM_PRO_KEY
        - name: 国际 Max
          region: global
          api-key-env: GLM_MAX_KEY
~~~

如果不想设置环境变量，使用 api-key: "YOUR_REAL_KEY" 替换 api-key-env 字段。**不要将真实 Key 放到 Git、聊天、日志或公开配置。** CPA 目前的通用 ConfigFields 不支持保证加密的密码型字段，直接保存的 Key 会存在配置文件里，管理员可从通用配置接口读取。建议环境变量/权限受限的 secret 文件。

## 页面认证

官方 CPAMC 同源管理页面使用其文档允许的已记住管理会话（仅查官方已登录且记住密码的 cli-proxy-auth v2 存储值，且确认 API origin 一致，不持久化其它凭据）。若没有该会话，插件页面会提示输入 **CPA 管理密钥**，只在当前 iframe 内存中保留；这不是 GLM Key。不会读取浏览器其它凭据或将管理密钥发送至上游。

静态 HTML 可由 CPA 的插件 resource 路由匿名访问，但仅包含 UI 代码，不包含额度数据、账号配置或密钥。实际额度 API 由 CPA 管理鉴权及 v8 插件所有权/运行世代校验保护。页面使用 CSP 禁止第三方网络请求、外部静态资源和跨域嵌入，建议从与 CPA 同源的官方管理页面打开。CPAMP 等第三方面板和异源管理页面未验证；如需可先在官方同源管理中心使用。

## 构建、测试

需要 Go 1.24+（实际用 Go 1.26.10 验证）及 C 编译器；Linux 上 CGO_ENABLED=1。

~~~bash
make test
make race
make build
~~~

产物 dist/glm-quota.so。将其按上文放到 CPA 插件目录。插件 ABI 使用 C ABI 1 / JSON schema 6（原始 JSON 管理响应），只注册 management API 和独立资源路由。针对 CPA v8.1.41 实测，不承诺所有其它 v8 小版本和新版 ABI 的兼容性。本仓库提供自己的插件源，不代表已经加入 CPA 的官方插件商店。

## 数据和风险

- API：GET /api/monitor/usage/quota/limit（参考智谱官方插件与 glm-quota 页面）。优先裸 Authorization，确切认证失败才试 Bearer。请求带 8 秒超时、禁止重定向和限制响应大小。仅限官方固定 HTTPS 域名。
- 按明确的 TOKENS_LIMIT（旧套餐）或 CREDIT_LIMIT（新版积分套餐）+ unit=3, number=5 或 unit=6, number=1 区分窗口，不根据数组顺序猜测；接口改变时显示未知/错误。未调用真实账号，个人/团队套餐的具体返回包括组织/项目维度可能不同；初版仅支持个人套餐 API Key。
- 使用自己的账号进行查询。Monitor 接口虽然有官方查询插件使用，但不是稳定公开 API，可能调整。不要把 5h/周百分比相加，也不要当成绝对 Token 数。
- 插件在 CPA 进程内运行，是可信原生代码而非沙箱。建议先在临时 CPA 实例测试；移除前关闭插件或停止服务，不直接覆盖运行中的动态库。不需要把管理 API 暴露给公网。
- 卸载时，停用插件并重启 CPA，移除对应库和自己的 plugins.configs.glm-quota 配置；保留其它配置。

参考：
- [CLIProxyAPI v8.1.41 official plugin reference](https://github.com/router-for-me/CLIProxyAPI/blob/v8.1.41/examples/plugin/simple/README.md)
- [v8 management API](https://github.com/router-for-me/CLIProxyAPI/blob/v8.1.41/docs/management-api-v8.md)
- [Official management Web UI documentation](https://github.com/router-for-me/CLIProxyAPIDocs/blob/main/docs/en/management/webui.md)
- [Z.ai official quota querying plugin](https://github.com/zai-org/zai-coding-plugins/tree/main/plugins/glm-plan-usage)
- [glm-quota](https://github.com/vhxubo/glm-quota)（功能参考，页面和查询实现重新编写）
