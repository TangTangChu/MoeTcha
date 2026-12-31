# 萌茶

MoeTcha，可以叫做萌茶或者萌查，一个基于个人兴趣爱好而捣鼓的简单的验证码服务

[API 文档](API.md)列出了验证码服务和素材编辑器的所有接口。需要在调试工具中调用时，可导入 [OpenAPI 3.0 文件](docs/openapi.json)。

普通验证码接口的图片编码仍遵循当前构建配置；`POST /grid/generate` 使用纯 Go WebP 编码路径，Windows 下也会返回真正的 WebP 图片。

不过也可以使用Docker compose

## 命令行

```
moetcha [serve] [选项]        启动服务（默认命令，裸跑等价于 serve）
moetcha editor [选项]         启动本地素材编辑器（独立进程，默认 127.0.0.1:8081）
moetcha config init           生成 .env（交互向导，或 --preset dev|prod 非交互）
moetcha config show           查看生效配置及其来源
moetcha config get <KEY>      查看单个配置项（密钥默认脱敏，加 --show-secrets）
moetcha config set <KEY=V>    写入单个配置项到 .env
moetcha config validate       校验配置，有错以非零码退出
moetcha config template       输出完整 .env 模板
moetcha gen-key               生成随机密钥（--format env --name KEY 直接出环境变量行）
moetcha version               显示版本与构建信息
```

素材编辑器说明见 [docs/editor.md](docs/editor.md)。

## 生成 API 文档

在仓库根目录执行以下命令。只需安装 Go，无须启动服务。生成器不会读取本地配置或素材包。

```bash
go generate ./transport/http    # 更新 API.md 和 docs/openapi.json
go test ./transport/http        # 校验接口覆盖、OpenAPI 格式和文档是否最新
```

Gin 提供 `serve` 和 `editor` 注册的 HTTP 方法与路径。`kin-openapi` 根据 Go 类型生成数据模型，字段名取自 `json` 或 `form` 标签。

新增接口时，在 [api_catalog_test.go](transport/http/api_catalog_test.go) 中指定处理函数、请求和响应类型，写明用途、鉴权方式、错误码及示例。结构体标签 `doc`、`enum` 和 `required` 分别注明参数含义、可选值和必填要求。

修改后重新生成 `API.md` 和 `docs/openapi.json`，随代码一并提交。若有路由缺少说明、条目已失效，或这两个文件与当前代码不一致，`go test ./...` 会报错。

## 上手

```bash
moetcha config init        # 生成 .env，密钥随机生成
moetcha config validate    # 校验配置
moetcha                    # 启动
```

## 配置

配置优先级：命令行 > 环境变量 > `.env` > 默认值；容器通过 `-e` 传入的密钥优先于镜像内的 `.env`。`serve` 只读取当前目录的 `.env`，用 `--env-file` 指定时文件必须存在。

`config show` 列出每项的生效值与来源，密钥默认脱敏；`config validate` 一次性列出全部配置错误，并以非零码退出。

临时覆盖：`moetcha serve --port 9000`、`moetcha serve --set CAPTCHA_TTL=30s`。`--set` 的键名会对照配置表校验，拼错直接报错。

`.env.example` 由 `moetcha config template` 生成，不要手工编辑；新增配置项时修改 `core/config_spec.go`，然后重新生成：

```bash
moetcha config template --output .env.example
```

## 运行

`serve` 的交互控制台用 `--console on|off` 控制；`reload` 重新加载素材包，不重新读取 `.env`。终端字形由 `MOETCHA_GLYPHS` 指定。

## 构建

```bash
go build -tags=webp -o bin/moetcha ./
```

版本号、提交与构建时间通过 `-ldflags -X moetcha/cli.Version`、`GitCommit`、`BuildDate` 注入，未注入时显示 `dev` / `none` / `unknown`；Docker 构建可用 `--build-arg VERSION=... --build-arg GIT_COMMIT=...` 覆盖。

构建包含素材编辑器的二进制需要 Node：先执行 `go generate ./editor/web`，再给 `go build` 加 `-tags webassets`。
