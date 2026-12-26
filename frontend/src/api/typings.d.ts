declare namespace API {
  type AdminBanUserDTO = {
    reason?: string;
    userId: number;
  };

  type AdminResetPasswordDTO = {
    confirmPassword: string;
    newPassword: string;
    userId: number;
  };

  type adminUnbanUserParams = {
    userId: number;
  };

  type Airduct = {
    parts?: AirductPart[];
    state?: number;
  };

  type AirductPart = {
    id?: number;
    state?: number;
  };

  type AmsBindRequest = {
    amsId: number;
    slotNo: number;
    spoolId: number;
    syncUpdateDevice?: boolean;
    trayInfoIdx?: string;
  };

  type AmsDetailMappingDTO = {
    ams?: number;
    filamentId?: string;
    filamentType?: string;
    sourceColor?: string;
    targetColor?: string;
    targetFilamentType?: string;
    weight?: number;
  };

  type AmsEntityUpdateDTO = {
    amsId: number;
    humidityEntityId?: string;
    temperatureEntityId?: string;
  };

  type AmsInstance = {
    dry_setting?: DrySetting;
    dry_time?: number;
    humidity?: string;
    humidity_raw?: number;
    id?: string;
    info?: Record<string, any>;
    temp?: string;
    tray?: AmsTray[];
    zone_info?: AmsZone[];
  };

  type AmsSlotsVO = {
    amsId?: number;
    id?: number;
    presence?: "EMPTY" | "READING" | "LOADED" | "UNKNOWN";
    slotNo?: number;
    spool?: SpoolVO;
    spoolId?: number;
    trayColor?: string;
    trayInfoIdx?: string;
    trayType?: string;
  };

  type AmsStatus = {
    ams?: AmsInstance[];
    power_on_flag?: boolean;
    tray_exist_bits?: string;
    tray_now?: number;
    tray_tar?: string;
  };

  type AmsTray = {
    exists?: boolean;
    id?: string;
    nozzle_temp_max?: string;
    nozzle_temp_min?: string;
    remain?: number;
    state?: number;
    tray_color?: string;
    tray_info_idx?: string;
    tray_type?: string;
  };

  type AmsVO = {
    amsModel?: string;
    amsName?: string;
    amsNo?: number;
    drySetting?: DrySetting;
    dryTime?: number;
    humidity?: string;
    humidityEntityId?: string;
    id?: number;
    slots?: AmsSlotsVO[];
    temperature?: string;
    temperatureEntityId?: string;
    trayNow?: number;
    zones?: AmsZone[];
  };

  type AmsZone = {
    drySetting?: DrySetting;
    dryTime?: number;
    humidityRaw?: number;
    temp?: string;
    zoneId?: number;
    zoneSlots?: number[];
  };

  type BambuDeviceDTO = {
    dev_access_code?: string;
    dev_id?: string;
    dev_model_name?: string;
    dev_product_name?: string;
    dev_structure?: string;
    name?: string;
    nozzle_diameter?: number;
    online?: boolean;
    print_status?: string;
  };

  type BambuLoginDTO = {
    email: string;
    password: string;
  };

  type BambuLoginWithCodeDTO = {
    account: string;
    code: string;
  };

  type BambuMqttMessage = {
    ams?: AmsStatus;
    auxFanSpeedPercentage?: number;
    bed_temper?: number;
    big_fan1_speed?: number;
    big_fan2_speed?: number;
    chamberFanSpeedPercentage?: number;
    coolingFanSpeedPercentage?: number;
    cooling_fan_speed?: number;
    device?: DeviceStatus;
    empty?: boolean;
    gcode_state?: string;
    hms?: HmsError[];
    ipcam?: IpcamInfo;
    layer_num?: number;
    lights_report?: LightInfo[];
    mc_percent?: number;
    mc_remaining_time?: number;
    net?: NetworkInfo;
    nozzle_target_temper?: number;
    nozzle_temper?: number;
    secondaryAuxFanSpeedPercentage?: number;
    total_layer_num?: number;
    versionInfo?: BambuVersionInfo;
    vir_slot?: AmsTray[];
    vt_tray?: AmsTray;
  };

  type BambuSmsSendDTO = {
    account?: string;
  };

  type BambuTaskDTO = {
    amsDetailMapping?: AmsDetailMappingDTO[];
    bedType?: string;
    costTime?: number;
    cover?: string;
    designId?: number;
    designTitle?: string;
    deviceId?: string;
    deviceModel?: string;
    deviceName?: string;
    endTime?: string;
    feedbackStatus?: number;
    id?: number;
    instanceId?: number;
    isPrintable?: boolean;
    isPublicProfile?: boolean;
    length?: number;
    mode?: string;
    modelId?: string;
    plateIndex?: number;
    plateName?: string;
    profileId?: number;
    startTime?: string;
    status?: number;
    title?: string;
    weight?: number;
  };

  type BambuTaskListResponseDTO = {
    hits?: BambuTaskDTO[];
    total?: number;
  };

  type BambuVersionInfo = {
    modules?: Module[];
  };

  type BaseResponseAmsStatus = {
    code?: number;
    data?: AmsStatus;
    message?: string;
  };

  type BaseResponseBambuDeviceDTO = {
    code?: number;
    data?: BambuDeviceDTO;
    message?: string;
  };

  type BaseResponseBambuTaskDTO = {
    code?: number;
    data?: BambuTaskDTO;
    message?: string;
  };

  type BaseResponseBambuTaskListResponseDTO = {
    code?: number;
    data?: BambuTaskListResponseDTO;
    message?: string;
  };

  type BaseResponseBoolean = {
    code?: number;
    data?: boolean;
    message?: string;
  };

  type BaseResponseDatabaseInfoVO = {
    code?: number;
    data?: DatabaseInfoVO;
    message?: string;
  };

  type BaseResponseDeviceCompleteVO = {
    code?: number;
    data?: DeviceCompleteVO;
    message?: string;
  };

  type BaseResponseDeviceStatusCache = {
    code?: number;
    data?: DeviceStatusCache;
    message?: string;
  };

  type BaseResponseDeviceStreamVO = {
    code?: number;
    data?: DeviceStreamVO;
    message?: string;
  };

  type BaseResponseDouble = {
    code?: number;
    data?: number;
    message?: string;
  };

  type BaseResponseHomeAssistantConfigVO = {
    code?: number;
    data?: HomeAssistantConfigVO;
    message?: string;
  };

  type BaseResponseHomeAssistantEntityStateVO = {
    code?: number;
    data?: HomeAssistantEntityStateVO;
    message?: string;
  };

  type BaseResponseHomeVO = {
    code?: number;
    data?: HomeVO;
    message?: string;
  };

  type BaseResponseIPageOrderVO = {
    code?: number;
    data?: IPageOrderVO;
    message?: string;
  };

  type BaseResponseIPageSpoolUsedRecordVO = {
    code?: number;
    data?: IPageSpoolUsedRecordVO;
    message?: string;
  };

  type BaseResponseIPageSpoolVO = {
    code?: number;
    data?: IPageSpoolVO;
    message?: string;
  };

  type BaseResponseListBambuDeviceDTO = {
    code?: number;
    data?: BambuDeviceDTO[];
    message?: string;
  };

  type BaseResponseListConfigItemVO = {
    code?: number;
    data?: ConfigItemVO[];
    message?: string;
  };

  type BaseResponseListDeviceSimpleVO = {
    code?: number;
    data?: DeviceSimpleVO[];
    message?: string;
  };

  type BaseResponseListNotificationConfigDTO = {
    code?: number;
    data?: NotificationConfigDTO[];
    message?: string;
  };

  type BaseResponseListOrderQuoteDraftDTO = {
    code?: number;
    data?: OrderQuoteDraftDTO[];
    message?: string;
  };

  type BaseResponseListOrderVO = {
    code?: number;
    data?: OrderVO[];
    message?: string;
  };

  type BaseResponseListSpoolUsedRecordVO = {
    code?: number;
    data?: SpoolUsedRecordVO[];
    message?: string;
  };

  type BaseResponseListSpoolUsedSnapshots = {
    code?: number;
    data?: SpoolUsedSnapshots[];
    message?: string;
  };

  type BaseResponseListSpoolVO = {
    code?: number;
    data?: SpoolVO[];
    message?: string;
  };

  type BaseResponseListUserListItemVO = {
    code?: number;
    data?: UserListItemVO[];
    message?: string;
  };

  type BaseResponseListUserPasskeyCredentialVO = {
    code?: number;
    data?: UserPasskeyCredentialVO[];
    message?: string;
  };

  type BaseResponseMapStringObject = {
    code?: number;
    data?: Record<string, any>;
    message?: string;
  };

  type BaseResponseMapStringString = {
    code?: number;
    data?: Record<string, any>;
    message?: string;
  };

  type BaseResponseNotificationResult = {
    code?: number;
    data?: NotificationResult;
    message?: string;
  };

  type BaseResponseObjectStorageConfigVO = {
    code?: number;
    data?: ObjectStorageConfigVO;
    message?: string;
  };

  type BaseResponseOpenDeviceInfoVO = {
    code?: number;
    data?: OpenDeviceInfoVO;
    message?: string;
  };

  type BaseResponseOpenRegistrationConfigVO = {
    code?: number;
    data?: OpenRegistrationConfigVO;
    message?: string;
  };

  type BaseResponseOrderSummaryDTO = {
    code?: number;
    data?: OrderSummaryDTO;
    message?: string;
  };

  type BaseResponseOrderVO = {
    code?: number;
    data?: OrderVO;
    message?: string;
  };

  type BaseResponsePagePrinterVO = {
    code?: number;
    data?: PagePrinterVO;
    message?: string;
  };

  type BaseResponsePasskeyAssertionStartVO = {
    code?: number;
    data?: PasskeyAssertionStartVO;
    message?: string;
  };

  type BaseResponsePasskeyConfigVO = {
    code?: number;
    data?: PasskeyConfigVO;
    message?: string;
  };

  type BaseResponsePasskeyRegisterResultVO = {
    code?: number;
    data?: PasskeyRegisterResultVO;
    message?: string;
  };

  type BaseResponsePasskeyRegistrationStartVO = {
    code?: number;
    data?: PasskeyRegistrationStartVO;
    message?: string;
  };

  type BaseResponsePrinterVO = {
    code?: number;
    data?: PrinterVO;
    message?: string;
  };

  type BaseResponsePublicAccessUrlVO = {
    code?: number;
    data?: PublicAccessUrlVO;
    message?: string;
  };

  type BaseResponseSpoolQueryOptionsVO = {
    code?: number;
    data?: SpoolQueryOptionsVO;
    message?: string;
  };

  type BaseResponseSpoolSummaryVO = {
    code?: number;
    data?: SpoolSummaryVO;
    message?: string;
  };

  type BaseResponseSpoolUsedRecordVO = {
    code?: number;
    data?: SpoolUsedRecordVO;
    message?: string;
  };

  type BaseResponseSpoolVO = {
    code?: number;
    data?: SpoolVO;
    message?: string;
  };

  type BaseResponseString = {
    code?: number;
    data?: string;
    message?: string;
  };

  type BaseResponseUserApiKeyCreateVO = {
    code?: number;
    data?: UserApiKeyCreateVO;
    message?: string;
  };

  type BaseResponseUserApiKeyVO = {
    code?: number;
    data?: UserApiKeyVO;
    message?: string;
  };

  type BaseResponseUserBambuRegionVO = {
    code?: number;
    data?: UserBambuRegionVO;
    message?: string;
  };

  type BaseResponseUserConfigDTO = {
    code?: number;
    data?: UserConfigDTO;
    message?: string;
  };

  type BaseResponseUserVO = {
    code?: number;
    data?: UserVO;
    message?: string;
  };

  type clearDeviceCacheParams = {
    /** 设备ID */
    deviceId: string;
  };

  type ConfigItemVO = {
    enabled?: boolean;
    key?: string;
    name?: string;
  };

  type bambuMqttConnectParams = {
    /** 设备ID */
    deviceId: string;
  };

  type Consumable = {
    material?: number;
    price?: number;
    weight?: number;
  };

  type Ctc = {
    info?: CtcInfo;
    state?: number;
  };

  type CtcInfo = {
    temp?: number;
  };

  type DailyInboundStats = {
    amount?: number;
    count?: number;
    date?: string;
  };

  type DatabaseInfoVO = {
    backupDownloadSupported?: boolean;
    type?: string;
  };

  type deleteDraftParams = {
    /** 草稿 ID */
    id: string;
  };

  type deleteOrderParams = {
    /** 订单 ID */
    id: number;
  };

  type deletePasskeyParams = {
    credentialId: number;
  };

  type deleteSpoolParams = {
    /** 耗材ID */
    id: number;
  };

  type deleteSpoolUsedRecordParams = {
    /** 耗材使用记录ID */
    id: number;
  };

  type DeviceCompleteVO = {
    activeNozzle?: string;
    amsList?: AmsVO[];
    bedTemp?: number;
    chamberLight?: string;
    chamberLight2?: string;
    chamberTemp?: number;
    deviceWritesSupported?: boolean;
    fans?: FanStatusVO;
    hmsErrors?: HmsErrorVO[];
    lastUpdateTime?: number;
    layerNum?: number;
    leftNozzleTemp?: number;
    leftTargetNozzleTemp?: number;
    mqttConnectStatus?: number;
    nozzleTemp?: number;
    power?: HomeAssistantEntityStateVO;
    rightNozzleTemp?: number;
    rightTargetNozzleTemp?: number;
    status?: PrinterStatusVO;
    targetNozzleTemp?: number;
    totalLayerNum?: number;
    workLight?: string;
  };

  type DeviceSimpleVO = {
    deviceId?: string;
    id?: number;
    model?: string;
    name?: string;
    sort?: number;
  };

  type DeviceStatus = {
    airduct?: Airduct;
    ctc?: Ctc;
    extruder?: Extruder;
  };

  type DeviceStatusCache = {
    deviceId?: string;
    message?: BambuMqttMessage;
    timestamp?: string;
  };

  type DeviceStreamVO = {
    fps?: number;
    latencyHint?: string;
    liveviewCamera?: string;
    liveviewCameras?: string[];
    streamType?: string;
    url?: string;
  };

  type disconnectStreamParams = {
    /** 设备 ID */
    deviceId: string;
    /** 断流类型：auto/hls/mjpeg/all */
    type?: string;
  };

  type DrySetting = {
    dryDuration?: number;
    dryFilament?: string;
    dryTemperature?: number;
  };

  type Extruder = {
    info?: ExtruderInfo[];
    state?: number;
  };

  type ExtruderInfo = {
    id?: number;
    snow?: number;
    temp?: number;
  };

  type FanStatusVO = {
    auxFanSpeedPercentage?: number;
    chamberFanSpeedPercentage?: number;
    coolingFanSpeedPercentage?: number;
    secondaryAuxFanSpeedPercentage?: number;
  };

  type FinalQuote = {
    design?: number;
    logistics?: number;
    other?: number;
  };

  type finishPasskeyLoginParams = {
    requestId: string;
  };

  type finishPasskeyRegistrationParams = {
    requestId: string;
  };

  type getAllAvailableSpoolsWithIdParams = {
    /** 需要保留的耗材ID（即使已用完也返回） */
    spoolId: number;
  };

  type getAmsStatusParams = {
    /** 设备ID */
    deviceId: string;
  };

  type getCompleteInfoParams = {
    /** 设备 ID */
    deviceId: number;
  };

  type getDeviceAccessCodeParams = {
    /** 设备ID */
    deviceId: string;
  };

  type getDeviceInfoParams = {
    deviceId: string;
  };

  type getDeviceParams = {
    /** 设备ID */
    deviceId: string;
  };

  type getDeviceStatusParams = {
    /** 设备ID */
    deviceId: string;
  };

  type getHomeAssistantEntityStateParams = {
    /** Home Assistant 实体 ID */
    entityId: string;
  };

  type getLatestDeviceStatusParams = {
    /** 设备ID */
    deviceId: string;
  };

  type getLatestParams = {
    /** 设备ID */
    deviceId: string;
  };

  type getOrderParams = {
    /** 订单 ID */
    id: number;
  };

  type getOrderPrintDurationParams = {
    /** 订单 ID */
    id: number;
  };

  type getPrinterParams = {
    /** 打印机 ID */
    id: number;
  };

  type getPrinterPowerParams = {
    /** 打印机 ID */
    printerId: number;
  };

  type getPrintProgressParams = {
    /** 设备ID */
    deviceId: string;
  };

  type getPrintStatusParams = {
    /** 设备ID */
    deviceId: string;
  };

  type getSpoolParams = {
    /** 耗材ID */
    id: number;
  };

  type getSpoolSummaryParams = {
    /** 是否排除已用完的耗材 */
    excludeFinished?: boolean;
    /** 品牌，单个值，精准匹配 */
    brand?: string;
    /** 材料类型，单个值，精准匹配 */
    materialType?: string;
  };

  type getSpoolUsedRecordParams = {
    /** 耗材使用记录ID */
    id: number;
  };

  type getStreamContentParams = {
    /** 设备 ID */
    deviceId: string;
  };

  type getStreamInfoParams = {
    deviceId: string;
  };

  type getTaskListParams = {
    /** 偏移量，从第几条开始 */
    offset?: number;
    /** 每页数量 */
    limit?: number;
    /** 开始时间戳（秒），0表示不限制 */
    startTime?: number;
    /** 结束时间戳（秒），0表示不限制 */
    endTime?: number;
    /** 状态列表 */
    statusList?: string;
    /** 搜索关键字 */
    query?: string;
  };

  type handleTaskParams = {
    /** 设备 ID */
    deviceId: string;
  };

  type HmsError = {
    attr?: number;
    code?: number;
  };

  type HmsErrorVO = {
    code?: string;
    message?: string;
    module?: string;
    severity?: string;
  };

  type HomeAssistantConfigSaveDTO = {
    apiKey?: string;
    baseUrl: string;
    scaleEntityId?: string;
  };

  type HomeAssistantConfigVO = {
    apiKey?: string;
    baseUrl?: string;
    scaleEntityId?: string;
  };

  type HomeAssistantEntityStateVO = {
    entityId?: string;
    state?: string;
    unit?: string;
  };

  type HomeVO = {
    last10UsedRecords?: SpoolUsedRecordHomeSummaryVO[];
    lowStock?: SpoolHomeSummaryVO[];
    printers?: PrinterHomeSummaryVO[];
    recentlyAdded?: SpoolHomeSummaryVO[];
    successfulPrints?: number;
    totalUsedSpoolsWeight?: number;
    weeklyUsedTime?: number;
  };

  type IPageOrderVO = {
    current?: number;
    pages?: number;
    records?: OrderVO[];
    size?: number;
    total?: number;
  };

  type IPageSpoolUsedRecordVO = {
    current?: number;
    pages?: number;
    records?: SpoolUsedRecordVO[];
    size?: number;
    total?: number;
  };

  type IPageSpoolVO = {
    current?: number;
    pages?: number;
    records?: SpoolVO[];
    size?: number;
    total?: number;
  };

  type IpcamInfo = {
    current_liveview?: number;
    rtsp_url?: string;
    support_liveview_cams?: number[];
  };

  type isDeviceOnlineParams = {
    /** 设备ID */
    deviceId: string;
  };

  type JsonNode = true;

  type LightInfo = {
    mode?: string;
    node?: string;
  };

  type listOrdersParams = {
    current: number;
    size: number;
    orderName?: string;
    customerName?: string;
    customerSource?: string;
    status?: number;
    sortField?: string;
    sortOrder?: string;
  };

  type listPagePrintersParams = {
    current: number;
    size: number;
    name?: string;
    deviceId?: string;
    model?: string;
    ipAddress?: string;
  };

  type listSpoolsParams = {
    current: number;
    size: number;
    id?: number;
    name?: string;
    keyword?: string;
    materialType?: string[];
    brand?: string;
    minPrice?: number;
    maxPrice?: number;
    appearance?: number[];
    status?: number;
    sortField?: string;
    sortOrder?: string;
  };

  type listSpoolUsedRecordByOrderIdParams = {
    /** 耗材 ID */
    orderId: number;
  };

  type listSpoolUsedRecordBySpoolIdParams = {
    /** 耗材ID */
    spoolId: number;
  };

  type listSpoolUsedRecordPageParams = {
    current: number;
    size: number;
    title?: string;
    spoolId?: number;
    deviceId?: string;
    status?: number;
    orderId?: number;
    isBindOrder?: number;
  };

  type listSpoolUsedSnapshotParams = {
    /** 记录id */
    recordId: number;
  };

  type Module = {
    id?: string;
    name?: string;
    productName?: string;
  };

  type NetworkInfo = {
    conf?: Record<string, any>;
    info?: NetworkInterface[];
  };

  type NetworkInterface = {
    ip?: number;
    mask?: number;
  };

  type NotificationConfigDTO = {
    channel?: string;
    config?: Record<string, any>;
    enabled?: boolean;
    name?: string;
    sort?: number;
  };

  type NotificationResult = {
    channel?: string;
    errorMessage?: string;
    messageId?: string;
    responseData?: Record<string, any>;
    sendTime?: string;
    success?: boolean;
  };

  type ObjectStorageConfigSaveDTO = {
    accessKey?: string;
    accountId?: string;
    bucket?: string;
    enabled: boolean;
    endpoint?: string;
    provider?: "COS" | "R2" | "RUSTFS";
    publicUrl?: string;
    region?: string;
    secretKey?: string;
  };

  type ObjectStorageConfigVO = {
    accountId?: string;
    bucket?: string;
    credentialsConfigured?: boolean;
    enabled?: boolean;
    endpoint?: string;
    loadFailed?: boolean;
    provider?: string;
    publicUrl?: string;
    region?: string;
  };

  type OpenDeviceInfoVO = {
    activeNozzle?: string;
    bedTemp?: number;
    chamberLight?: string;
    chamberLight2?: string;
    chamberTemp?: number;
    deviceId?: string;
    fans?: FanStatusVO;
    hmsErrors?: HmsErrorVO[];
    layerNum?: number;
    leftNozzleTemp?: number;
    leftTargetNozzleTemp?: number;
    model?: string;
    name?: string;
    nozzleTemp?: number;
    printProgress?: number;
    printStatus?: string;
    remainingTime?: number;
    rightNozzleTemp?: number;
    rightTargetNozzleTemp?: number;
    targetNozzleTemp?: number;
    taskImage?: string;
    totalLayerNum?: number;
    trayType?: string;
    workLight?: string;
  };

  type OpenRegistrationConfigSaveDTO = {
    enabled: boolean;
  };

  type OpenRegistrationConfigVO = {
    enabled?: boolean;
  };

  type OrderAssetsUpdateDTO = {
    id: number;
    images?: string[];
    models?: string[];
  };

  type OrderBindRecordsDTO = {
    orderId?: number;
    recordIds?: number[];
  };

  type OrderCreateDTO = {
    customerName: string;
    customerSource?: string;
    designCost?: number;
    electricityCost?: number;
    id?: number;
    laborCost?: number;
    logisticsCost?: number;
    orderName: string;
    otherCost?: number;
    remark?: string;
    totalIncome: number;
  };

  type OrderItem = {
    asc?: boolean;
    column?: string;
  };

  type OrderOtherCostUpdateDTO = {
    designCost?: number;
    electricityCost?: number;
    id?: number;
    laborCost?: number;
    logisticsCost?: number;
    otherCost?: number;
  };

  type OrderQuantityAdjustDTO = {
    operation: "INBOUND" | "OUTBOUND";
    orderId: number;
    quantity: number;
    unitPrice?: number;
  };

  type OrderQuoteDraftDTO = {
    consumables?: Consumable[];
    customerName?: string;
    electricityPrice?: number;
    finalQuote?: FinalQuote;
    id?: number;
    laborHourlyRate?: number;
    orderName?: string;
    power?: number;
    printDuration?: number;
    timestamp?: number;
    totalIncome?: number;
  };

  type OrderStatusUpdateDTO = {
    status?: number;
  };

  type OrderSummaryDTO = {
    totalCost?: number;
    totalIncome?: number;
    totalProfit?: number;
  };

  type OrderUnbindRecordDTO = {
    orderId?: number;
    recordId?: number;
  };

  type OrderUpdateDTO = {
    customerName?: string;
    customerSource?: string;
    id?: number;
    orderName?: string;
    otherCost?: number;
    remark?: string;
    totalIncome?: number;
  };

  type OrderVO = {
    createTime?: string;
    customerName?: string;
    customerSource?: string;
    designCost?: number;
    electricityCost?: number;
    endTime?: string;
    id?: number;
    images?: string[];
    laborCost?: number;
    logisticsCost?: number;
    materialCost?: number;
    models?: string[];
    orderName?: string;
    otherCost?: number;
    profit?: number;
    quantity?: number;
    remark?: string;
    startTime?: string;
    status?: number;
    totalIncome?: number;
    userId?: number;
  };

  type PagePrinterVO = {
    countId?: string;
    current?: number;
    maxLimit?: number;
    optimizeCountSql?: PagePrinterVO;
    optimizeJoinOfCountSql?: boolean;
    orders?: OrderItem[];
    pages?: number;
    records?: PrinterVO[];
    searchCount?: PagePrinterVO;
    size?: number;
    total?: number;
  };

  type PasskeyAssertionStartVO = {
    options?: JsonNode;
    requestId?: string;
  };

  type PasskeyConfigSaveDTO = {
    origins: string[];
    rpId: string;
  };

  type PasskeyConfigVO = {
    origins?: string[];
    rpId?: string;
  };

  type PasskeyRegisterResultVO = {
    credentialId?: number;
    nickname?: string;
  };

  type PasskeyRegistrationStartVO = {
    options?: JsonNode;
    requestId?: string;
  };

  type PriceRangeDistribution = {
    count?: number;
    maxPrice?: number;
    minPrice?: number;
    priceRange?: string;
  };

  type PrinterChamberTempEntityUpdateDTO = {
    chamberTempEntityId?: string;
    printerId: number;
  };

  type PrinterCustomCameraRtspUrlUpdateDTO = {
    customCameraRtspUrl?: string;
    printerId: number;
  };

  type PrinterHomeSummaryVO = {
    deviceId?: string;
    id?: number;
    mcPercent?: number;
    model?: string;
    name?: string;
    remainingTime?: number;
    sort?: number;
    status?: string;
  };

  type PrinterLocationUpdateDTO = {
    location?: string;
    printerId: number;
  };

  type PrinterPowerEntityUpdateDTO = {
    powerEntityId?: string;
    printerId: number;
  };

  type PrinterRefreshDTO = {
    printerId: number;
  };

  type PrinterSortUpdateDTO = {
    id?: number;
    sort?: number;
  };

  type PrinterStatusVO = {
    deviceId?: string;
    model?: string;
    name?: string;
    printProgress?: number;
    printStatus?: string;
    remainingTime?: number;
    taskImage?: string;
  };

  type PrinterUnbindDTO = {
    printerId: number;
  };

  type PrinterVO = {
    accessCode?: string;
    chamberTempEntityId?: string;
    createTime?: string;
    customCameraRtspUrl?: string;
    deviceId?: string;
    id?: number;
    ipAddress?: string;
    location?: string;
    model?: string;
    name?: string;
    powerEntityId?: string;
    updateTime?: string;
    userId?: number;
  };

  type PublicAccessUrlSaveDTO = {
    publicAccessUrl?: string;
  };

  type PublicAccessUrlVO = {
    publicAccessUrl?: string;
  };

  type refreshParams = {
    /** 设备ID */
    deviceId: string;
  };

  type setEnabledParams = {
    channel: string;
    enabled: boolean;
  };

  type SpoolCheckDTO = {
    /** 耗材ID */
    spoolId: number;
    /** 使用重量(克) */
    usedWeight: number;
  };

  type SpoolCreateDTO = {
    appearance?: number;
    brand?: string;
    color?: string;
    materialType: string;
    name: string;
    netWeight: number;
    num: number;
    price?: number;
    remark?: string;
    spoolWeight: number;
    usedWeight?: number;
  };

  type SpoolHomeSummaryVO = {
    appearance?: number;
    brand?: string;
    color?: string;
    createTime?: string;
    id?: number;
    materialType?: string;
    name?: string;
    remainingPercentage?: number;
    remainingWeight?: number;
  };

  type SpoolQueryOptionsVO = {
    appearance?: number[];
    brand?: string[];
    materialTypes?: string[];
  };

  type SpoolSummaryVO = {
    appearanceDistribution?: Record<string, any>;
    brandDistribution?: Record<string, any>;
    colorDistribution?: Record<string, any>;
    materialTypeDistribution?: Record<string, any>;
    priceRangeDistribution?: PriceRangeDistribution[];
    recent30DaysInboundStats?: DailyInboundStats[];
    totalCost?: number;
    totalCount?: number;
    totalDepreciationCost?: number;
    totalElectricityCost?: number;
    totalNetWeight?: number;
    totalPrice?: number;
    totalRemainingWeight?: number;
    totalUsedWeight?: number;
    usageStatusDistribution?: UsageStatusDistribution;
  };

  type SpoolUpdateDTO = {
    appearance?: number;
    brand?: string;
    color?: string;
    firstUsedTime?: string;
    id: number;
    lastUsedTime?: string;
    materialType?: string;
    name?: string;
    netWeight?: number;
    price?: number;
    remark?: string;
    spoolWeight?: number;
    usedWeight?: number;
  };

  type SpoolUsedRecordHomeSummaryVO = {
    actualWeight?: number;
    cost?: number;
    coverUrl?: string;
    createTime?: string;
    depreciationCost?: number;
    electricityCost?: number;
    id?: number;
    spoolId?: number;
    spoolName?: string;
    status?: number;
    statusText?: string;
    title?: string;
  };

  type SpoolUsedRecordVO = {
    actualWeight?: number;
    cost?: number;
    coverUrl?: string;
    createTime?: string;
    depreciationCost?: number;
    deviceName?: string;
    electricityCost?: number;
    endTime?: string;
    id?: number;
    orderId?: number;
    printProgress?: number;
    spoolId?: number;
    spoolVO?: SpoolVO;
    startTime?: string;
    status?: number;
    statusText?: string;
    taskId?: number;
    taskWeight?: number;
    title?: string;
    userId?: number;
  };

  type SpoolUsedSnapshots = {
    createTime?: string;
    id?: number;
    imageUrl?: string;
    percent?: number;
    recordId?: number;
  };

  type SpoolUseDTO = {
    /** 耗材ID */
    spoolId: number;
    /** 使用重量(克) */
    usedWeight: number;
  };

  type SpoolVO = {
    appearance?: number;
    brand?: string;
    color?: string;
    createTime?: string;
    firstUsedTime?: string;
    id?: number;
    lastUsedTime?: string;
    materialType?: string;
    name?: string;
    netWeight?: number;
    price?: number;
    remainingPercentage?: number;
    remainingWeight?: number;
    remark?: string;
    spoolWeight?: number;
    updateTime?: string;
    usedWeight?: number;
    userId?: number;
  };

  type SseEmitter = {
    timeout?: number;
  };

  type StreamingResponseBody = true;

  type switchChamberLight2Params = {
    /** 设备 ID */
    deviceId: string;
  };

  type switchChamberLightParams = {
    /** 设备 ID */
    deviceId: string;
  };

  type switchLiveviewCameraParams = {
    /** 设备 ID */
    deviceId: string;
    /** 摄像头：main/birdseye */
    camera: string;
  };

  type testConfigParams = {
    channel: string;
  };

  type transferSpoolUsedRecordParams = {
    /** 耗材使用记录ID */
    id: number;
    /** 新耗材ID */
    newSpoolId: number;
  };

  type updateConfigParams = {
    channel: string;
  };

  type updateStatusParams = {
    id: number;
  };

  type UsageStatusDistribution = {
    finished?: number;
    inUse?: number;
    unused?: number;
  };

  type UserApiKeyCreateDTO = {
    name: string;
  };

  type UserApiKeyCreateVO = {
    apiKey?: string;
    createTime?: string;
    id?: number;
    keyPrefix?: string;
    lastUsedIp?: string;
    lastUsedTime?: string;
    name?: string;
    status?: number;
    updateTime?: string;
  };

  type UserApiKeyUpdateDTO = {
    name: string;
  };

  type UserApiKeyVO = {
    createTime?: string;
    id?: number;
    keyPrefix?: string;
    lastUsedIp?: string;
    lastUsedTime?: string;
    name?: string;
    status?: number;
    updateTime?: string;
  };

  type UserBambuRegionUpdateDTO = {
    bambuRegion: "CHINA" | "OTHER";
  };

  type UserBambuRegionVO = {
    bambuRegion?: "CHINA" | "OTHER";
  };

  type UserChangePasswordDTO = {
    confirmPassword: string;
    newPassword: string;
    oldPassword: string;
  };

  type UserConfigDTO = {
    cornerStyle?: string;
    depreciationPerHour?: number;
    desktopLayout?: string;
    desktopTheme?: string;
    electricityPricePerKwh?: number;
    font?: string;
    laborCostPerHour?: number;
    mobileBackgroundUrl?: string;
    mobileTheme?: string;
    orderDefaultStatus?: string;
    pageSize?: number;
    powerWatt?: number;
    spoolDefaultStatus?: string;
    spoolRecordDefaultStatus?: string;
    webBackgroundUrl?: string;
  };

  type UserListItemVO = {
    banReason?: string;
    banTime?: string;
    createTime?: string;
    id?: number;
    isBanned?: boolean;
    lastLoginTime?: string;
    nickname?: string;
    username?: string;
  };

  type UserLoginDTO = {
    password: string;
    username: string;
  };

  type UserPasskeyCredentialVO = {
    attachment?: string;
    createTime?: string;
    credentialId?: string;
    id?: number;
    lastUsedTime?: string;
    nickname?: string;
    transports?: string;
  };

  type UserPasskeyLoginFinishDTO = {
    credential: string;
  };

  type UserPasskeyLoginStartDTO = {
    username?: string;
  };

  type UserPasskeyRegisterFinishDTO = {
    credential: string;
    nickname?: string;
  };

  type UserPasskeyRegisterStartDTO = {
    nickname?: string;
  };

  type UserRegisterDTO = {
    bambuRegion?: "CHINA" | "OTHER";
    nickname?: string;
    password: string;
    username: string;
  };

  type UserUpdateDTO = {
    avatar?: string;
    email?: string;
    nickname?: string;
    phone?: string;
  };

  type UserVO = {
    avatar?: string;
    bambuRegion?: "CHINA" | "OTHER";
    bambuTokenExpireTime?: string;
    bambuUsername?: string;
    banReason?: string;
    banTime?: string;
    createTime?: string;
    email?: string;
    id?: number;
    isBanned?: boolean;
    isIntranet?: boolean;
    lastLoginTime?: string;
    nickname?: string;
    phone?: string;
    role?: string;
    username?: string;
  };
}
