package cn.mars.marsprinterhub.mapper;

import cn.mars.marsprinterhub.model.entity.Ams;
import com.baomidou.mybatisplus.core.mapper.BaseMapper;
import org.apache.ibatis.annotations.Mapper;
import org.apache.ibatis.annotations.Insert;
import org.apache.ibatis.annotations.Param;

/**
 * AMS 模块 Mapper
 */
@Mapper
public interface AmsMapper extends BaseMapper<Ams> {

    @Insert("""
            INSERT INTO ams (printer_id, user_id, ams_no)
            VALUES (#{printerId}, #{userId}, #{amsNo})
            ON DUPLICATE KEY UPDATE id = id
            """)
    void insertIfMissing(@Param("printerId") Long printerId, @Param("userId") Long userId, @Param("amsNo") int amsNo);
}
