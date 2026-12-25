# server

Go 版后端，正在替换 `backend/` 的 Java 版。计划和进度见 `docs/plans/go-rewrite.md`。切换完成前，发布的镜像仍由 `backend/` 构建。

## 命令

```sh
go run ./cmd/server          # 开发时设置 MPH_SQLITE_PATH=./data/dev.db
go vet ./... && go test ./...
MPH_TEST_MYSQL=root:test@127.0.0.1:13306 MPH_REQUIRE_MYSQL=true go test ./...   # 同样的用例加测 MySQL
```

提交前两种数据库都要测试，`gofmt -l .` 应无输出。

## 结构

- `internal/app` 组装模块。每个业务模块一个包，提供 `NewXxx(...)` 和 `Register(router *api.Router)`。模块之间通过小接口或回调协作，不要互相导入。
- `internal/api` 路由、参数校验和响应格式。`Handle` 要求登录，`Public` 不要求。
- `internal/database` 连接、事务和迁移。`internal/types` 数据库与 JSON 共用的类型。
- `internal/contract` 与 Java 版的接口对照。

## 与 Java 版保持一致

- 接口文档是 `testdata/contract/openapi.json`（Java 版 v1.0.7 导出，不要手改）。
- 每个接口都要有对照用例：在 `testdata/contract/cases/` 写请求，用空库启动 Java 版后执行 `go run ./cmd/contract -suite 名称 -record` 录制，再由 `go test ./internal/app` 比较。录制结果不能手改。
- 确需不同时，在用例中写明 `deviation` 和 `expect`。
- 没有值的字段输出 `null`，不能省略，所以不要用 `omitempty`。

## 约定

- 可以为空的数据库列和请求字段用指针。打印机消息里“没有这个字段”和“值是 0”含义不同，不能混用。
- 时间用 `types.Time`，ID 用 `types.ID`。不要直接用 `time.Time` 读写数据库。
- 金额和重量的计算不能用浮点数格式化来舍入，要与 Java 的 `BigDecimal` + `HALF_UP` 一致。
- 需要顺序的数据用切片，不要依赖 `map` 的遍历顺序。
- 查询业务表时自行加上 `is_delete = 0`。
- SQL 要同时支持 SQLite 和 MySQL，确有差异时按 `db.Type` 分支。
- 新迁移在 `internal/database/migrations/sqlite` 和 `mysql` 各写一份，版本号相同。已发布的迁移不能修改。只新增表，不改旧表，保证能换回 Java 版。
- 事务内不访问网络。
- 日志和错误信息不能包含密码、令牌、访问码、完整地址。`api.Fail` 的内容会显示给用户，其他错误只写日志。
