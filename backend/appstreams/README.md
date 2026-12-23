# 三类成员流的 MySQL 消费示例

在业务库执行 [schema.sql](schema.sql)。本包与 [appdirectory](../appdirectory/README.md)、appinbox 互相独立。每个 issuer、登记和流使用一个逻辑进度，允许多个进程共用同一主库。MySQL 会话锁跨网络请求保持，连接池和代理须保留物理会话。服务端契约见[公开协议](../internal/gateway/internal/public/integration/protocol.md#成员共享与订阅)。

```go
c := appstreams.Consumer{
    DB: businessDB, Issuer: issuer, Registration: registrationID,
    Stream: "personnel", Credential: applicationCredential, Client: httpClient,
}
if err := c.Sync(ctx); err != nil {
    return err
}
record, err := c.Read(ctx, personID)
```

为 HTTP 客户端和任务设置超时。三个流分别调度。查询键依次使用主体 sub、关系 membership_id、人员 person_id。核对流状态的 `protocol=v3`，协议不匹配时拒绝同步。`Sync` 持锁重建或续传，先事务提交本地对象及序号，后 ACK。成功响应必须显式提供代次、授权及恢复版本、三个水位、ready 和 gap，档案流还须提供目录版本。零水位有效，缺失或 null 会阻断读取、确认和刷新。档案重读校验人员键、投影版本、当前字段对象及历史切片，单页和续页均适用。`Read` 重新请求状态，要求已安装、已追平、版本一致、五分钟内刷新。凭证失效时换用当前凭证核对。`Read` 和 `Sync` 确认失权后均清理本流的本地对象和复核队列。读取到新代次时清理旧副本，暂时不可达时停止依赖该数据的业务。

当前投影和每个历史切片均按字段校验状态与值。已核验的工号、人员类型为字符串，阶段起止为有效业务日期，雇用状态为 `employed` 或 `separated`。职位为按关系列出的任职区间，合同和试用期为有明确类型与边界的对象。`unknown` 和 `unverified` 使用 `null`，`open` 仅用于阶段截至，`none` 仅用于职位和试用期。异常批次回滚并保留原确认水位，响应恢复后可继续同步。读取或补发 ACK 时如发现旧消费者留下的无效值，会清除该流安装记录并要求下次同步重建。

登记正式关闭后，系统管理员和档案负责人会收到共享撤销活动。业务运维使用独立系统管理会话，对该登记配置过的每个流执行 `removed, err := c.PurgeClosed(ctx, managementClient)`。固定可信的 issuer、登记 ID 和业务主库，管理会话仅由运维使用。该方法查询管理端登记交付状态，核对登记 ID 及终态 `closed`，随后在同步锁内清理活动值、暂存及复核队列。成功时记录 issuer、登记、流、处理时间和 removed 到业务运维日志；重复执行成功且 removed=false 表示该流已无安装记录。遇到锁占用或查询失败应重试。外部导出、缓存需由应用另行清理，按业务政策隔离保留的封账依据独立登记。

`open_auth_member_stream_review` 是当前代次的复核提示，序号 0 表示重建。档案历史分页完成后一次写入。增量复核合并同一代次的旧、新可见时间范围与事件提示，保留间隙。无历史区间时按对象核查当前值。业务系统须独立保存实际采用的历史依据、确认状态和复核记录，尤其要检查重建后已消失的人员。切换授权或重建会清除原代次提示。业务事务提交前另行核对目录、流和授权，本包不处理业务审批或考勤计算。

在 backend 目录启用隔离测试环境运行 `go test -count=1 ./internal/gateway/acceptance -run '^TestP11'`。其中 TestP11PersonnelStream 在同一独立业务库安装目录和成员流，覆盖尚未登录的人员、订阅子集、持久化、增量和撤权。
