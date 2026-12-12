package cn.mars.marsprinterhub.config.flyway;

import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.Map;
import java.util.Set;

import static org.assertj.core.api.Assertions.assertThat;

/** 结构清单的解析和比对，不需要数据库。 */
class MysqlSchemaTest {

    @Test
    void normalizesIntegerDisplayWidthExceptBoolean() {
        assertThat(MysqlSchema.normalizeType("bigint(20)")).isEqualTo("bigint");
        assertThat(MysqlSchema.normalizeType("INT(11)")).isEqualTo("int");
        assertThat(MysqlSchema.normalizeType("tinyint(4)")).isEqualTo("tinyint");
        assertThat(MysqlSchema.normalizeType("tinyint(3) unsigned")).isEqualTo("tinyint unsigned");
        assertThat(MysqlSchema.normalizeType("tinyint(1)")).isEqualTo("tinyint(1)");
        assertThat(MysqlSchema.normalizeType("decimal(10,2)")).isEqualTo("decimal(10,2)");
        assertThat(MysqlSchema.normalizeType("varchar(100)")).isEqualTo("varchar(100)");
    }

    @Test
    void manifestRoundTrips() {
        MysqlSchema manifest = MysqlSchema.loadManifest();
        assertThat(manifest.tables()).contains("user", "printers", "spools", "order_info");
        assertThat(MysqlSchema.parse(manifest.format().lines().toList())).isEqualTo(manifest);
    }

    @Test
    void reportsDifferencesAndToleratesMariaDbJson() {
        MysqlSchema expected = new MysqlSchema(Set.of("t"),
                Map.of("t.id", new MysqlSchema.Column("bigint", false),
                        "t.data", new MysqlSchema.Column("json", true),
                        "t.price", new MysqlSchema.Column("decimal(10,2)", true)),
                Set.of("t(id)"));
        MysqlSchema actual = new MysqlSchema(Set.of("t", "extra"),
                Map.of("t.id", new MysqlSchema.Column("bigint", false),
                        "t.data", new MysqlSchema.Column("longtext", true),
                        "t.price", new MysqlSchema.Column("float", true),
                        "t.added", new MysqlSchema.Column("int", false)),
                Set.of());

        assertThat(expected.differencesFrom(actual)).containsExactlyInAnyOrder(
                "列 t.price 不一致：预期 decimal(10,2) NULL，实际 float NULL",
                "多出列 t.added（int NOT NULL）",
                "缺少唯一索引或主键 t(id)");
        assertThat(expected.extraTablesIn(actual)).isEqualTo(Set.of("extra"));
        assertThat(expected.differencesFrom(expected)).isEqualTo(List.of());
    }
}
