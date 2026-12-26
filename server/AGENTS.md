# server

后端程序。2.0 起替换了 1.x 的 Java 版，与它不同的地方见 `docs/plans/go-rewrite.md`。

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
- `internal/mqtt` 只收发消息。`internal/bambu` 解析消息、合并状态、判断发生了什么，不访问数据库和网络。`internal/device` 把两者连起来：保存状态、重连、通知页面、提供设备接口。
- `internal/task` 处理打印开始、结束等事件：扣耗材、封面、截图、自动开关灯和通知。事件先存入 `printer_event` 表，每台打印机按顺序处理，失败后重试。同一事件可能处理多次，写入数据前要先判断是否已经处理过。处理时可能已过去很久，需要的状态和槽位绑定应在 `Record` 中随事件保存，不要读取当前值。找对应的拓竹云任务见 `match.go`，自动结算和手动记录使用同样的判断。
- 打印的开始、结束和更换任务由 `bambu.Print` 判断，它与页面显示的状态分开保存在 `printer_status.print`，刷新连接时不清除。修改时在 `print_test.go` 中加一行消息序列。
- `internal/cloud` 访问拓竹云，`internal/camera` 直播和截图，`internal/storage` 对象存储，`internal/notify` 通知。
- `internal/printer`、`internal/spool` 是数据表的读写，可以被其他业务模块导入。
- `internal/fakeprinter` 模拟打印机，`internal/fakecloud` 模拟拓竹云，只供测试使用。不要用真实打印机或拓竹云跑测试。

## 与 Java 版保持一致

- 接口文档是 `internal/openapi/openapi.json`，最初由 Java 版 v1.0.7 导出。修改接口时手动更新它，再到 `frontend/` 执行 `npm run openapi`。
- 1.x 已有的接口都有对照用例：在 `testdata/contract/cases/` 写请求，用空库启动 Java 版（镜像 `marsss816/mars-printer-hub:1.0.7`，需要 Redis）后执行 `go run ./cmd/contract -suite 名称 -record` 录制，再由 `go test ./internal/app` 比较。录制结果不能手改。新接口写普通测试即可。
- 需要造数据或模拟打印机的用例使用 `sql`、`publish`、`reply`、`cloud`、`commands`、`query` 步骤，录制方法见 `cmd/contract` 的说明。
- 打印机消息的处理另有 3969 条录制数据，见 `testdata/bambu/README.md`。修改 `internal/bambu` 后必须通过 `TestSameAsJava`。
- 确需不同时，在用例中写明 `deviation` 和 `expect`。
- 没有值的字段输出 `null`，不能省略，所以不要用 `omitempty`。

## 约定

- 可以为空的数据库列和请求字段用指针。打印机消息里“没有这个字段”和“值是 0”含义不同，不能混用。
- 时间用 `types.Time`，ID 用 `types.ID`。不要直接用 `time.Time` 读写数据库。
- 金额和重量的计算不能用浮点数格式化来舍入，要与 Java 的 `BigDecimal` + `HALF_UP` 一致。
- 需要顺序的数据用切片，不要依赖 `map` 的遍历顺序。
- 查询业务表时自行加上 `is_delete = 0`。
- SQL 要同时支持 SQLite 和 MySQL，确有差异时按 `db.Type` 分支。
- 新迁移在 `internal/database/migrations/sqlite` 和 `mysql` 各写一份，版本号相同。已发布的迁移不能修改。2.x 只新增表，不改 1.x 的表，保证能换回 1.0.7。
- `bambu.Status` 不可修改，更新时生成新的值，所以可以不加锁读取。
- 状态变化的回调在消息处理过程中执行，不能等待网络，否则后面的消息会积压。
- H3C、P3C 等料架机型的控制指令没有在真机上验证，不能发送。`MPH_OBSERVE_ONLY` 打开时任何机型都不能发送。
- 事务内不访问网络。MySQL 死锁时 `InTx` 会重新执行，回调不能累加外部变量。先锁订单，再锁使用记录，最后锁耗材。
- 日志和错误信息不能包含密码、令牌、访问码、完整地址。`api.Fail` 的内容会显示给用户，其他错误只写日志。
