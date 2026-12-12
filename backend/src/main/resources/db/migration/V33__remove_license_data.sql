-- License 功能已移除，清理遗留的授权相关配置
DELETE FROM sys_app_config
WHERE config_key IN ('install_uuid', 'license_data', 'license_data_local');
