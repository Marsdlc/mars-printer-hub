package cn.mars.marsprinterhub.mapper;

import cn.mars.marsprinterhub.model.entity.AmsSlots;
import com.baomidou.mybatisplus.core.mapper.BaseMapper;
import org.apache.ibatis.annotations.Mapper;
import org.apache.ibatis.annotations.Insert;
import org.apache.ibatis.annotations.Param;

import java.util.List;

/**
 * AMS 槽位绑定 Mapper
 */
@Mapper
public interface AmsSlotsMapper extends BaseMapper<AmsSlots> {

    @Insert("""
            <script>
            INSERT INTO ams_slots (ams_id, user_id, slot_no) VALUES
            <foreach collection="slotNos" item="slotNo" separator=",">
                (#{amsId}, #{userId}, #{slotNo})
            </foreach>
            ON DUPLICATE KEY UPDATE id = id
            </script>
            """)
    void insertIfMissing(@Param("amsId") Long amsId, @Param("userId") Long userId,
                         @Param("slotNos") List<Integer> slotNos);
}
