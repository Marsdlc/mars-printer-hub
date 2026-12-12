package cn.mars.marsprinterhub.bambu.model;

import lombok.AllArgsConstructor;
import lombok.Getter;

@Getter
@AllArgsConstructor
public enum AmsRackModel {
    AMS_3H("AMS 3H", 9, "n10a", 28),
    AMS_3P("AMS 3P", 7, "n11a", 37);

    private final String displayName;
    private final int slotCount;
    private final String moduleName;
    /**
     * 云端任务 amsDetailMapping.ams 中该型号料架的起始编号（与 Bambu Studio DevAms::GetTrayId 一致），
     * 与料架实际上报的 unit id（H3C 上为 32、P3C 上为 33）无关。
     */
    private final int taskSlotBase;

    public static AmsRackModel fromInfo(Object info) {
        if (info == null) {
            return null;
        }
        try {
            long bits = info instanceof Number number
                    ? number.longValue() : Long.parseUnsignedLong(info.toString(), 16);
            return switch ((int) (bits & 0xf)) {
                case 6 -> AMS_3H;
                case 7 -> AMS_3P;
                default -> null;
            };
        } catch (NumberFormatException e) {
            return null;
        }
    }
}
