---
outline: deep
---

# Kube Proxy

KubeOsprey 内置了 kubectl Proxy 功能，让您可以直接通过 KubeOsprey 访问 Pods 或 Services，无需在本地运行 `kubectl port-forward`。

## 如何使用

1.  导航到您想要访问的 Pod 或 Service 详情页。
2.  在 `端口` 部分，直接点击即可访问。

![Kube Proxy](/screenshots/kube-proxy1.png)

![Kube Proxy](/screenshots/kube-proxy2.png)

## 注意事项

1. 出于安全考虑，代理响应会被沙箱化到独立源，无法使用你的 KubeOsprey 会话或浏览器存储。依赖模块脚本、API 调用或 `localStorage` 的 Web UI 通常无法正常工作，这类服务请使用 `kubectl port-forward`。
2. 只支持代理 HTTP 服务。
