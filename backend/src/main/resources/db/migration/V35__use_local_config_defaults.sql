-- Upgrade only the two exact historic defaults. Preserve customized URLs.
UPDATE sys_app_config
SET config_value = '{"colorUrl":"/color.json","filamentsUrl":"/filaments.json","spoolUrl":"/spoolConfig.json"}'
WHERE config_key = 'remote_config_urls'
  AND SHA2(config_value, 256) IN (
    '4412f58e41dbf37bbcf86295768c992b7754dd5e69d0d5ca01e2a881cd8bf6f1',
    'c084fd0c84b90e21b2b777241aa311d57550bfa48c3771282f53aef0c892866c'
  );
