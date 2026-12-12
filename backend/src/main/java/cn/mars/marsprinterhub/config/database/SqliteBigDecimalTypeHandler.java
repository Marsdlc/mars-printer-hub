package cn.mars.marsprinterhub.config.database;

import org.apache.ibatis.type.BaseTypeHandler;
import org.apache.ibatis.type.JdbcType;

import java.math.BigDecimal;
import java.math.RoundingMode;
import java.sql.CallableStatement;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.SQLException;

/**
 * SQLite 中的金额和重量存为 REAL。读取时取 SQLite 的文本表示（最多 15 位有效数字，避免 12.339999 这类误差），
 * 再按列声明的小数位（如 NUMERIC(10,2)）补齐，使返回值与 MySQL DECIMAL 一致。
 */
public class SqliteBigDecimalTypeHandler extends BaseTypeHandler<BigDecimal> {

    @Override
    public void setNonNullParameter(PreparedStatement ps, int i, BigDecimal parameter, JdbcType jdbcType)
            throws SQLException {
        ps.setBigDecimal(i, parameter);
    }

    @Override
    public BigDecimal getNullableResult(ResultSet rs, String columnName) throws SQLException {
        return read(rs, rs.findColumn(columnName));
    }

    @Override
    public BigDecimal getNullableResult(ResultSet rs, int columnIndex) throws SQLException {
        return read(rs, columnIndex);
    }

    @Override
    public BigDecimal getNullableResult(CallableStatement cs, int columnIndex) throws SQLException {
        return cs.getBigDecimal(columnIndex);
    }

    private static BigDecimal read(ResultSet rs, int columnIndex) throws SQLException {
        String text = rs.getString(columnIndex);
        if (text == null) {
            return null;
        }
        BigDecimal value = new BigDecimal(text.trim());
        int scale = rs.getMetaData().getScale(columnIndex);
        return scale > 0 ? value.setScale(scale, RoundingMode.HALF_UP) : value;
    }
}
