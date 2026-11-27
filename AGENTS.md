# AGENTS.md

MoeTcha，可以叫做萌茶或者萌查，一个基于个人兴趣爱好而捣鼓的简单的验证码服务，API文档是[这个](API.md)

## 项目环境

- 技术栈：后端核心为GO语言（gin + sqlite）；编辑器为Web版，基于Vue 3 + Vite + Tailwind，UI统一使用anri-ui
- 构建入口：`main.go`
- 目标平台：Windows与Linux，x86_64。Linux/Docker构建通过cgo链接libwebp；Windows开发机构建使用纯Go WebP编码，不依赖cgo
- 必需工具：Go ≥ 1.25；编辑器前端需要Node ≥ 24与pnpm
- 统一启用：后端使用`gofmt`格式化、`go vet`静态检查；前端使用`vue-tsc`类型检查与oxlint

新增依赖时：

- 优先使用标准库和现有依赖，避免为单一功能引入大型依赖
- 前端组件统一取自anri-ui，不得自行造轮子

## 目录结构

| 路径 | 职责 |
| --- | --- |
| `main.go` | 启动入口 |
| `cli/` | 子命令实现：serve、editor、config、genkey等 |
| `core/` | 业务核心：引擎、服务、配置、会话与素材存储、限流、鉴权 |
| `core/render/` | 图片渲染管线：网格图、混淆噪声、编码输出 |
| `transport/http/` | HTTP层：路由、中间件、各类handler |
| `editor/` | 素材编辑器Go后端：图片处理、校验、预览、素材包管理 |
| `editor/web/` | 编辑器Vue前端，构建产物dist在Go编译时嵌入二进制 |
| `static/` | 免构建的静态页面 |
| `data/packs/` | 运行期素材包数据 |
| `docs/` | 项目文档 |
| `bin/` | 本地构建产物，不入库 |

分层规则：

- 业务专属逻辑留在所属模块内；serve与editor共用的能力（渲染、素材读写）统一实现在core，避免两处重复维护

### editor/web 补充

- 依赖使用pnpm管理；anri-ui以GitHub依赖形式引入（`github:TangTangChu/anri-ui#main`）
- 构建产物`dist/`通过`//go:embed`在编译期嵌入，运行时不读取磁盘

## 代码规范

- 可以的话尽可能少一些向前兼容代码，但是允许因为**生产环境**所需的兼容
- 禁止废话注释，不得书写**历史变更解释**性质的代码，所有的注释只能解释当前现状

### 编辑器前端规范

- 统一使用anri-ui库，不得造轮子
- 禁止过度使用小字标注
- 禁止使用emoji，只能使用heroicon（除了背景的樱花效果）

## 构建注意

前端产物在Go编译时嵌入二进制，因此修改前端或更新anri-ui后，直接运行旧的exe不会加载新产物，需要按以下两步重新构建：

1. 在`editor/web`下执行`pnpm build`
2. 在仓库根目录执行`go build -tags webassets -o bin/moetcha.exe ./`

这两步也可以通过`go generate ./editor/web`一次完成。Windows开发机构建不需要`webp` tag，使用纯Go编码；Docker/Linux构建使用`-tags "webp webassets"`并启用CGO。

## 测试

- 测试与被测代码放在同一目录（`*_test.go`）
- 不要写重复测试、不要写仅测试第三方库行为的测试、不可达功能测试或无效测试代码。

## 验证

在仓库根目录执行：

```
gofmt -l .
go vet ./...
go build ./...
go test ./...                  # 全量测试
go test ./core/...             # 单模块测试
```

前端验证在`editor/web`下执行：

```
pnpm typecheck                 # vue-tsc类型检查
pnpm lint                      # oxlint
pnpm build                     # 类型检查与产物构建
```

## 文档与交付

- 文档包括README.md、API.md与docs/；若发生了API变更，及时更新相关文档
- git提交按照feat(module): xxxxx 规范分批提交改动
