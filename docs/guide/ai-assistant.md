# AI 助手

KubeOsprey 内置了面向 Kubernetes 运维场景的 AI 助手。它可以在当前工作空间内帮助你理解集群状态、检查资源、查看日志、查询 Prometheus 指标，以及辅助完成常见变更操作。

![AI](/screenshots/ai-chat.png)


## 启用 AI

1. 打开 `Settings`。
2. 进入 `General`。
3. 打开 `AI Agent` 开关。
4. 选择 Provider：
   - `OpenAI Compatible`
   - `Anthropic Compatible`
5. 填写 `Model` 和 `API Key`。
6. 按需填写 `Base URL` 和 `Max Tokens`。
7. 保存设置。

如果你使用自建网关或兼容接口，也可以通过 `Base URL` 指向自己的 API 地址。

## 打开助手

启用 AI 后，工作区右下角会出现一个浮动的 AI 按钮。点击后即可打开聊天面板。

在聊天面板中，你可以：

- 发起新会话
- 查看聊天历史
- 在独立标签页中打开会话，获得更大的操作空间

## 可以做什么

这个助手主要面向日常 Kubernetes 操作。常见用法包括：

- 解释当前页面、当前资源或当前命名空间的状态
- 读取某个资源的 YAML 内容
- 在当前命名空间或整个集群范围内列出资源
- 读取 Pod 日志用于排障
- 汇总当前集群的整体状态
- 在已配置 Prometheus 的情况下查询监控指标
- 在确认后创建、更新、补丁修改或删除 Kubernetes 资源

KubeOsprey 会把当前页面上下文传给 AI，因此它会优先结合当前选中的集群、命名空间和资源页面来理解你的问题。

## 确认与结构化输入

对于写操作，KubeOsprey 不会直接执行。助手会先生成待执行动作，再在聊天界面中请求你确认。

AI 的写操作也可以走变更计划（Change Plan）审批流：在 `Settings → General` 中开启 `aiChangePlanMode` 后，助手产生的变更会先生成变更计划，经审批后再执行。详见 [变更计划](/guide/change-plans)。

如果执行某个操作还缺少必要信息，助手也可以直接在聊天界面里请求：

- 一个简短的选项选择
- 一个小型结构化表单

这样就不需要为了简单输入再进行多轮自由文本确认。

![AI](/screenshots/ai-form.png)

## 变更计划跳转卡片

开启 `aiChangePlanMode` 后，助手创建的变更计划不只是聊天里的一段文本：聊天流中会渲染一张结构化卡片，展示计划标题、风险等级与影响面摘要，点击即可直达 `/change-plans?planId=<id>` 审批页，不需要手动复制计划编号去查找。

## 输出截断与重试

- **24KB 输出截断**：读类工具（YAML、资源列表、日志等）的输出超过 24KB 时会自动截断并附带提示，避免超大结果拖垮会话。按提示缩小命名空间 / 选择器范围，或改为读取单个资源，即可拿到完整内容。
- **瞬时错误重试**：Provider 返回 429 / 502 / 503 / 504、超时或连接重置等瞬时错误时，助手会按退避策略自动重试，通常无需手动重发；一旦已经开始向界面流式输出内容，则不再重试，错误会直接展示出来。

## 权限与边界

AI 助手遵循 KubeOsprey 现有的权限模型。

- 只会在当前选中的集群内执行操作
- 会遵循当前用户的 RBAC 权限
- `describe_resource` 以当前用户对目标资源的 `get` 权限作为授权依据。其输出可能同时包含 Kubernetes describer 查询到的 Events 和关联资源摘要，KubeOsprey 不会再对这些附带信息执行独立的 RBAC 检查；这是 describe 操作的既定授权边界
- 如果当前用户没有日志、执行命令或资源修改权限，AI 也无法绕过这些限制
- 只有当前集群配置了 Prometheus，AI 才能查询 Prometheus 指标

![AI](/screenshots/ai-permission.png)

相关配置可以参考：

- [RBAC 配置](../config/rbac-config)
- [Prometheus 设置](../config/prometheus-setup)

::: tip
AI 可能会出错，确认执行前请仔细检查生成的操作内容。
:::
