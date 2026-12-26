# 打印机消息对照数据

`recorded.json.gz` 是 Java 版 v1.0.7 处理 174 组、3969 条打印机消息的结果，`internal/bambu` 的 `TestSameAsJava` 用它检查 Go 版的状态合并、事件和槽位判断是否一致。消息全部是合成的，不含真实打印机数据。

- `samples/` 是两份来自 ha-bambulab 的匿名设备数据。
- `generate.py` 生成消息序列。随机种子固定，每次生成的内容相同。
- `Recorder.java` 把消息交给 Java 版处理，记录每条消息之后的状态、事件和槽位。

录制结果不能手改。增加消息后需要重新录制，Java 代码在 `v1.0.7` 标签中：

1. 用 `git worktree add ../mph-java v1.0.7` 检出 Java 版，在其中的 `backend/` 执行 `mvn -Pweb package`，解压生成的 jar。
2. `python3 generate.py cases.json`
3. 用解压出的 `BOOT-INF/classes` 和 `BOOT-INF/lib/*` 作为 classpath，编译 `Recorder.java`，运行 `java Recorder cases.json recorded.json`。
4. 用 gzip 压缩结果，替换 `recorded.json.gz`。
