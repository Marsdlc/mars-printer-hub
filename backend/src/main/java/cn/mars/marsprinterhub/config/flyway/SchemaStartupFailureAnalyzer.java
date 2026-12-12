package cn.mars.marsprinterhub.config.flyway;

import org.springframework.boot.diagnostics.AbstractFailureAnalyzer;
import org.springframework.boot.diagnostics.FailureAnalysis;

/** 将拒绝启动的原因和处理办法以中文输出，不打印堆栈。 */
public class SchemaStartupFailureAnalyzer extends AbstractFailureAnalyzer<SchemaStartupException> {

    @Override
    protected FailureAnalysis analyze(Throwable rootFailure, SchemaStartupException cause) {
        return new FailureAnalysis("数据库迁移已停止：" + cause.getMessage(), cause.getAction(), cause);
    }
}
