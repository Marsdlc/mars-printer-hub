// @ts-ignore
/* eslint-disable */
import request from "@/request";

/** 下载 SQLite 数据库备份 GET /sys/database/backup */
export async function downloadBackup(options?: { [key: string]: any }) {
  return request<any>("/sys/database/backup", {
    method: "GET",
    ...(options || {}),
  });
}

/** 获取当前数据库类型 GET /sys/database/info */
export async function getDatabaseInfo(options?: { [key: string]: any }) {
  return request<API.BaseResponseDatabaseInfoVO>("/sys/database/info", {
    method: "GET",
    ...(options || {}),
  });
}
