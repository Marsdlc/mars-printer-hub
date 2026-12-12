package cn.mars.marsprinterhub.service.impl;

import cn.hutool.core.collection.CollUtil;
import cn.hutool.core.util.StrUtil;
import cn.mars.marsprinterhub.bambu.model.AmsInstance;
import cn.mars.marsprinterhub.bambu.model.AmsRackModel;
import cn.mars.marsprinterhub.bambu.model.BambuAms;
import cn.mars.marsprinterhub.bambu.model.AmsTray;
import cn.mars.marsprinterhub.bambu.mqtt.BambuMqttMessage;
import cn.mars.marsprinterhub.mapper.AmsMapper;
import cn.mars.marsprinterhub.mapper.AmsSlotsMapper;
import cn.mars.marsprinterhub.model.entity.Ams;
import cn.mars.marsprinterhub.model.entity.AmsSlots;
import cn.mars.marsprinterhub.model.entity.Printer;
import cn.mars.marsprinterhub.service.AmsService;
import cn.mars.marsprinterhub.service.AmsSlotsService;
import com.baomidou.mybatisplus.core.conditions.query.LambdaQueryWrapper;
import com.baomidou.mybatisplus.core.conditions.update.LambdaUpdateWrapper;
import com.baomidou.mybatisplus.extension.service.impl.ServiceImpl;
import jakarta.annotation.Resource;
import lombok.extern.slf4j.Slf4j;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

import java.util.Collections;
import java.util.List;
import java.util.Objects;
import java.util.stream.IntStream;

import static cn.mars.marsprinterhub.constant.BambuConstants.TRAY_EXTERNAL;

/**
 * 针对表【ams(AMS设备表)】的数据库操作Service实现
 */
@Service
@Slf4j
public class AmsServiceImpl extends ServiceImpl<AmsMapper, Ams> implements AmsService {

    @Resource
    private AmsSlotsService amsSlotsService;

    @Resource
    private AmsSlotsMapper amsSlotsMapper;

    @Override
    public void syncAmsInfo(Printer printer, BambuMqttMessage message) {
        Long printerId = printer.getId();
        Long userId = printer.getUserId();
        for (AmsInstance amsInstance : BambuAms.units(message)) {
            if (BambuAms.rackModel(message, amsInstance) != null) {
                continue;
            }
            Integer amsNo = BambuAms.id(amsInstance.getId());
            Ams ams = getByPrinterIdAndAmsNo(printerId, amsNo);
            if (ams == null) {
                ams = new Ams();
                ams.setPrinterId(printerId);
                ams.setUserId(userId);
                ams.setAmsNo(amsNo);
            }
            boolean saveOrUpdate = this.saveOrUpdate(ams);
            if (!saveOrUpdate) {
                log.warn("同步AMS信息失败: printerId={}, amsNo={}", printerId, amsNo);
                continue;
            }
            // 同步 ams 槽信息
            amsSlotsService.syncAmsSlotsInfo(ams.getId(), userId, BambuAms.trays(message, amsInstance));
        }
    }

    @Override
    @Transactional(rollbackFor = Exception.class)
    public void syncRackAms(Printer printer, BambuMqttMessage message) {
        for (AmsInstance unit : BambuAms.units(message)) {
            AmsRackModel model = BambuAms.rackModel(message, unit);
            if (model == null) {
                continue;
            }
            int amsNo = BambuAms.id(unit.getId());
            baseMapper.insertIfMissing(printer.getId(), printer.getUserId(), amsNo);
            Ams ams = getByPrinterIdAndAmsNo(printer.getId(), amsNo);
            if (ams != null && Objects.equals(ams.getUserId(), printer.getUserId())) {
                List<Integer> slotNos = IntStream.range(0, model.getSlotCount()).boxed().toList();
                amsSlotsMapper.insertIfMissing(ams.getId(), ams.getUserId(), slotNos);
            }
        }
        if (!BambuAms.usesToolRack(printer.getModel(), printer.getDeviceId(), message)) {
            return;
        }
        // 料架机型的外挂料盘在首次同步时可能为空而不显示，这里提前建档，后续装料即可直接绑定
        for (Integer externalId : BambuAms.externalSlotIds(message)) {
            baseMapper.insertIfMissing(printer.getId(), printer.getUserId(), externalId);
            Ams ams = getByPrinterIdAndAmsNo(printer.getId(), externalId);
            if (ams != null && Objects.equals(ams.getUserId(), printer.getUserId())) {
                amsSlotsMapper.insertIfMissing(ams.getId(), ams.getUserId(), List.of(externalId));
            }
        }
    }

    @Override
    public List<AmsSlots> getSlotsListByUserId(Long userId) {
        return amsSlotsService.getSlotsListByUserId(userId);
    }

