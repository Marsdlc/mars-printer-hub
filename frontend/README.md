# Mars Printer Hub Web

Mars Printer Hub 的 React 前端，用于管理 3D 打印机、AMS 槽位、耗材、打印记录和订单。

## 本地开发

要求 Node.js 24，并在 `http://localhost:8123` 启动后端服务。

```bash
npm ci
npm run dev
```

开发服务器默认监听 `5173` 端口，并将 `/api` 代理到 `http://localhost:8123`。

## 常用命令

```bash
npm run dev       # 启动开发服务器
npm run lint      # 运行 ESLint
npm run build     # TypeScript 检查并生成生产产物
npm run preview   # 本地预览生产产物
npm run openapi   # 从本地后端重新生成 API 客户端
```

提交前至少运行：

```bash
npm run lint
npm test
npm run build
```

## 配置

构建时 API 地址可通过 `VITE_API_BASE_URL` 配置；未设置时使用同源的 `/api`。

生产环境由后端程序提供页面和接口。新增页面路由时同步修改 `server/internal/web/web.go` 并测试直接刷新。构建和部署见[根目录说明](../README.md)。

## API 客户端

`src/api/` 由 `@umijs/openapi` 生成，不应手动修改；`src/api/objectStorage.ts` 是生成过程保留的例外。接口文档是 `server/internal/openapi/openapi.json`，后端启动后可从下面的地址读取：

```text
http://localhost:8123/api/v3/api-docs/default
```

生成后的兼容修补由 `openapi.config.js` 自动完成。

## 主要目录

```text
src/api/         OpenAPI 客户端
src/components/  业务组件与 shadcn UI
src/hooks/       共享 Hook
src/layouts/     应用布局与鉴权入口
src/router/      路由配置
src/stores/      Zustand 状态
src/views/       业务页面
```

更多界面约定见 `DESIGN.md`，协作和代码约定见 `AGENTS.md`。
