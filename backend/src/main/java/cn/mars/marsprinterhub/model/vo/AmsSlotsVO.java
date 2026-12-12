package cn.mars.marsprinterhub.model.vo;

import cn.mars.marsprinterhub.bambu.model.AmsTray;

import lombok.Data;

/**
 * AMS 槽位视图对象
 */
@Data
public class AmsSlotsVO {

    private AmsTray.Presence presence;
    /**
     * 主键ID
     */
    private Long id;

    /**
     * AMS ID
     */
    private Long amsId;

    /**
     * 槽位信息索引
     */
    private String trayInfoIdx;

    /**
     * 槽位编号（0~3）
     */
    private Integer slotNo;

    /**
     * 耗材类型
     */
    private String trayType;

    /**
     * 耗材颜色
     */
    private String trayColor;

    /**
     * 绑定的耗材ID
     */
    private Long spoolId;

    /**
     * 绑定的耗材信息
     */
    private SpoolVO spool;
}
