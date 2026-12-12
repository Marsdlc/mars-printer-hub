package cn.mars.marsprinterhub.mapper;

import cn.mars.marsprinterhub.model.entity.AmsSlots;
import com.baomidou.mybatisplus.core.mapper.BaseMapper;
import org.apache.ibatis.annotations.Mapper;
import org.apache.ibatis.annotations.Param;

import java.util.List;

/**
 * AMS 槽位绑定 Mapper
 */
@Mapper
public interface AmsSlotsMapper extends BaseMapper<AmsSlots> {

    /** 批量插入缺失的槽位，已存在的忽略。SQL 按数据库区分，见 AmsSlotsMapper.xml。 */
    void insertIfMissing(@Param("amsId") Long amsId, @Param("userId") Long userId,
                         @Param("slotNos") List<Integer> slotNos);
}
