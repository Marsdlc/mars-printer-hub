# Go 版试运行

在自己的服务器上与 Java 版同时运行 2～3 天，确认内存和连接稳定性。试运行版使用数据库副本，不控制打印机，也不发送通知，不影响正在使用的 Java 版。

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
3. 新建一个空目录，放入 `server/docker-compose.trial.yml`，改好数据库连接，执行 `docker compose -f docker-compose.trial.yml up -d`。

第一次启动避开重要的打印任务：两个版本会同时连接打印机，个别机型对同时连接的数量有限制。

## 使用

打开 `http://服务器地址:5174/device/manage`，用原来的账号登录。请用无痕窗口或另一个浏览器：同一地址的不同端口共用登录 Cookie，在同一个浏览器里登录会让 Java 版退出登录。

可以使用的页面：登录、用户管理、设备页面（状态、温度、进度、AMS 和已绑定的耗材）。

还不能使用、会报错或没有数据的功能：首页、耗材、订单、使用记录、自动扣耗材、通知、Home Assistant、直播和截图、从拓竹云同步打印机、封面图、备份。开关灯和写入耗材会提示“只读模式不控制打印机”。

## 检查

- 内存：`docker stats --no-stream printer-hub-go-trial`，打印时应低于 80 MB。
- 设备页面与 Java 版对比：进度、层数、温度、槽位、当前使用的料盘是否一致。
- 稳定性：关闭打印机再打开，或重启路由器，状态应在一两分钟内恢复。
- 日志：`docker logs printer-hub-go-trial`，不包含访问码、令牌和打印机地址。

## 结束

`docker compose -f docker-compose.trial.yml down`，然后删除 `mars_printer_hub_trial` 数据库和试运行目录。