    @Override
    public void syncAmsVtTray(Long printerId, Long userId, BambuMqttMessage mqttMessage) {
        AmsTray vtTray = mqttMessage.getVtTray();
        if (vtTray == null) {
            return;
        }
        // 根据打印机id和ams编号获取AMS
        Ams ams = getByPrinterIdAndAmsNo(printerId, TRAY_EXTERNAL);
        if (ams == null) {
            ams = new Ams();
            ams.setPrinterId(printerId);
            ams.setUserId(userId);
            ams.setAmsNo(TRAY_EXTERNAL);
        }
        boolean saveOrUpdate = this.saveOrUpdate(ams);
        if (!saveOrUpdate) {
            log.warn("同步外挂信息失败: printerId={}, amsNo={}", printerId, TRAY_EXTERNAL);
            return;
        }
        // 同步 ams 槽信息
        amsSlotsService.syncAmsSlotsInfo(ams.getId(), userId, Collections.singletonList(vtTray));
    }

    @Override
    public void syncAmsVirSlot(Printer printer, BambuMqttMessage mqttMessage) {
        Long printerId = printer.getId();
        Long userId = printer.getUserId();
        boolean toolRack = BambuAms.usesToolRack(printer.getModel(), printer.getDeviceId(), mqttMessage);
        List<AmsTray> virSlot = BambuAms.externalVirtualTrays(mqttMessage, toolRack);
        if (CollUtil.isEmpty(virSlot)) {
            return;
        }
        for (AmsTray amsTray : virSlot) {
            String id = amsTray.getId();
            // 根据打印机id和ams编号获取AMS
            Ams ams = getByPrinterIdAndAmsNo(printerId, Integer.valueOf(id));
            if (ams == null) {
                ams = new Ams();
                ams.setPrinterId(printerId);
                ams.setUserId(userId);
                ams.setAmsNo(Integer.valueOf(id));
            }
            boolean saveOrUpdate = this.saveOrUpdate(ams);
            if (!saveOrUpdate) {
                log.warn("同步外挂信息失败: printerId={}, amsNo={}", printerId, TRAY_EXTERNAL);
                return;
            }
            // 同步 ams 槽信息
            amsSlotsService.syncAmsSlotsInfo(ams.getId(), userId, Collections.singletonList(amsTray));
        }
    }

    @Override
    public Ams getByPrinterIdAndAmsNo(Long id, Integer activeAmsNo) {
        return this.getOne(
                new LambdaQueryWrapper<Ams>()
                        .eq(Ams::getPrinterId, id)
                        .eq(Ams::getAmsNo, activeAmsNo)
        );
    }

    @Override
    public AmsSlots getAmsSlotsByTaskAmsRef(Printer printer, BambuMqttMessage message, Integer amsRef) {
        if (printer == null) {
            return null;
        }
        BambuAms.Slot slot = BambuAms.taskSlot(printer.getModel(), message, amsRef);
        if (slot == null) {
            log.warn("无法定位任务耗材槽位: deviceId={}, amsRef={}", printer.getDeviceId(), amsRef);
            return null;
        }
        Ams ams = getByPrinterIdAndAmsNo(printer.getId(), slot.amsNo());
        if (ams == null) {
            return null;
        }
        return amsSlotsService.getByAmsIdAndSlotNo(ams.getId(), slot.slotNo());
    }

    @Override
    public List<Ams> getListByPrinterId(Long printerId) {
        return this.list(
                new LambdaQueryWrapper<Ams>()
                        .eq(Ams::getPrinterId, printerId)
        );
    }

    @Override
    public Ams getAmsByPrinterIdAndAmsNo(Long id, Integer amsNo) {
        return this.getOne(
                new LambdaQueryWrapper<Ams>()
                        .eq(Ams::getPrinterId, id)
                        .eq(Ams::getAmsNo, amsNo)
        );
    }

    @Override
    public void updateHomeAssistantEntityIds(Long amsId, String temperatureEntityId, String humidityEntityId) {
        update(
                new LambdaUpdateWrapper<Ams>()
                        .eq(Ams::getId, amsId)
                        .set(Ams::getTemperatureEntityId, StrUtil.isBlank(temperatureEntityId) ? null : temperatureEntityId)
                        .set(Ams::getHumidityEntityId, StrUtil.isBlank(humidityEntityId) ? null : humidityEntityId)
        );
    }

    @Override
    public void removeByUserIdAndPrinterId(Long userId, Long printerId) {
        List<Ams> list = list(
                new LambdaQueryWrapper<Ams>()
                        .eq(Ams::getUserId, userId)
                        .eq(Ams::getPrinterId, printerId)
        );
        if (CollUtil.isEmpty(list)) {
            return;
        }

        List<Long> ids = list.stream().map(Ams::getId).toList();
        removeByIds(ids);
        amsSlotsService.removeByAmsIds(ids);
    }

}
