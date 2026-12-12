package cn.mars.marsprinterhub.bambu.model;

import com.fasterxml.jackson.annotation.JsonAlias;
import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import lombok.Data;

import java.util.List;

@Data
@JsonIgnoreProperties(ignoreUnknown = true)
public class BambuVersionInfo {
    @JsonAlias("module")
    private List<Module> modules;

    /**
     * 版本回包可能只包含部分模块（例如只有 ap2），按模块身份合并，不能整体覆盖已识别的机型和料架。
     */
    public static BambuVersionInfo merge(BambuVersionInfo existing, BambuVersionInfo update) {
        if (update == null || update.modules == null) {
            return existing != null ? existing : update;
        }
        if (existing == null || existing.modules == null) {
            return update;
        }
        BambuVersionInfo merged = new BambuVersionInfo();
        merged.setModules(MqttStatusMerge.byId(existing.modules, update.modules, Module::identity, Module::merge));
        return merged;
    }

    @Data
    @JsonIgnoreProperties(ignoreUnknown = true)
    public static class Module {
        private String name;
        private String id;
        @JsonAlias("product_name")
        private String productName;

        public boolean matches(AmsRackModel model, String amsId) {
            if (name == null) {
                return false;
            }
            String[] parts = name.split("/", 2);
            String moduleId = id != null ? id : parts.length == 2 ? parts[1] : null;
            return model.getModuleName().equalsIgnoreCase(parts[0]) && amsId.equals(moduleId);
        }

        String identity() {
            if (name == null) {
                return null;
            }
            return id == null ? name : name + "#" + id;
        }

        Module merge(Module update) {
            Module merged = new Module();
            merged.name = update.name != null ? update.name : name;
            merged.id = update.id != null ? update.id : id;
            merged.productName = update.productName != null ? update.productName : productName;
            return merged;
        }
    }
}
