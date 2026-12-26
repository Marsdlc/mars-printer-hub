# Go 版试运行

在自己的服务器上与 Java 版同时运行 2～3 天，确认内存和连接稳定性。试运行版使用数据库副本，不控制打印机，也不发送通知，不影响正在使用的 Java 版。

只有一处会写到外部：启用了对象存储时，封面和截图会另存一份到同一个存储桶，不会覆盖原有文件。不希望保存时不要复制下面的密钥文件。

## 准备

1. 导入镜像：`docker load -i mars-printer-hub-go-trial.tar.gz`
2. 复制数据库（MySQL）。替换其中的容器名、数据库名和用户名：

   ```sh
   docker exec MySQL容器名 sh -c '
     export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"
     mysql -uroot -e "CREATE DATABASE mars_printer_hub_trial CHARACTER SET utf8mb4; GRANT ALL ON mars_printer_hub_trial.* TO \"printer_hub\"@\"%\"" &&
     mysqldump -uroot --single-transaction --no-tablespaces mars_printer_hub | mysql -uroot mars_printer_hub_trial'
   ```

   使用 SQLite 时，先停止 Java 版，把 `data` 目录整个复制到新目录，再启动 Java 版；然后删除 Compose 中的三行 `SPRING_DATASOURCE_*`。
3. 新建一个空目录，放入 [docker-compose.trial.yml](docker-compose.trial.yml)，改好数据库连接。`TZ` 要与 Java 版相同：Java 版没有设置就删除这一行，否则页面上以前的时间会差 8 小时。
4. 把 Java 版数据目录中的 `hub-config.key` 复制到新目录的 `data` 中（替换已有的文件），并让程序能读取：`chown --reference=data data/hub-config.key`。Java 版设置过 `HUB_CONFIG_KEY` 时，改为在 Compose 中填写相同的值。没有密钥时，对象存储和 Home Assistant 无法使用，设备页面不显示任务图片。
5. 执行 `docker compose -f docker-compose.trial.yml up -d`。

第一次启动避开重要的打印任务：两个版本会同时连接打印机，个别机型对同时连接的数量有限制。

## 使用

打开 `http://服务器地址:5174/device/manage`，用原来的账号登录。请用无痕窗口或另一个浏览器：同一地址的不同端口共用登录 Cookie，在同一个浏览器里登录会让 Java 版退出登录。

所有页面都可以使用。开关灯、写入耗材和切换摄像头会提示“只读模式不控制打印机”，自动开关灯和通知不会执行。

耗材会按打印任务自动扣减，只写入数据库副本。不要在试运行版里修改需要保留的数据。

## 更新

重新导入镜像，再执行 `docker compose -f docker-compose.trial.yml up -d`。要对比耗材扣减时，先停止试运行版，删除并重新复制数据库，这样两边的起点相同：

```sh
docker stop printer-hub-go-trial
docker exec MySQL容器名 sh -c '
  export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"
  mysql -uroot -e "DROP DATABASE mars_printer_hub_trial; CREATE DATABASE mars_printer_hub_trial CHARACTER SET utf8mb4" &&
  mysqldump -uroot --single-transaction --no-tablespaces mars_printer_hub | mysql -uroot mars_printer_hub_trial'
```

执行前确认 `DROP DATABASE` 后面是副本的名字。

## 检查

- 内存：`docker stats --no-stream printer-hub-go-trial`，打印时应低于 80 MB。
- 设备页面与 Java 版对比：进度、层数、温度、槽位、当前使用的料盘是否一致。
- 耗材：打印结束或取消后，两个版本的使用记录、扣减重量和耗材剩余重量是否一致。
  多色取消和续料的记录会与 Java 版不同，见 [go-rewrite.md](go-rewrite.md) 的“与 Java 版不同的地方”。
- 任务识别：开始打印后，日志中应有“已找到正在打印的任务”。`byPrinterJobId=true` 表示是按打印机上报的编号找到的，最可靠；没有这行日志，或值为 `false` 时请反馈。
- 稳定性：关闭打印机再打开，或重启路由器，状态应在一两分钟内恢复。
- 日志：`docker logs printer-hub-go-trial`，不包含访问码、令牌和打印机地址。

## 结束

`docker compose -f docker-compose.trial.yml down`，然后删除 `mars_printer_hub_trial` 数据库和试运行目录。
