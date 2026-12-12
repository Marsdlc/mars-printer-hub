package cn.mars.marsprinterhub.mapper;

import cn.mars.marsprinterhub.model.entity.Ams;
import com.baomidou.mybatisplus.core.mapper.BaseMapper;
import org.apache.ibatis.annotations.Mapper;
import org.apache.ibatis.annotations.Param;

/**
 * AMS 模块 Mapper
 */
@Mapper
public interface AmsMapper extends BaseMapper<Ams> {

    /** 不存在时插入，已存在时忽略。SQL 按数据库区分，见 AmsMapper.xml。 */
    void insertIfMissing(@Param("printerId") Long printerId, @Param("userId") Long userId, @Param("amsNo") int amsNo);
}
