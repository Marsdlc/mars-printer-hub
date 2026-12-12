package cn.mars.marsprinterhub.service;

import cn.mars.marsprinterhub.bambu.mqtt.BambuMqttMessage;
import cn.mars.marsprinterhub.model.entity.Ams;
import cn.mars.marsprinterhub.model.entity.AmsSlots;
import cn.mars.marsprinterhub.model.entity.Printer;
import com.baomidou.mybatisplus.extension.service.IService;

import java.util.List;

/**
 * 针对表【ams(AMS设备表)】的数据库操作Service
 */
public interface AmsService extends IService<Ams> {


    /**
     * 同步AMS信息
     *
     */
    void syncAmsInfo(Printer printer, BambuMqttMessage message);

    void syncRackAms(Printer printer, BambuMqttMessage message);

    /**
     * 根据用户ID获取槽位列表
     *
     * @return 槽位列表
     */
    List<AmsSlots> getSlotsListByUserId(Long userId);

    /**
     * 同步外挂槽位
     */
    void syncAmsVtTray(Long printerId, Long userId, BambuMqttMessage mqttMessage);

    /**
     * 同步虚拟槽位
     */
    void syncAmsVirSlot(Printer printer, BambuMqttMessage mqttMessage);

    /**
     * 根据打印机ID和AMS编号获取AMS信息
     */
    Ams getByPrinterIdAndAmsNo(Long id, Integer activeAmsNo);

    /**
     * 根据云端任务 amsDetailMapping.ams 获取对应的槽位绑定信息
     *
     * @param printer 打印机
     * @param message 设备当前状态（用于定位 AMS 3H/3P 料架编号），可为 null
     * @param amsRef  任务中的扁平槽位编号
     * @return 无法准确定位到槽位时返回 null
     */
    AmsSlots getAmsSlotsByTaskAmsRef(Printer printer, BambuMqttMessage message, Integer amsRef);

    /**
     * 根据打印机ID获取AMS列表
     */
    List<Ams> getListByPrinterId(Long printerId);

    Ams getAmsByPrinterIdAndAmsNo(Long id, Integer amsNo);

    /**
     * 更新 AMS 的 Home Assistant 温湿度实体ID
     */
    void updateHomeAssistantEntityIds(Long amsId, String temperatureEntityId, String humidityEntityId);

    void removeByUserIdAndPrinterId(Long userId, Long printerId);
}
