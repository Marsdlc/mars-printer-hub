# 从 1.x 升级到 2.0

2.0 把后端从 Java 换成了 Go：内存占用从几百 MB 降到几十 MB，不再需要 Redis，启动只要一两秒。页面、接口和数据都不变。

## 暂时留在 1.x

`latest` 从 2.0.0 起是 Go 版。暂时不想升级时，把 Compose 文件中的 `image` 固定为 `1.0.7`，否则下次执行 `docker compose pull` 就会升级：

```yaml
image: marsss816/mars-printer-hub:1.0.7
```

- 使用 Watchtower 等自动更新工具时尤其要固定，否则会在没有备份的情况下自动升级。
- `v1.0.7` 标签中的 Compose 文件写的也是 `latest`，下载后同样要改。
- 1.x 不再增加功能，只修复严重问题。

## 升级前

- **等打印任务结束再升级。** 正在打印的任务，升级前的封面、截图和用过的槽位保存在 Redis 中，不会带过来，可能扣错耗材。
- **先升级到 1.0.7。** v4.0.x 的旧数据库不能直接升级，要先用 1.0.7 启动一次。更早的 1.0.x 可以直接升级，但退回时请用 1.0.7。
- **备份。** 按[备份与恢复](../README.md#备份与恢复)备份数据库和 `./data/hub-config.key`。使用 SQLite 时，升级前还会自动在 `./data` 中保存一份 `mars-printer-hub.db.v1.bak`。

## 升级

原来的 Compose 文件不用改，只把 `image` 的标签换成新版本，然后执行：

```sh
docker compose pull && docker compose up -d
docker compose logs app
```

- **使用阿里云镜像的用户**：阿里云镜像不再更新，也没有 2.0。请把 `image` 改为 `marsss816/mars-printer-hub:latest`。
- 用 `latest` 时不用改标签。使用其他 Compose 文件时加上 `-f <文件名>`。
- 日志中出现“服务已启动”就是升级完成。以“以下环境变量已不再使用”开头的提示可以忽略，也可以删掉那些变量。
- 升级后需要**重新登录**，未保存的订单草稿会丢失。

**不要改时区。** 时间按 `TZ` 对应的时区存入数据库。原来的 Compose 中没有 `TZ` 就不要加，有就保持不变，否则以前的记录会差几个小时。

### 去掉 Redis

确认新版本正常、不打算退回之后，从 Compose 文件中删除：

- `redis` 服务，以及 `volumes` 中的 `redis-data`；
- `app` 中的 `SPRING_DATA_REDIS_*`，和 `depends_on` 中的 `redis`。

再执行 `docker compose up -d --remove-orphans`。Redis 的数据卷不会自动删除，用 `docker volume ls` 找到名称后手动删除。

## 退回 1.x

同样等打印任务结束，把 `image` 的标签改成 `1.0.7`，再执行 `docker compose up -d`。

- 2.0 只新增了几张表，没有改动原来的表，1.0.7 可以直接打开。2.0 期间新增的记录都会保留。
- 1.x 需要 Redis。已经删除的话，先把 `redis` 服务和 `SPRING_DATA_REDIS_HOST` 加回来。
- 刚退回时，首页的统计可能是旧的，一分钟后更新。

## 不同的地方

- **扣耗材**更准确：断线或重启期间结束的打印不会漏扣，多色取消和自动续料的记录与实际扣减一致。全部差异见[与 Java 版不同的地方](plans/go-rewrite.md#与-java-版不同的地方)。
- **直播**默认不转码，几乎不占 CPU。浏览器不支持打印机的视频格式时才自动转码，`BAMBU_VIDEO_*` 不再使用。
- **接口文档网页**（Swagger UI、Knife4j）不再提供，接口文档的原始内容仍在 `/api/v3/api-docs/default`。
- 部分环境变量不再使用，见[环境变量](backend-environment.md#不再使用的变量)。
